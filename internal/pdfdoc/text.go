package pdfdoc

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// ErrTextLimit reports that a configured text extraction limit was exceeded.
var ErrTextLimit = errors.New("pdfdoc: text extraction limit exceeded")

const (
	defaultTextMaxGlyphs       = 1_000_000
	defaultTextMaxContentBytes = 16 << 20
	defaultTextMaxTokens       = 1_000_000
	defaultTextMaxFormDepth    = 16
	maxGraphicsStackDepth      = 4096
	maxWarningsPerPage         = 1024
)

// Point is a coordinate pair in PDF page user space (points, origin at the
// bottom-left of the page).
type Point struct {
	X, Y float64
}

// TextWarningCode identifies the kind of text extraction warning.
type TextWarningCode string

const (
	// TextWarningType3Font reports that a Type3 font was skipped.
	TextWarningType3Font TextWarningCode = "type3-font"
	// TextWarningMissingToUnicode reports that a Type0 font lacks ToUnicode
	// and Identity-H codes were decoded with a UTF-16BE fallback.
	TextWarningMissingToUnicode TextWarningCode = "missing-tounicode"
	// TextWarningInvalidToUnicode reports that a ToUnicode CMap could not be
	// decoded or parsed.
	TextWarningInvalidToUnicode TextWarningCode = "invalid-tounicode"
	// TextWarningUnsupportedCMap reports a non-Identity Type0 CMap encoding.
	TextWarningUnsupportedCMap TextWarningCode = "unsupported-cmap"
	// TextWarningUnsupportedEncoding reports an unsupported simple-font
	// encoding name or entry.
	TextWarningUnsupportedEncoding TextWarningCode = "unsupported-encoding"
	// TextWarningUnsupportedFont reports an unsupported font subtype or
	// malformed font dictionary.
	TextWarningUnsupportedFont TextWarningCode = "unsupported-font"
	// TextWarningMissingFont reports a missing or unreadable font resource.
	TextWarningMissingFont TextWarningCode = "missing-font"
	// TextWarningVerticalWriting reports that vertical writing was skipped.
	TextWarningVerticalWriting TextWarningCode = "vertical-writing"
	// TextWarningUnmappedGlyph reports a character code without a Unicode
	// mapping; U+FFFD was emitted for it.
	TextWarningUnmappedGlyph TextWarningCode = "unmapped-glyph"
	// TextWarningMalformedContent reports a malformed content stream or
	// malformed operator operands.
	TextWarningMalformedContent TextWarningCode = "malformed-content"
	// TextWarningFormDepth reports that Form XObject nesting reached the
	// configured depth limit and the form was skipped.
	TextWarningFormDepth TextWarningCode = "form-depth"
	// TextWarningFormCycle reports a cyclic Form XObject reference.
	TextWarningFormCycle TextWarningCode = "form-cycle"
	// TextWarningOptionalContent reports that optional content (OCG/OCMD)
	// was not evaluated; text inside hidden layers may still be extracted.
	TextWarningOptionalContent TextWarningCode = "optional-content"
)

// TextWarning is a structured warning produced during text extraction.
// Font is the BaseFont name (without subset prefix) when known, otherwise the
// font resource name.
type TextWarning struct {
	Code    TextWarningCode
	Page    int
	Font    string
	Message string
}

// Glyph is one decoded character or glyph in content order.
type Glyph struct {
	// Text is the decoded Unicode text for this character code. A glyph may
	// map to multiple runes (for example a ligature or a ToUnicode multi-rune
	// destination).
	Text string
	// Quad is the approximate glyph bounding box in page user space (points,
	// origin bottom-left), ordered bottom-left, bottom-right, top-right,
	// top-left relative to the glyph baseline. Page /Rotate is not applied.
	// The vertical extent uses FontDescriptor ascent/descent (or FontBBox or a
	// font-metric fallback) scaled by the effective font size.
	Quad [4]Point
	// Width is the length of the glyph's approximate advance box along the
	// baseline in page user-space units (points). It excludes character and
	// word spacing.
	Width float64
	// Size is the effective font size in page user-space units (points),
	// including any scale in the text and current transformation matrices.
	Size float64
}

// Bounds returns the axis-aligned bounding rectangle of the glyph quad.
func (g Glyph) Bounds() Rect {
	r := Rect{X1: g.Quad[0].X, Y1: g.Quad[0].Y, X2: g.Quad[0].X, Y2: g.Quad[0].Y}
	for _, p := range g.Quad[1:] {
		r.X1 = minFloat(r.X1, p.X)
		r.Y1 = minFloat(r.Y1, p.Y)
		r.X2 = maxFloat(r.X2, p.X)
		r.Y2 = maxFloat(r.Y2, p.Y)
	}
	return r
}

// PageText is the extraction result for one page.
type PageText struct {
	// Page is the one-based page number.
	Page int
	// Glyphs contains glyphs in content order, including glyphs from Form
	// XObjects at the point where Do is executed.
	Glyphs []Glyph
	// Text is the content-order concatenation of Glyphs[i].Text. No implicit
	// spaces or line breaks are inserted.
	Text string
	// Warnings lists unsupported or malformed constructs encountered on this
	// page. Warnings are deterministic and deduplicated.
	Warnings []TextWarning
}

// TextOptions configures ExtractText and ExtractPageText.
type TextOptions struct {
	// Pages selects one-based page numbers. An empty slice selects every page.
	// Requested pages are returned in the given order; duplicates or values out
	// of range return ErrInvalidPage.
	Pages []int
	// MaxGlyphs bounds the total glyphs returned across selected pages. Values
	// <= 0 use 1,000,000.
	MaxGlyphs int
	// MaxContentBytes bounds total decoded page content bytes per page,
	// including Form XObject content. Values <= 0 use 16 MiB.
	MaxContentBytes int
	// MaxTokens bounds content-stream tokens per page, including Form XObject
	// content. Values <= 0 use 1,000,000.
	MaxTokens int
	// MaxFormDepth bounds nested Form XObject recursion. Values <= 0 use 16.
	MaxFormDepth int
}

type resolvedTextOptions struct {
	pages           []int
	maxGlyphs       int
	maxContentBytes int
	maxTokens       int
	maxFormDepth    int
}

func resolveTextOptions(opts TextOptions) resolvedTextOptions {
	res := resolvedTextOptions{
		pages:           append([]int(nil), opts.Pages...),
		maxGlyphs:       opts.MaxGlyphs,
		maxContentBytes: opts.MaxContentBytes,
		maxTokens:       opts.MaxTokens,
		maxFormDepth:    opts.MaxFormDepth,
	}
	if res.maxGlyphs <= 0 {
		res.maxGlyphs = defaultTextMaxGlyphs
	}
	if res.maxContentBytes <= 0 {
		res.maxContentBytes = defaultTextMaxContentBytes
	}
	if res.maxTokens <= 0 {
		res.maxTokens = defaultTextMaxTokens
	}
	if res.maxFormDepth <= 0 {
		res.maxFormDepth = defaultTextMaxFormDepth
	}
	return res
}

// ExtractText extracts positioned text from the selected pages. It returns
// glyphs in content order with approximate bounding quads in page user space
// (points, origin bottom-left; page /Rotate is not applied). Unsupported
// constructs such as Type3 fonts, missing ToUnicode CMaps and vertical writing
// are reported as structured warnings on the affected page. Fatal problems
// (unreadable page content, decode failures, or configured limits) return an
// error.
func (d *Document) ExtractText(opts TextOptions) ([]PageText, error) {
	if d == nil || d.file == nil {
		return nil, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	res := resolveTextOptions(opts)
	selected := res.pages
	if len(selected) == 0 {
		selected = make([]int, len(d.pages))
		for i := range d.pages {
			selected[i] = i + 1
		}
	} else {
		seen := make(map[int]bool, len(selected))
		for _, number := range selected {
			if number < 1 || number > len(d.pages) {
				return nil, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
			}
			if seen[number] {
				return nil, fmt.Errorf("%w: duplicate page %d", ErrInvalidPage, number)
			}
			seen[number] = true
		}
	}
	ext := &textExtractor{
		doc:       d,
		opts:      res,
		fontCache: make(map[int]*loadedFont),
	}
	out := make([]PageText, 0, len(selected))
	for _, number := range selected {
		pageText, err := ext.extractPage(number)
		if err != nil {
			return nil, err
		}
		out = append(out, pageText)
	}
	return out, nil
}

// ExtractPageText extracts positioned text from a single one-based page.
// opts.Pages is ignored.
func (d *Document) ExtractPageText(page int, opts TextOptions) (PageText, error) {
	opts.Pages = []int{page}
	results, err := d.ExtractText(opts)
	if err != nil {
		return PageText{}, err
	}
	if len(results) != 1 {
		return PageText{}, fmt.Errorf("%w: page %d was not extracted", ErrInvalidPage, page)
	}
	return results[0], nil
}

type textExtractor struct {
	doc         *Document
	opts        resolvedTextOptions
	fontCache   map[int]*loadedFont
	totalGlyphs int
}

type pageBudget struct {
	bytesLeft  int
	tokensLeft int
}

type pageRun struct {
	ext         *textExtractor
	page        *Page
	result      *PageText
	budget      *pageBudget
	warningSeen map[string]bool
}

func (e *textExtractor) extractPage(number int) (PageText, error) {
	page, err := e.doc.Page(number)
	if err != nil {
		return PageText{}, err
	}
	result := &PageText{Page: number}
	budget := &pageBudget{bytesLeft: e.opts.maxContentBytes, tokensLeft: e.opts.maxTokens}
	run := &pageRun{
		ext:         e,
		page:        page,
		result:      result,
		budget:      budget,
		warningSeen: make(map[string]bool),
	}
	data, err := e.pageContent(page, budget)
	if err != nil {
		return PageText{}, err
	}
	if len(data) > 0 {
		st := newExecState(page.Resources)
		if err := run.parseAndRun(data, st, 0, nil); err != nil {
			return PageText{}, err
		}
	}
	var text strings.Builder
	for _, glyph := range result.Glyphs {
		text.WriteString(glyph.Text)
	}
	result.Text = text.String()
	return *result, nil
}

func (e *textExtractor) pageContent(page *Page, budget *pageBudget) ([]byte, error) {
	obj, ok := page.Dict.Get("Contents")
	if !ok {
		return nil, nil
	}
	return e.contentBytes(obj, budget)
}

func (e *textExtractor) contentBytes(obj pdfcore.Object, budget *pageBudget) ([]byte, error) {
	resolved, err := e.doc.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	switch value := resolved.(type) {
	case *pdfcore.Stream:
		return e.decodeStream(value, budget)
	case pdfcore.Array:
		var out bytes.Buffer
		for _, item := range value {
			if out.Len() > 0 {
				if budget.bytesLeft <= 0 {
					return nil, fmt.Errorf("%w: decoded page content exceeds %d bytes", ErrTextLimit, e.opts.maxContentBytes)
				}
				budget.bytesLeft--
				out.WriteByte('\n')
			}
			part, err := e.contentBytes(item, budget)
			if err != nil {
				return nil, err
			}
			out.Write(part)
		}
		return out.Bytes(), nil
	default:
		return nil, nil
	}
}

func (e *textExtractor) decodeStream(stream *pdfcore.Stream, budget *pageBudget) ([]byte, error) {
	if budget.bytesLeft < 0 {
		return nil, fmt.Errorf("%w: decoded page content exceeds %d bytes", ErrTextLimit, e.opts.maxContentBytes)
	}
	limit := budget.bytesLeft
	if limit == 0 {
		// DecodeStreamLimit treats zero as unlimited; allow only an empty
		// stream when the remaining budget is zero.
		limit = 1
	}
	data, err := e.doc.file.DecodeStreamLimit(stream, limit)
	if err != nil {
		if errors.Is(err, pdfcore.ErrStreamLimit) {
			return nil, fmt.Errorf("%w: decoded page content exceeds %d bytes", ErrTextLimit, e.opts.maxContentBytes)
		}
		return nil, err
	}
	if len(data) > budget.bytesLeft {
		return nil, fmt.Errorf("%w: decoded page content exceeds %d bytes", ErrTextLimit, e.opts.maxContentBytes)
	}
	budget.bytesLeft -= len(data)
	return data, nil
}

func (r *pageRun) addWarning(code TextWarningCode, font, message string) {
	key := string(code) + "\x00" + font + "\x00" + message
	if r.warningSeen[key] {
		return
	}
	if len(r.result.Warnings) >= maxWarningsPerPage {
		return
	}
	r.warningSeen[key] = true
	r.result.Warnings = append(r.result.Warnings, TextWarning{
		Code:    code,
		Page:    r.result.Page,
		Font:    font,
		Message: message,
	})
}

func (r *pageRun) emitFontWarnings(font *loadedFont) {
	if font == nil {
		return
	}
	for _, warning := range font.warnings {
		r.addWarning(warning.Code, warning.Font, warning.Message)
	}
}

func (r *pageRun) parseAndRun(data []byte, st *execState, depth int, active []int) error {
	if r.budget.tokensLeft <= 0 {
		return fmt.Errorf("%w: content token limit exceeded", ErrTextLimit)
	}
	stream, err := pdfcontent.Parse(data, pdfcontent.Options{
		MaxTokens: r.budget.tokensLeft,
		MaxDepth:  pdfcontent.DefaultMaxDepth,
	})
	r.budget.tokensLeft -= stream.TokenCount
	if r.budget.tokensLeft < 0 {
		return fmt.Errorf("%w: content token limit exceeded", ErrTextLimit)
	}
	if err != nil {
		if errors.Is(err, pdfcontent.ErrLimit) {
			return fmt.Errorf("%w: content token limit exceeded", ErrTextLimit)
		}
		r.addWarning(TextWarningMalformedContent, "", fmt.Sprintf("content stream is malformed: %v", err))
	}
	if err := r.runOps(stream.Ops, st, depth, active); err != nil {
		return err
	}
	return nil
}

func (r *pageRun) runOps(ops []pdfcontent.Operation, st *execState, depth int, active []int) error {
	for _, op := range ops {
		switch op.Operator {
		case "q":
			if len(st.stack) >= maxGraphicsStackDepth {
				return fmt.Errorf("%w: graphics state stack limit exceeded", ErrTextLimit)
			}
			st.stack = append(st.stack, st.save())
		case "Q":
			if len(st.stack) > 0 {
				st.restore(st.stack[len(st.stack)-1])
				st.stack = st.stack[:len(st.stack)-1]
			}
		case "cm":
			values, ok := opNumbers(op, 6)
			if !ok {
				r.badOperands(op)
				continue
			}
			next := concatMatrix(matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}, st.ctm)
			if !finiteMatrix(next) {
				r.badOperands(op)
				continue
			}
			st.ctm = next
		case "BT":
			st.tm = identityMatrix
			st.tlm = identityMatrix
			st.inText = true
		case "ET":
			st.inText = false
		case "Tf":
			name, okName := opName(op, 0)
			size, okSize := opNumber(op, 1)
			if !okName || !okSize {
				r.badOperands(op)
				continue
			}
			font := r.ext.doc.loadFontResource(st.resources, name, r.ext.fontCache)
			r.emitFontWarnings(font)
			st.font = font
			st.fontSize = size
		case "Tm":
			values, ok := opNumbers(op, 6)
			if !ok {
				r.badOperands(op)
				continue
			}
			m := matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}
			if !finiteMatrix(m) {
				r.badOperands(op)
				continue
			}
			st.tm = m
			st.tlm = m
		case "Td":
			values, ok := opNumbers(op, 2)
			if !ok {
				r.badOperands(op)
				continue
			}
			r.moveTextLine(st, values[0], values[1], op)
		case "TD":
			values, ok := opNumbers(op, 2)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.leading = -values[1]
			r.moveTextLine(st, values[0], values[1], op)
		case "T*":
			r.moveTextLine(st, 0, -st.leading, op)
		case "TL":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.leading = value
		case "Tc":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.charSpacing = value
		case "Tw":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.wordSpacing = value
		case "Tz":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.horizScale = value
		case "Ts":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.textRise = value
		case "Tr":
			value, ok := opNumber(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			st.renderMode = int(value)
		case "Tj":
			raw, ok := opString(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			if err := r.showString(st, raw); err != nil {
				return err
			}
		case "TJ":
			arr, ok := opArray(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			for _, item := range arr {
				switch value := item.(type) {
				case pdfcore.String:
					if err := r.showString(st, value.Value); err != nil {
						return err
					}
				default:
					if number, ok := pdfcore.IsNumber(item); ok {
						r.adjustText(st, -number/1000*st.fontSize*(st.horizScale/100))
					}
				}
			}
		case "'":
			raw, ok := opString(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			r.moveTextLine(st, 0, -st.leading, op)
			if err := r.showString(st, raw); err != nil {
				return err
			}
		case "\"":
			wordSpace, okW := opNumber(op, 0)
			charSpace, okC := opNumber(op, 1)
			raw, okS := opString(op, 2)
			if !okW || !okC || !okS {
				r.badOperands(op)
				continue
			}
			st.wordSpacing = wordSpace
			st.charSpacing = charSpace
			r.moveTextLine(st, 0, -st.leading, op)
			if err := r.showString(st, raw); err != nil {
				return err
			}
		case "Do":
			name, ok := opName(op, 0)
			if !ok {
				r.badOperands(op)
				continue
			}
			if err := r.doXObject(name, st, depth, active); err != nil {
				return err
			}
		case "BMC":
			st.markedDepth++
		case "BDC":
			st.markedDepth++
			r.checkOptionalContent(st, op)
		case "EMC":
			if st.markedDepth > 0 {
				st.markedDepth--
			}
		case "BI":
			// Inline image bytes are skipped by the tokenizer.
		}
	}
	return nil
}

func (r *pageRun) badOperands(op pdfcontent.Operation) {
	r.addWarning(TextWarningMalformedContent, "", fmt.Sprintf("operator %q has invalid operands at byte %d", op.Operator, op.OperatorSpan.Start))
}

func (r *pageRun) moveTextLine(st *execState, tx, ty float64, op pdfcontent.Operation) {
	if !finiteFloat(tx) || !finiteFloat(ty) {
		r.badOperands(op)
		return
	}
	next := concatMatrix(translateMatrix(tx, ty), st.tlm)
	if !finiteMatrix(next) {
		r.badOperands(op)
		return
	}
	st.tlm = next
	st.tm = next
}

func (r *pageRun) adjustText(st *execState, tx float64) {
	if !finiteFloat(tx) {
		return
	}
	next := concatMatrix(translateMatrix(tx, 0), st.tm)
	if finiteMatrix(next) {
		st.tm = next
	}
}

func (r *pageRun) checkOptionalContent(st *execState, op pdfcontent.Operation) {
	if len(op.Operands) < 2 {
		return
	}
	prop := op.Operands[1].Value
	switch value := prop.(type) {
	case pdfcore.Name:
		if entry, ok := r.ext.doc.resourceEntry(st.resources, "Properties", string(value)); ok {
			if dict, ok := r.ext.doc.resolveFontEntry(entry); ok {
				if isOptionalContentDict(dict) {
					r.addWarning(TextWarningOptionalContent, "", "optional content (OCG) is not evaluated; text in hidden layers may be extracted")
				}
			}
		}
	case pdfcore.Dict:
		if isOptionalContentDict(value) {
			r.addWarning(TextWarningOptionalContent, "", "optional content (OCG) is not evaluated; text in hidden layers may be extracted")
		}
	}
}

func isOptionalContentDict(dict pdfcore.Dict) bool {
	if typ, _ := dict.NameValue("Type"); typ == "OCG" || typ == "OCMD" {
		return true
	}
	if _, ok := dict.Get("OCGs"); ok {
		return true
	}
	if _, ok := dict.Get("OC"); ok {
		return true
	}
	return false
}

func (r *pageRun) doXObject(name string, st *execState, depth int, active []int) error {
	entry, ok := r.ext.doc.resourceEntry(st.resources, "XObject", name)
	if !ok {
		r.addWarning(TextWarningMalformedContent, "", fmt.Sprintf("XObject resource %q was not found", name))
		return nil
	}
	refNum := 0
	if ref, ok := entry.(pdfcore.Ref); ok {
		refNum = ref.Num
		for _, activeNum := range active {
			if activeNum == refNum {
				r.addWarning(TextWarningFormCycle, "", fmt.Sprintf("cyclic Form XObject %q was skipped", name))
				return nil
			}
		}
	}
	resolved, err := r.ext.doc.file.Resolve(entry)
	if err != nil {
		return fmt.Errorf("pdfdoc: resolve XObject %q: %w", name, err)
	}
	stream, ok := resolved.(*pdfcore.Stream)
	if !ok {
		return nil
	}
	subtype, _ := stream.Dict.NameValue("Subtype")
	if subtype != "Form" {
		return nil
	}
	if depth+1 > r.ext.opts.maxFormDepth {
		r.addWarning(TextWarningFormDepth, "", fmt.Sprintf("Form XObject %q exceeds maximum nesting depth %d", name, r.ext.opts.maxFormDepth))
		return nil
	}
	data, err := r.ext.decodeStream(stream, r.budget)
	if err != nil {
		return fmt.Errorf("pdfdoc: decode Form XObject %q: %w", name, err)
	}
	formMatrix := identityMatrix
	if matrixObj, ok := stream.Dict.Get("Matrix"); ok {
		resolvedMatrix := r.ext.doc.resolveObject(matrixObj)
		arr, ok := resolvedMatrix.(pdfcore.Array)
		if !ok || len(arr) != 6 {
			r.addWarning(TextWarningMalformedContent, "", fmt.Sprintf("Form XObject %q has an invalid Matrix", name))
			return nil
		}
		values := make([]float64, 6)
		for i := range arr {
			value, ok := pdfcore.IsNumber(r.ext.doc.resolveObject(arr[i]))
			if !ok || !finiteFloat(value) {
				r.addWarning(TextWarningMalformedContent, "", fmt.Sprintf("Form XObject %q has an invalid Matrix", name))
				return nil
			}
			values[i] = value
		}
		formMatrix = matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}
	}
	resources := st.resources
	if resObj, ok := stream.Dict.Get("Resources"); ok {
		if resolvedRes := r.ext.doc.resolveObject(resObj); resolvedRes != nil {
			if resDict, ok := resolvedRes.(pdfcore.Dict); ok {
				resources = resDict
			}
		}
	}
	child := st.cloneForForm(resources, concatMatrix(formMatrix, st.ctm))
	nextActive := active
	if refNum != 0 {
		nextActive = make([]int, len(active)+1)
		copy(nextActive, active)
		nextActive[len(active)] = refNum
	}
	return r.parseAndRun(data, child, depth+1, nextActive)
}

func (r *pageRun) showString(st *execState, raw []byte) error {
	font := st.font
	if font == nil {
		r.addWarning(TextWarningMissingFont, "", "text was shown before a font was selected")
		return nil
	}
	if font.unsupportedCode != "" {
		r.addWarning(font.unsupportedCode, font.warningFont(), font.unsupportedMsg)
		return nil
	}
	if font.vertical {
		r.addWarning(TextWarningVerticalWriting, font.warningFont(), "vertical writing is not supported")
		return nil
	}
	if font.type0 {
		return r.showType0(st, raw)
	}
	return r.showSimple(st, raw)
}

func (r *pageRun) showSimple(st *execState, raw []byte) error {
	font := st.font
	for _, b := range raw {
		code := int(b)
		text, ok := font.textForSimple(code)
		if !ok {
			text = string(unicode.ReplacementChar)
			r.addWarning(TextWarningUnmappedGlyph, font.warningFont(), fmt.Sprintf("character code %d is not mapped to Unicode", code))
		}
		width := font.widthForSimple(code)
		if err := r.emitGlyph(st, text, width); err != nil {
			return err
		}
		r.advanceText(st, width, true, uint32(code))
	}
	return nil
}

func (r *pageRun) showType0(st *execState, raw []byte) error {
	font := st.font
	cmap := font.toUnicode
	fallbackLength := font.cmapFallback
	if fallbackLength <= 0 {
		fallbackLength = 2
	}
	for pos := 0; pos < len(raw); {
		length, value, _ := cmap.splitCode(raw, pos, fallbackLength)
		if length <= 0 {
			break
		}
		codeBytes := raw[pos : pos+length]
		pos += length
		var text string
		var mapped bool
		if cmap != nil {
			text, mapped = cmap.lookup(length, value)
		}
		width := font.widthForCID(value)
		if !mapped {
			if cmap == nil && font.identity {
				if length == 2 && value >= 0xD800 && value <= 0xDBFF && pos+2 <= len(raw) {
					nextValue := rawCode(raw[pos : pos+2])
					if nextValue >= 0xDC00 && nextValue <= 0xDFFF {
						text = decodeUTF16BE(append(append([]byte(nil), codeBytes...), raw[pos:pos+2]...))
						width += font.widthForCID(nextValue)
						pos += 2
						mapped = true
					}
				}
				if !mapped {
					text = decodeUTF16BE(codeBytes)
					mapped = true
				}
			} else {
				text = string(unicode.ReplacementChar)
				r.addWarning(TextWarningUnmappedGlyph, font.warningFont(), fmt.Sprintf("character code %d (length %d) is not mapped to Unicode", value, length))
			}
		}
		if err := r.emitGlyph(st, text, width); err != nil {
			return err
		}
		r.advanceText(st, width, length == 1, value)
	}
	return nil
}

func (r *pageRun) advanceText(st *execState, width1000 float64, singleByte bool, code uint32) {
	if !finiteFloat(width1000) || st.font == nil {
		return
	}
	th := st.horizScale / 100
	tx := ((width1000 / 1000 * st.fontSize) + st.charSpacing) * th
	if singleByte && code == 32 {
		tx += st.wordSpacing * th
	}
	r.adjustText(st, tx)
}

func (r *pageRun) emitGlyph(st *execState, text string, width1000 float64) error {
	if text == "" || st.font == nil {
		return nil
	}
	th := st.horizScale / 100
	if !finiteFloat(th) || !finiteFloat(st.fontSize) || !finiteFloat(st.textRise) {
		return nil
	}
	base := concatMatrix(st.tm, st.ctm)
	if !finiteMatrix(base) {
		return nil
	}
	emToPage := concatMatrix(matrix{
		a: st.fontSize * th,
		d: st.fontSize,
		f: st.textRise,
	}, base)
	if !finiteMatrix(emToPage) {
		return nil
	}
	wEm := width1000 / 1000
	if !finiteFloat(wEm) {
		return nil
	}
	ymin := st.font.descent / 1000
	ymax := st.font.ascent / 1000
	if !finiteFloat(ymin) || !finiteFloat(ymax) || ymax <= ymin {
		ymin, ymax = -0.2, 0.8
	}
	emCorners := [4]Point{
		{X: 0, Y: ymin},
		{X: wEm, Y: ymin},
		{X: wEm, Y: ymax},
		{X: 0, Y: ymax},
	}
	var quad [4]Point
	for i, corner := range emCorners {
		quad[i] = emToPage.apply(corner)
		if !finiteFloat(quad[i].X) || !finiteFloat(quad[i].Y) {
			return nil
		}
	}
	if r.ext.totalGlyphs >= r.ext.opts.maxGlyphs {
		return fmt.Errorf("%w: glyph limit %d exceeded", ErrTextLimit, r.ext.opts.maxGlyphs)
	}
	width := math.Hypot(quad[1].X-quad[0].X, quad[1].Y-quad[0].Y)
	size := st.fontSize * math.Hypot(base.c, base.d)
	if !finiteFloat(width) {
		width = 0
	}
	if !finiteFloat(size) {
		size = 0
	}
	r.ext.totalGlyphs++
	r.result.Glyphs = append(r.result.Glyphs, Glyph{
		Text:  text,
		Quad:  quad,
		Width: width,
		Size:  size,
	})
	return nil
}

// matrix represents the affine transform x' = a*x + c*y + e, y' = b*x + d*y + f.
type matrix struct {
	a, b, c, d, e, f float64
}

var identityMatrix = matrix{a: 1, d: 1}

func translateMatrix(tx, ty float64) matrix {
	return matrix{a: 1, d: 1, e: tx, f: ty}
}

// concatMatrix returns the transform that applies first and then second.
func concatMatrix(first, second matrix) matrix {
	return matrix{
		a: second.a*first.a + second.c*first.b,
		b: second.b*first.a + second.d*first.b,
		c: second.a*first.c + second.c*first.d,
		d: second.b*first.c + second.d*first.d,
		e: second.a*first.e + second.c*first.f + second.e,
		f: second.b*first.e + second.d*first.f + second.f,
	}
}

func (m matrix) apply(p Point) Point {
	return Point{
		X: m.a*p.X + m.c*p.Y + m.e,
		Y: m.b*p.X + m.d*p.Y + m.f,
	}
}

func finiteMatrix(m matrix) bool {
	return finiteFloat(m.a) && finiteFloat(m.b) && finiteFloat(m.c) && finiteFloat(m.d) && finiteFloat(m.e) && finiteFloat(m.f)
}

func finiteFloat(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

type graphicsState struct {
	ctm         matrix
	font        *loadedFont
	fontSize    float64
	charSpacing float64
	wordSpacing float64
	horizScale  float64
	leading     float64
	textRise    float64
	renderMode  int
}

type execState struct {
	ctm         matrix
	font        *loadedFont
	fontSize    float64
	charSpacing float64
	wordSpacing float64
	horizScale  float64
	leading     float64
	textRise    float64
	renderMode  int
	tm          matrix
	tlm         matrix
	inText      bool
	markedDepth int
	resources   pdfcore.Dict
	stack       []graphicsState
}

func newExecState(resources pdfcore.Dict) *execState {
	return &execState{
		ctm:        identityMatrix,
		horizScale: 100,
		tm:         identityMatrix,
		tlm:        identityMatrix,
		resources:  resources,
	}
}

func (st *execState) save() graphicsState {
	return graphicsState{
		ctm:         st.ctm,
		font:        st.font,
		fontSize:    st.fontSize,
		charSpacing: st.charSpacing,
		wordSpacing: st.wordSpacing,
		horizScale:  st.horizScale,
		leading:     st.leading,
		textRise:    st.textRise,
		renderMode:  st.renderMode,
	}
}

func (st *execState) restore(g graphicsState) {
	st.ctm = g.ctm
	st.font = g.font
	st.fontSize = g.fontSize
	st.charSpacing = g.charSpacing
	st.wordSpacing = g.wordSpacing
	st.horizScale = g.horizScale
	st.leading = g.leading
	st.textRise = g.textRise
	st.renderMode = g.renderMode
}

func (st *execState) cloneForForm(resources pdfcore.Dict, ctm matrix) *execState {
	child := *st
	child.ctm = ctm
	child.resources = resources
	child.stack = nil
	child.markedDepth = 0
	return &child
}

func opNumber(op pdfcontent.Operation, index int) (float64, bool) {
	if index < 0 || index >= len(op.Operands) {
		return 0, false
	}
	return pdfcore.IsNumber(op.Operands[index].Value)
}

func opNumbers(op pdfcontent.Operation, count int) ([]float64, bool) {
	if len(op.Operands) < count {
		return nil, false
	}
	out := make([]float64, count)
	for i := 0; i < count; i++ {
		value, ok := pdfcore.IsNumber(op.Operands[i].Value)
		if !ok || !finiteFloat(value) {
			return nil, false
		}
		out[i] = value
	}
	return out, true
}

func opName(op pdfcontent.Operation, index int) (string, bool) {
	if index < 0 || index >= len(op.Operands) {
		return "", false
	}
	name, ok := op.Operands[index].Value.(pdfcore.Name)
	return string(name), ok
}

func opString(op pdfcontent.Operation, index int) ([]byte, bool) {
	if index < 0 || index >= len(op.Operands) {
		return nil, false
	}
	str, ok := op.Operands[index].Value.(pdfcore.String)
	return str.Value, ok
}

func opArray(op pdfcontent.Operation, index int) (pdfcore.Array, bool) {
	if index < 0 || index >= len(op.Operands) {
		return nil, false
	}
	arr, ok := op.Operands[index].Value.(pdfcore.Array)
	return arr, ok
}
