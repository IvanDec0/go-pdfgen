package pdfdoc

import (
	"errors"
	"fmt"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

func newRedactEngine(doc *Document, cfg *redactConfig, report *RedactReport, preview bool) (*redactEngine, error) {
	oc, err := newOCEvaluator(doc)
	if err != nil {
		return nil, err
	}
	eng := &redactEngine{
		doc:       doc,
		cfg:       cfg,
		oc:        oc,
		fontCache: make(map[int]*loadedFont),
		scans:     make(map[int]*redactScan),
		plans:     make(map[int]*redactPlan),
		report:    report,
		preview:   preview,
	}
	for pageNum := 1; pageNum <= doc.PageCount(); pageNum++ {
		plan := &redactPlan{
			page:           pageNum,
			rects:          append([]Rect(nil), cfg.rectTargetsByPage[pageNum]...),
			hasTextTargets: cfg.textPages[pageNum],
			targetedGlyphs: make(map[int]bool),
		}
		eng.plans[pageNum] = plan
	}
	return eng, nil
}

func (e *redactEngine) analyzeDocument() error {
	for pageNum := 1; pageNum <= e.doc.PageCount(); pageNum++ {
		page, err := e.doc.Page(pageNum)
		if err != nil {
			return err
		}
		scan, err := e.analyzePage(pageNum, page)
		if err != nil {
			return err
		}
		e.resolvePlan(e.plans[pageNum], scan)
	}
	return nil
}

func (e *redactEngine) resolvePlan(plan *redactPlan, scan *redactScan) {
	if plan == nil || scan == nil {
		return
	}
	plan.glyphs = append([]redactGlyph(nil), scan.glyphs...)
	plan.needsRewrite = e.cfg.pagesWithTargets[plan.page] || scan.hiddenStripped
	for i := range plan.glyphs {
		for _, rect := range plan.rects {
			if quadIntersectsRect(plan.glyphs[i].Quad, rect) {
				plan.targetedGlyphs[i] = true
				break
			}
		}
	}
	for _, targetIndex := range e.cfg.textTargetsByPage[plan.page] {
		target := e.cfg.targets[targetIndex]
		matches := targetTextMatches(e.cfg, target, plan.glyphs)
		for _, match := range matches {
			for g := match.startGlyph; g < match.endGlyph; g++ {
				plan.targetedGlyphs[g] = true
			}
			if e.preview {
				plan.matches = append(plan.matches, RedactionMatch{
					Page:       plan.page,
					Target:     targetIndex,
					StartGlyph: match.startGlyph,
					EndGlyph:   match.endGlyph,
					Text:       match.text,
					Bounds:     matchBounds(plan.glyphs, match.startGlyph, match.endGlyph),
				})
			}
		}
	}
	if e.preview {
		for targetIndex, target := range e.cfg.targets {
			if target.kind != redactTargetRect || target.page != plan.page {
				continue
			}
			for i := range plan.glyphs {
				if quadIntersectsRect(plan.glyphs[i].Quad, target.rect) {
					plan.matches = append(plan.matches, RedactionMatch{
						Page:       plan.page,
						Target:     targetIndex,
						StartGlyph: i,
						EndGlyph:   i + 1,
						Text:       normalizeNFKC(plan.glyphs[i].Text),
						Bounds:     plan.glyphs[i].bounds(),
					})
				}
			}
		}
	}
}

func (e *redactEngine) rewritePage(pageNum int, page *Page, plan *redactPlan) (bool, error) {
	w := &walkState{
		eng:        e,
		mode:       rwRewrite,
		page:       page,
		pageNum:    pageNum,
		plan:       plan,
		pageBudget: &contentBudget{bytesLeft: e.cfg.maxContentBytes, tokensLeft: e.cfg.maxTokens},
	}
	res := newResourceState(e.doc, page.Resources)
	st := newRedactState(res, identityMatrix)
	data, err := w.decodePageContent(page, w.pageBudget)
	if err != nil {
		return false, err
	}
	glyphIndex := 0
	w.glyphIndex = &glyphIndex
	out := newStreamRewrite(res)
	if len(data) > 0 {
		if err := w.walkContent(data, st, out, 0, nil); err != nil {
			return false, err
		}
	} else if out.pruneX {
		if err := out.res.pruneUnusedXObjects(out.usedX); err != nil {
			return false, err
		}
	}
	if plan != nil && (plan.hasTextTargets || len(plan.rects) > 0) {
		if glyphIndex != len(plan.glyphs) {
			return false, fmt.Errorf("%w: glyph sequence mismatch on page %d (%d vs %d)", ErrRedactVerification, pageNum, glyphIndex, len(plan.glyphs))
		}
	}
	if len(out.edits) == 0 {
		return false, nil
	}
	newData, err := pdfcontent.ApplyEdits(data, out.edits)
	if err != nil {
		return false, fmt.Errorf("%w: rewrite page %d content: %v", ErrRedactUnsupported, pageNum, err)
	}
	newStream := &pdfcore.Stream{
		Dict: pdfcore.Dict{"Filter": pdfcore.Name("FlateDecode")},
		Data: deflate(newData),
	}
	if len(newData) == 0 {
		delete(newStream.Dict, "Filter")
		newStream.Data = nil
	}
	ref := e.doc.file.AddObject(newStream)
	page.Dict["Contents"] = ref
	if out.res.owns() {
		page.Resources = out.res.own
		page.ResourcesRef = nil
		page.resourcesOwned = true
		page.Dict["Resources"] = out.res.own
	}
	e.doc.file.SetObject(page.Ref.Num, page.Dict)
	e.doc.dirty = true
	return true, nil
}

// Redact removes targeted text, vector graphics and image pixels from input
// and applies privacy-complete document sanitization, then verifies the
// rewritten output before returning it.
//
// Targets are one-based pages with either NFKC-normalized Term/Regex text
// targets over content-order extracted text, or Rect targets in unrotated page
// user space (points, origin bottom-left; page /Rotate and CropBox offsets are
// not applied). Term/Regex matches remove every overlapping glyph by rewriting
// Tj/TJ/'/" operands and inserting TJ kerning compensation so surviving glyphs
// keep their positions. Region targets remove intersecting glyphs, neutralize
// intersecting painted paths with n, neutralize shadings whose clip may
// intersect, remove fully covered images and blank pixels of partially
// covered images (copy-on-write for shared resources and Form XObjects).
//
// The document is always fully rewritten and unreachable objects are pruned;
// incremental updates are never produced. Metadata, XMP, annotations,
// attachments, JavaScript, AcroForm/XFA, thumbnails, the structure tree and
// outline entries matching text targets are removed (see RedactOptions for the
// opt-in KeepAnnotations/KeepAttachments flags). Hidden optional content is
// refused by default and can be stripped with OptionalContentStripHidden.
// Type3 fonts, vertical writing, unsupported CMaps, malformed or unresolvable
// structures and unsupported image codecs intersecting targets fail closed
// with typed errors. Encrypted input is always refused.
//
// After serialization the output is reopened and verified (text targets
// absent, region targets clear, sanitization and raw-byte sentinels absent,
// page count and non-targeted page text preserved). If verification fails,
// a typed ErrRedactVerification error is returned and the output bytes are
// nil; a half-redacted document is never returned.
func Redact(input []byte, opts RedactOptions) ([]byte, *RedactReport, error) {
	cfg, err := compileRedactOptions(opts)
	if err != nil {
		return nil, nil, err
	}
	if len(input) == 0 {
		return nil, nil, fmt.Errorf("%w: empty input", ErrInvalidDocument)
	}
	doc, err := Open(input, OpenOptions{})
	if err != nil {
		if errors.Is(err, ErrEncrypted) || errors.Is(err, ErrWrongPassword) {
			return nil, nil, fmt.Errorf("%w: %w", ErrRedactEncrypted, ErrEncrypted)
		}
		return nil, nil, err
	}
	if doc.Encrypted() {
		return nil, nil, fmt.Errorf("%w: %w", ErrRedactEncrypted, ErrEncrypted)
	}
	if doc.PageCount() > cfg.maxPages {
		return nil, nil, fmt.Errorf("%w: %d pages exceed limit %d", ErrRedactLimit, doc.PageCount(), cfg.maxPages)
	}
	if doc.PageCount() == 0 {
		return nil, nil, fmt.Errorf("%w: document has no pages", ErrRedactUnsupported)
	}
	if err := resolveTargetPages(cfg, doc.PageCount()); err != nil {
		return nil, nil, err
	}
	report := &RedactReport{Pages: doc.PageCount(), Targets: len(cfg.targets)}
	originalPages, err := doc.ExtractText(TextOptions{
		MaxGlyphs:       cfg.maxGlyphs,
		MaxContentBytes: cfg.maxContentBytes,
		MaxTokens:       cfg.maxTokens,
		MaxFormDepth:    cfg.maxFormDepth,
	})
	if err != nil {
		if errors.Is(err, ErrTextLimit) {
			return nil, report, fmt.Errorf("%w: baseline text extraction: %v", ErrRedactLimit, err)
		}
		return nil, report, fmt.Errorf("%w: baseline text extraction: %v", ErrRedactUnsupported, err)
	}
	sentinels := collectRedactSentinels(doc, cfg)
	eng, err := newRedactEngine(doc, cfg, report, false)
	if err != nil {
		return nil, report, err
	}
	if err := eng.analyzeDocument(); err != nil {
		return nil, report, err
	}
	for pageNum := 1; pageNum <= doc.PageCount(); pageNum++ {
		plan := eng.plans[pageNum]
		if plan == nil || !plan.needsRewrite {
			continue
		}
		page, err := doc.Page(pageNum)
		if err != nil {
			return nil, report, err
		}
		if _, err := eng.rewritePage(pageNum, page, plan); err != nil {
			return nil, report, err
		}
	}
	if err := sanitizeRedactedDocument(doc, cfg, report); err != nil {
		return nil, report, err
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		return nil, report, fmt.Errorf("%w: serialize redacted document: %v", ErrRedactUnsupported, err)
	}
	verifyCtx := &redactVerifyContext{
		cfg:            cfg,
		originalPages:  originalPages,
		sentinels:      sentinels,
		targetedPages:  cfg.pagesWithTargets,
		hiddenStripped: hiddenStrippedPages(eng),
	}
	verification := verifyRedactedOutput(out, verifyCtx)
	report.Verification = verification
	report.Verified = verification.Passed
	if !verification.Passed {
		reason := "verification failed"
		if len(verification.Issues) > 0 {
			reason = verification.Issues[0]
		}
		return nil, report, fmt.Errorf("%w: %s", ErrRedactVerification, reason)
	}
	return out, report, nil
}

func hiddenStrippedPages(eng *redactEngine) map[int]bool {
	out := make(map[int]bool)
	for pageNum, scan := range eng.scans {
		if scan != nil && scan.hiddenStripped {
			out[pageNum] = true
		}
	}
	return out
}

// FindMatches previews text-level target matches on a document without
// mutating it. It returns term/regex matches spanning one or more glyphs and
// one match per glyph intersecting a region target. Region matches report only
// glyphs (paths, images and shadings are checked during Redact). Glyph indexes
// are zero-based indexes into the page's ExtractText glyph slice. Unsupported
// text on a targeted page fails closed with ErrRedactUnsupported.
func (d *Document) FindMatches(opts RedactOptions) ([]RedactionMatch, error) {
	if d == nil || d.file == nil || d.catalog == nil {
		return nil, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	if d.Encrypted() {
		return nil, fmt.Errorf("%w: %w", ErrRedactEncrypted, ErrEncrypted)
	}
	cfg, err := compileRedactOptions(opts)
	if err != nil {
		return nil, err
	}
	if d.PageCount() > cfg.maxPages {
		return nil, fmt.Errorf("%w: %d pages exceed limit %d", ErrRedactLimit, d.PageCount(), cfg.maxPages)
	}
	if d.PageCount() == 0 {
		return nil, fmt.Errorf("%w: document has no pages", ErrRedactUnsupported)
	}
	if err := resolveTargetPages(cfg, d.PageCount()); err != nil {
		return nil, err
	}
	report := &RedactReport{Pages: d.PageCount(), Targets: len(cfg.targets)}
	eng, err := newRedactEngine(d, cfg, report, true)
	if err != nil {
		return nil, err
	}
	if err := eng.analyzeDocument(); err != nil {
		return nil, err
	}
	var matches []RedactionMatch
	for pageNum := 1; pageNum <= d.PageCount(); pageNum++ {
		if plan := eng.plans[pageNum]; plan != nil {
			matches = append(matches, plan.matches...)
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Page != matches[j].Page {
			return matches[i].Page < matches[j].Page
		}
		if matches[i].Target != matches[j].Target {
			return matches[i].Target < matches[j].Target
		}
		if matches[i].StartGlyph != matches[j].StartGlyph {
			return matches[i].StartGlyph < matches[j].StartGlyph
		}
		return matches[i].EndGlyph < matches[j].EndGlyph
	})
	return matches, nil
}

// sanitizeRedactedDocument applies the privacy-complete document scrub plus
// redaction-specific structure removal.
func sanitizeRedactedDocument(doc *Document, cfg *redactConfig, report *RedactReport) error {
	scrub, err := doc.ScrubMetadata(ScrubOptions{
		KeepAnnotations: cfg.opts.KeepAnnotations,
		KeepAttachments: cfg.opts.KeepAttachments,
	})
	if err != nil {
		return fmt.Errorf("%w: metadata scrub: %w", ErrRedactVerification, err)
	}
	report.RemovedInfoEntries = scrub.RemovedInfoEntries
	report.RemovedXMP = scrub.RemovedXMP
	report.RemovedAnnotations = scrub.RemovedAnnotations
	report.RemovedAttachments = scrub.RemovedAttachments
	report.RemovedJavaScript = scrub.RemovedJavaScript
	report.RemovedFormFields = scrub.RemovedFormFields
	report.RemovedThumbnails = scrub.RemovedThumbnails
	report.PrunedObjects += scrub.PrunedObjects

	if cfg.opts.KeepAnnotations {
		if err := filterRedactAnnotations(doc, cfg, report); err != nil {
			return err
		}
	}

	// Drop the structure tree and MarkInfo unconditionally; they can carry
	// document structure and alternate text metadata and are not safely
	// remappable after content redaction.
	droppedTree := false
	if _, ok := doc.catalog.Get("StructTreeRoot"); ok {
		delete(doc.catalog, "StructTreeRoot")
		droppedTree = true
	}
	if _, ok := doc.catalog.Get("MarkInfo"); ok {
		delete(doc.catalog, "MarkInfo")
		droppedTree = true
	}
	for _, page := range doc.pages {
		if _, ok := page.Dict.Get("StructParents"); ok {
			delete(page.Dict, "StructParents")
			doc.file.SetObject(page.Ref.Num, page.Dict)
			doc.dirty = true
			droppedTree = true
		}
	}
	if droppedTree {
		doc.dirty = true
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
	}
	report.StructureTreeDropped = droppedTree

	if cfg.hasTextTargets {
		if err := filterRedactOutlines(doc, cfg, report); err != nil {
			return err
		}
	}
	if pruned, err := doc.Optimize(); err != nil {
		return fmt.Errorf("%w: prune after redaction: %v", ErrRedactUnsupported, err)
	} else {
		report.PrunedObjects += pruned
	}
	return nil
}

func filterRedactAnnotations(doc *Document, cfg *redactConfig, report *RedactReport) error {
	for pageIndex, page := range doc.pages {
		pageNum := pageIndex + 1
		obj, ok := page.Dict.Get("Annots")
		if !ok || pdfcore.IsNull(obj) {
			continue
		}
		resolved, err := doc.file.Resolve(obj)
		if err != nil {
			return fmt.Errorf("%w: resolve page %d annotations: %v", ErrRedactUnsupported, pageNum, err)
		}
		arr, ok := resolved.(pdfcore.Array)
		if !ok {
			continue
		}
		rects := cfg.rectTargetsByPage[pageNum]
		pageHasText := cfg.textPages[pageNum]
		kept := make(pdfcore.Array, 0, len(arr))
		changed := false
		for _, item := range arr {
			resolvedItem, err := doc.file.Resolve(item)
			if err != nil {
				return fmt.Errorf("%w: resolve annotation on page %d: %v", ErrRedactUnsupported, pageNum, err)
			}
			annot, ok := resolvedItem.(pdfcore.Dict)
			drop := false
			if pageHasText {
				drop = true
			} else if ok {
				if rect, ok := rectFromObject(doc.resolveObject(annot["Rect"])); ok {
					normalized, sok := normalizeRedactRect(rect)
					if sok {
						for _, target := range rects {
							if rectsIntersect(normalized, target) {
								drop = true
								break
							}
						}
					}
				}
				if !drop {
					for _, key := range []string{"Contents", "T", "Subj", "RC", "TU", "V"} {
						if value, ok := annot.TextValue(key); ok && matchesTextTargets(cfg, value) {
							drop = true
							break
						}
					}
				}
			}
			if drop {
				report.RemovedAnnotations++
				changed = true
				report.Warnings = append(report.Warnings, RedactWarning{
					Code: RedactWarningAnnotationRemoved, Page: pageNum,
					Message: "annotation removed because it overlaps a target or contains target text",
				})
				continue
			}
			kept = append(kept, item)
		}
		if changed {
			if len(kept) == 0 {
				delete(page.Dict, "Annots")
			} else {
				page.Dict["Annots"] = kept
			}
			doc.file.SetObject(page.Ref.Num, page.Dict)
			doc.dirty = true
		}
	}
	return nil
}

func filterRedactOutlines(doc *Document, cfg *redactConfig, report *RedactReport) error {
	if _, ok := doc.catalog.Get("Outlines"); !ok {
		return nil
	}
	bookmarks, err := doc.Bookmarks()
	if err != nil {
		delete(doc.catalog, "Outlines")
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
		doc.dirty = true
		report.Warnings = append(report.Warnings, RedactWarning{
			Code: RedactWarningOutlinesDropped, Message: "outline tree could not be read safely and was dropped",
		})
		return nil
	}
	var filter func([]Bookmark) ([]Bookmark, int)
	filter = func(items []Bookmark) ([]Bookmark, int) {
		var out []Bookmark
		removed := 0
		for _, item := range items {
			children, childRemoved := filter(item.Children)
			removed += childRemoved
			if matchesTextTargets(cfg, item.Title) {
				removed++
				out = append(out, children...)
				continue
			}
			item.Children = children
			out = append(out, item)
		}
		return out, removed
	}
	filtered, removed := filter(bookmarks)
	if removed == 0 {
		return nil
	}
	if err := doc.SetBookmarks(filtered); err != nil {
		delete(doc.catalog, "Outlines")
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
		doc.dirty = true
		report.Warnings = append(report.Warnings, RedactWarning{
			Code: RedactWarningOutlinesDropped, Message: "outline tree could not be rewritten safely and was dropped",
		})
		return nil
	}
	report.OutlinesRemoved = removed
	return nil
}
