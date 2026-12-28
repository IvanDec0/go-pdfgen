package pdfdoc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type redactVerifyContext struct {
	cfg            *redactConfig
	originalPages  []PageText
	sentinels      []string
	targetedPages  map[int]bool
	hiddenStripped map[int]bool
}

type sentinelCollector struct {
	seen map[string]bool
	out  []string
}

func (c *sentinelCollector) add(text string) {
	text = strings.TrimSpace(text)
	if len(text) < 4 || len(text) > 4096 || len(c.out) >= 4096 {
		return
	}
	if c.seen == nil {
		c.seen = make(map[string]bool)
	}
	if c.seen[text] {
		return
	}
	c.seen[text] = true
	c.out = append(c.out, text)
}

func printableSentinelBytes(data []byte) bool {
	if len(data) == 0 || len(data) > 8192 {
		return false
	}
	for _, b := range data {
		if b >= 0x20 && b < 0x7F {
			continue
		}
		if b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		return false
	}
	return true
}

// collectRedactSentinels gathers strings from structures that are removed by
// redaction so the verification pass can assert they are absent from raw
// output bytes and from reopened structural inspection.
func collectRedactSentinels(doc *Document, cfg *redactConfig) []string {
	c := &sentinelCollector{}
	// Info dictionary.
	if info, err := doc.file.Info(); err == nil && info != nil {
		for _, key := range sortedDictKeys(info) {
			value := doc.resolveObject(info[key])
			switch v := value.(type) {
			case pdfcore.String:
				c.add(pdfcore.DecodeTextString(v.Value))
			case pdfcore.Name:
				c.add(string(v))
			case pdfcore.Array:
				for _, item := range v {
					if s, ok := doc.resolveObject(item).(pdfcore.String); ok {
						c.add(pdfcore.DecodeTextString(s.Value))
					}
				}
			}
		}
	}
	// XMP metadata text nodes and attributes.
	if xmp, err := doc.XMPMetadata(); err == nil {
		c.add(xmp.Title)
		for _, item := range xmp.Creator {
			c.add(item)
		}
		c.add(xmp.Description)
		for _, item := range xmp.Subject {
			c.add(item)
		}
		c.add(xmp.Producer)
		c.add(xmp.Keywords)
		c.add(xmp.CreatorTool)
		c.add(xmp.CreateDate)
		c.add(xmp.ModifyDate)
		if len(xmp.Raw) > 0 {
			decoder := xml.NewDecoder(bytes.NewReader(xmp.Raw))
			for {
				token, err := decoder.Token()
				if err != nil {
					break
				}
				switch t := token.(type) {
				case xml.CharData:
					c.add(string(t))
				case xml.StartElement:
					for _, attr := range t.Attr {
						c.add(attr.Value)
					}
				}
			}
		}
	}
	if !cfg.opts.KeepAnnotations {
		if annotations, err := doc.Annotations(0); err == nil {
			for _, annotation := range annotations {
				c.add(annotation.Contents)
				c.add(annotation.Author)
				c.add(annotation.Subject)
				c.add(annotation.URI)
			}
		}
	}
	if !cfg.opts.KeepAttachments {
		if attachments, err := doc.Attachments(); err == nil {
			for _, attachment := range attachments {
				c.add(attachment.Name)
				c.add(attachment.Description)
				if printableSentinelBytes(attachment.Data) {
					c.add(string(attachment.Data))
				}
			}
		}
	}
	if fields, err := doc.FormFields(); err == nil {
		for _, field := range fields {
			c.add(field.Name)
			switch value := field.Value.(type) {
			case string:
				c.add(value)
			case []string:
				for _, item := range value {
					c.add(item)
				}
			}
			for _, option := range field.Options {
				c.add(option)
			}
		}
	}
	// Thumbnail streams.
	for _, page := range doc.pages {
		thumbObj, ok := page.Dict.Get("Thumb")
		if !ok || pdfcore.IsNull(thumbObj) {
			continue
		}
		if resolved, err := doc.file.Resolve(thumbObj); err == nil {
			if stream, ok := resolved.(*pdfcore.Stream); ok {
				if data, err := doc.file.DecodeStreamLimit(stream, 1<<20); err == nil && printableSentinelBytes(data) {
					c.add(string(data))
				}
			}
		}
	}
	// JavaScript and URI action strings reachable from the catalog.
	if root, ok := doc.file.Trailer()["Root"]; ok {
		seen := make(map[int]bool)
		visited := 0
		var walk func(obj pdfcore.Object, depth int, collect bool)
		walk = func(obj pdfcore.Object, depth int, collect bool) {
			if obj == nil || depth > 64 || visited > 200000 {
				return
			}
			visited++
			if ref, ok := obj.(pdfcore.Ref); ok {
				if ref.Num <= 0 || seen[ref.Num] {
					return
				}
				seen[ref.Num] = true
				resolved, err := doc.file.GetObject(ref.Num)
				if err != nil {
					return
				}
				walk(resolved, depth+1, collect)
				return
			}
			switch value := obj.(type) {
			case pdfcore.String:
				if collect {
					c.add(pdfcore.DecodeTextString(value.Value))
					if printableSentinelBytes(value.Value) {
						c.add(string(value.Value))
					}
				}
			case pdfcore.Array:
				for _, item := range value {
					walk(item, depth+1, collect)
				}
			case pdfcore.Dict:
				for key, child := range value {
					if key == "JS" || (key == "URI" && !cfg.opts.KeepAnnotations) {
						walk(child, depth+1, true)
						continue
					}
					walk(child, depth+1, false)
				}
			case *pdfcore.Stream:
				if value != nil {
					walk(value.Dict, depth+1, collect)
				}
			}
		}
		walk(root, 0, false)
	}
	sort.Strings(c.out)
	return c.out
}

func verifyRedactedOutput(out []byte, ctx *redactVerifyContext) RedactionVerification {
	verification := RedactionVerification{
		TextTargetsAbsent:    true,
		RegionTargetsClear:   true,
		SanitizationVerified: true,
		PagesPreserved:       true,
		ContentReadable:      true,
		UnchangedPages:       true,
	}
	addIssue := func(format string, args ...any) {
		if len(verification.Issues) < 1024 {
			verification.Issues = append(verification.Issues, fmt.Sprintf(format, args...))
		}
	}
	outDoc, err := Open(out, OpenOptions{})
	if err != nil {
		addIssue("reopened output cannot be parsed: %v", err)
		verification.PagesPreserved = false
		verification.ContentReadable = false
		verification.TextTargetsAbsent = false
		verification.RegionTargetsClear = false
		verification.SanitizationVerified = false
		verification.UnchangedPages = false
		verification.Passed = false
		return verification
	}
	if outDoc.Encrypted() {
		addIssue("redacted output is unexpectedly encrypted")
		verification.SanitizationVerified = false
	}
	if outDoc.PageCount() != len(ctx.originalPages) {
		addIssue("page count changed from %d to %d", len(ctx.originalPages), outDoc.PageCount())
		verification.PagesPreserved = false
	}
	outPages, err := outDoc.ExtractText(TextOptions{
		MaxGlyphs:       ctx.cfg.maxGlyphs,
		MaxContentBytes: ctx.cfg.maxContentBytes,
		MaxTokens:       ctx.cfg.maxTokens,
		MaxFormDepth:    ctx.cfg.maxFormDepth,
	})
	if err != nil {
		addIssue("output text extraction failed: %v", err)
		verification.ContentReadable = false
		verification.TextTargetsAbsent = false
		verification.UnchangedPages = false
	} else {
		if len(outPages) != len(ctx.originalPages) {
			addIssue("extracted page count %d differs from original %d", len(outPages), len(ctx.originalPages))
			verification.PagesPreserved = false
			verification.UnchangedPages = false
		}
		// Unchanged pages: compare extracted text and glyph geometry for pages
		// that had no target and no stripped hidden optional content.
		for i := range outPages {
			pageNum := i + 1
			if ctx.targetedPages[pageNum] || ctx.hiddenStripped[pageNum] {
				continue
			}
			if i >= len(ctx.originalPages) {
				break
			}
			if !pageTextEquivalent(outPages[i], ctx.originalPages[i]) {
				verification.UnchangedPages = false
				addIssue("page %d text or glyph geometry changed although it was not targeted", pageNum)
			}
		}
		// Text target absence in normalized extracted text.
		for targetIndex, target := range ctx.cfg.targets {
			if target.kind != redactTargetTerm && target.kind != redactTargetRegex {
				continue
			}
			pages := []int{target.page}
			if target.page == 0 {
				pages = make([]int, len(outPages))
				for i := range pages {
					pages[i] = i + 1
				}
			}
			for _, pageNum := range pages {
				if pageNum < 1 || pageNum > len(outPages) {
					continue
				}
				page := outPages[pageNum-1]
				normalized := normalizedPageText(page)
				if target.kind == redactTargetTerm {
					if strings.Contains(normalized, target.termNorm) ||
						strings.Contains(normalizeNFKC(page.Text), target.termNorm) {
						verification.TextTargetsAbsent = false
						addIssue("term target %d remains in page %d extracted text", targetIndex, pageNum)
					}
				} else if target.regex != nil && target.regex.MatchString(normalized) {
					verification.TextTargetsAbsent = false
					addIssue("regex target %d remains in page %d extracted text", targetIndex, pageNum)
				}
			}
		}
		// Decoded content-stream string operands must not contain term target
		// code bytes on targeted pages. This catches removed glyph bytes
		// surviving outside extraction paths.
		for targetIndex, target := range ctx.cfg.targets {
			if target.kind != redactTargetTerm {
				continue
			}
			needles := [][]byte{[]byte(target.termNorm)}
			if target.termRaw != target.termNorm && target.termRaw != "" {
				needles = append(needles, []byte(target.termRaw))
			}
			pages := []int{target.page}
			if target.page == 0 {
				pages = make([]int, outDoc.PageCount())
				for i := range pages {
					pages[i] = i + 1
				}
			}
			for _, pageNum := range pages {
				if pageNum < 1 || pageNum > outDoc.PageCount() {
					continue
				}
				page, err := outDoc.Page(pageNum)
				if err != nil {
					continue
				}
				if err := verifyPageContentStrings(outDoc, ctx.cfg, page, pageNum, needles); err != nil {
					verification.TextTargetsAbsent = false
					addIssue("decoded content for target %d on page %d: %v", targetIndex, pageNum, err)
				}
			}
		}
	}

	// Region and hidden optional content verification via a read-only walk.
	if err := verifyRegionAndOptionalContent(outDoc, ctx.cfg, &verification, addIssue); err != nil {
		verification.RegionTargetsClear = false
		addIssue("region verification failed: %v", err)
	}

	// Sanitization verification through Inspect and raw byte sentinels.
	verifySanitization(outDoc, ctx, out, &verification, addIssue)

	verification.Passed = verification.TextTargetsAbsent &&
		verification.RegionTargetsClear &&
		verification.SanitizationVerified &&
		verification.PagesPreserved &&
		verification.ContentReadable &&
		verification.UnchangedPages &&
		len(verification.Issues) == 0
	return verification
}

func normalizedPageText(page PageText) string {
	texts := make([]string, len(page.Glyphs))
	for i := range page.Glyphs {
		texts[i] = page.Glyphs[i].Text
	}
	text, _ := normalizeGlyphTexts(texts)
	return text
}

func pageTextEquivalent(a, b PageText) bool {
	if a.Text != b.Text || len(a.Glyphs) != len(b.Glyphs) {
		return false
	}
	for i := range a.Glyphs {
		ga, gb := a.Glyphs[i], b.Glyphs[i]
		if ga.Text != gb.Text {
			return false
		}
		for j := 0; j < 4; j++ {
			if !floatNearlyEqual(ga.Quad[j].X, gb.Quad[j].X) || !floatNearlyEqual(ga.Quad[j].Y, gb.Quad[j].Y) {
				return false
			}
		}
	}
	return true
}

func floatNearlyEqual(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= 1e-6
}

func verifyRegionAndOptionalContent(outDoc *Document, cfg *redactConfig, verification *RedactionVerification, addIssue func(string, ...any)) error {
	report := &RedactReport{}
	eng, err := newRedactEngine(outDoc, cfg, report, false)
	if err != nil {
		return err
	}
	var walkIssues []string
	for pageNum := 1; pageNum <= outDoc.PageCount(); pageNum++ {
		page, err := outDoc.Page(pageNum)
		if err != nil {
			return err
		}
		plan := eng.plans[pageNum]
		w := &walkState{
			eng:        eng,
			mode:       rwVerify,
			page:       page,
			pageNum:    pageNum,
			plan:       plan,
			pageBudget: &contentBudget{bytesLeft: cfg.maxContentBytes, tokensLeft: cfg.maxTokens},
			verifyIssue: func(msg string) {
				if len(walkIssues) < 1024 {
					walkIssues = append(walkIssues, msg)
				}
			},
		}
		data, err := w.decodePageContent(page, w.pageBudget)
		if err != nil {
			walkIssues = append(walkIssues, fmt.Sprintf("page %d content: %v", pageNum, err))
			continue
		}
		if len(data) == 0 {
			continue
		}
		res := newResourceState(outDoc, page.Resources)
		st := newRedactState(res, identityMatrix)
		if err := w.walkContent(data, st, nil, 0, nil); err != nil {
			walkIssues = append(walkIssues, fmt.Sprintf("page %d content walk: %v", pageNum, err))
		}
	}
	if len(walkIssues) > 0 {
		verification.RegionTargetsClear = false
		for _, issue := range walkIssues {
			addIssue("%s", issue)
		}
	}
	return nil
}

func verifySanitization(outDoc *Document, ctx *redactVerifyContext, out []byte, verification *RedactionVerification, addIssue func(string, ...any)) {
	rep, err := outDoc.Inspect()
	if err != nil {
		verification.SanitizationVerified = false
		addIssue("inspect redacted output: %v", err)
		return
	}
	fail := func(format string, args ...any) {
		verification.SanitizationVerified = false
		addIssue(format, args...)
	}
	if len(rep.Info) != 0 {
		fail("Info dictionary entries remain (%d)", len(rep.Info))
	}
	if rep.HasXMP {
		fail("XMP metadata remains")
	}
	if rep.HasJavaScript {
		fail("JavaScript remains")
	}
	if rep.HasOpenAction {
		fail("OpenAction remains")
	}
	if rep.HasAdditionalActions {
		fail("additional actions remain")
	}
	if !ctx.cfg.opts.KeepAnnotations && rep.AnnotationCount != 0 {
		fail("annotations remain (%d)", rep.AnnotationCount)
	}
	if ctx.cfg.opts.KeepAnnotations {
		if annotations, err := outDoc.Annotations(0); err == nil {
			for _, annot := range annotations {
				if matchesTextTargets(ctx.cfg, annot.Contents) || matchesTextTargets(ctx.cfg, annot.Author) ||
					matchesTextTargets(ctx.cfg, annot.Subject) || matchesTextTargets(ctx.cfg, annot.URI) {
					fail("kept annotation on page %d contains target text", annot.Page)
				}
			}
		}
	}
	if !ctx.cfg.opts.KeepAttachments && rep.AttachmentCount != 0 {
		fail("attachments remain (%d)", rep.AttachmentCount)
	}
	if rep.FormFieldCount != 0 {
		fail("AcroForm fields remain (%d)", rep.FormFieldCount)
	}
	if len(rep.ThumbnailPages) != 0 {
		fail("page thumbnails remain on pages %v", rep.ThumbnailPages)
	}
	if rep.HasStructTreeRoot || rep.Tagged {
		fail("structure tree or MarkInfo remains")
	}
	if ctx.cfg.hasTextTargets {
		if bookmarks, err := outDoc.Bookmarks(); err == nil {
			var check func([]Bookmark)
			check = func(items []Bookmark) {
				for _, item := range items {
					if matchesTextTargets(ctx.cfg, item.Title) {
						fail("bookmark title matching a text target remains")
					}
					check(item.Children)
				}
			}
			check(bookmarks)
		}
	}
	for _, sentinel := range ctx.sentinels {
		if bytes.Contains(out, []byte(sentinel)) {
			fail("raw output still contains removed string %q", sentinel)
		}
	}
}

func verifyPageContentStrings(doc *Document, cfg *redactConfig, page *Page, pageNum int, needles [][]byte) error {
	if len(needles) == 0 {
		return nil
	}
	budget := &contentBudget{bytesLeft: cfg.maxContentBytes, tokensLeft: cfg.maxTokens}
	verifyData := func(data []byte) error {
		if len(data) == 0 {
			return nil
		}
		if budget.tokensLeft <= 0 {
			return fmt.Errorf("%w: token limit exceeded", ErrRedactLimit)
		}
		stream, err := pdfcontent.Parse(data, pdfcontent.Options{MaxTokens: budget.tokensLeft, MaxDepth: pdfcontent.DefaultMaxDepth})
		budget.tokensLeft -= stream.TokenCount
		if err != nil {
			if errors.Is(err, pdfcontent.ErrLimit) {
				return fmt.Errorf("%w: token limit exceeded", ErrRedactLimit)
			}
			return fmt.Errorf("%w: malformed content: %v", ErrRedactUnsupported, err)
		}
		var checkValue func(pdfcore.Object) error
		checkValue = func(obj pdfcore.Object) error {
			switch value := obj.(type) {
			case pdfcore.String:
				for _, needle := range needles {
					if len(needle) > 0 && bytes.Contains(value.Value, needle) {
						return fmt.Errorf("string operand contains removed term bytes")
					}
				}
			case pdfcore.Array:
				for _, item := range value {
					if err := checkValue(item); err != nil {
						return err
					}
				}
			case pdfcore.Dict:
				for _, item := range value {
					if err := checkValue(item); err != nil {
						return err
					}
				}
			}
			return nil
		}
		for _, op := range stream.Ops {
			for _, operand := range op.Operands {
				if err := checkValue(operand.Value); err != nil {
					return err
				}
			}
			if op.Inline != nil {
				for _, item := range op.Inline.Dict {
					if err := checkValue(item); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	decodePage := func() ([]byte, error) {
		w := &walkState{
			eng:        &redactEngine{doc: doc, cfg: cfg},
			pageBudget: budget,
		}
		return w.decodePageContent(page, budget)
	}
	// Page content stream(s).
	data, err := decodePage()
	if err != nil {
		return err
	}
	if err := verifyData(data); err != nil {
		return err
	}
	// Reachable Form XObject streams.
	visited := make(map[int]bool)
	var checkResources func(resources pdfcore.Dict, depth int) error
	checkResources = func(resources pdfcore.Dict, depth int) error {
		if resources == nil || depth > cfg.maxFormDepth {
			return nil
		}
		obj, ok := resources.Get("XObject")
		if !ok {
			return nil
		}
		resolved, err := doc.file.Resolve(obj)
		if err != nil {
			return nil
		}
		xobjects, ok := resolved.(pdfcore.Dict)
		if !ok {
			return nil
		}
		names := make([]string, 0, len(xobjects))
		for name := range xobjects {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			entry := xobjects[name]
			if ref, ok := entry.(pdfcore.Ref); ok {
				if visited[ref.Num] {
					continue
				}
				visited[ref.Num] = true
			}
			streamObj, err := doc.file.Resolve(entry)
			if err != nil {
				continue
			}
			stream, ok := streamObj.(*pdfcore.Stream)
			if !ok {
				continue
			}
			subtype, _ := stream.Dict.NameValue("Subtype")
			if subtype != "Form" {
				continue
			}
			formBudget := &contentBudget{bytesLeft: cfg.maxContentBytes, tokensLeft: cfg.maxTokens}
			formData, err := doc.file.DecodeStreamLimit(stream, formBudget.bytesLeft)
			if err != nil {
				if errors.Is(err, pdfcore.ErrStreamLimit) {
					return fmt.Errorf("%w: decoded content exceeds limit", ErrRedactLimit)
				}
				return fmt.Errorf("%w: decode form: %v", ErrRedactUnsupported, err)
			}
			if err := verifyData(formData); err != nil {
				return err
			}
			formRes := resources
			if resObj, ok := stream.Dict.Get("Resources"); ok {
				if resolvedRes := doc.resolveObject(resObj); resolvedRes != nil {
					if dict, ok := resolvedRes.(pdfcore.Dict); ok {
						formRes = dict
					}
				}
			}
			if err := checkResources(formRes, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	// Accumulate page + forms token/byte budget separately for forms is
	// acceptable; limits still bound each stream.
	return checkResources(page.Resources, 0)
}
