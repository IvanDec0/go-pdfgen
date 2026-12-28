package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type rwMode int

const (
	rwAnalyze rwMode = iota
	rwRewrite
	rwVerify
)

type redactScan struct {
	glyphs         []redactGlyph
	hiddenStripped bool
}

type redactPlan struct {
	page           int
	glyphs         []redactGlyph
	rects          []Rect
	hasTextTargets bool
	targetedGlyphs map[int]bool
	matches        []RedactionMatch
	needsRewrite   bool
}

type contentBudget struct {
	bytesLeft  int
	tokensLeft int
}

type markedContent struct {
	ownHidden    bool
	removedStart bool
}

type redactGraphicsState struct {
	ctm         matrix
	font        *loadedFont
	fontSize    float64
	charSpacing float64
	wordSpacing float64
	horizScale  float64
	leading     float64
	textRise    float64
	renderMode  int
	lineWidth   float64
	miterLimit  float64
	clipBBox    *Rect
}

type redactState struct {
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
	resources   *resourceState
	lineWidth   float64
	miterLimit  float64
	clipBBox    *Rect
	pathBBox    *Rect
	pathScale   float64
	pathOpen    bool
	clipPending bool
	marked      []markedContent
	stack       []redactGraphicsState
}

func newRedactState(resources *resourceState, ctm matrix) *redactState {
	return &redactState{
		ctm:        ctm,
		horizScale: 100,
		tm:         identityMatrix,
		tlm:        identityMatrix,
		resources:  resources,
		lineWidth:  1,
		miterLimit: 10,
		marked:     nil,
		stack:      nil,
	}
}

func (st *redactState) hiddenActive() bool {
	for i := len(st.marked) - 1; i >= 0; i-- {
		if st.marked[i].ownHidden {
			return true
		}
	}
	return false
}

func (st *redactState) save() redactGraphicsState {
	return redactGraphicsState{
		ctm:         st.ctm,
		font:        st.font,
		fontSize:    st.fontSize,
		charSpacing: st.charSpacing,
		wordSpacing: st.wordSpacing,
		horizScale:  st.horizScale,
		leading:     st.leading,
		textRise:    st.textRise,
		renderMode:  st.renderMode,
		lineWidth:   st.lineWidth,
		miterLimit:  st.miterLimit,
		clipBBox:    st.clipBBox,
	}
}

func (st *redactState) restore(g redactGraphicsState) {
	st.ctm = g.ctm
	st.font = g.font
	st.fontSize = g.fontSize
	st.charSpacing = g.charSpacing
	st.wordSpacing = g.wordSpacing
	st.horizScale = g.horizScale
	st.leading = g.leading
	st.textRise = g.textRise
	st.renderMode = g.renderMode
	st.lineWidth = g.lineWidth
	st.miterLimit = g.miterLimit
	st.clipBBox = g.clipBBox
}

func (st *redactState) cloneForForm(resources *resourceState, ctm matrix) *redactState {
	child := *st
	child.ctm = ctm
	child.resources = resources
	child.stack = nil
	child.marked = nil
	child.pathBBox = nil
	child.pathScale = 0
	child.pathOpen = false
	child.clipPending = false
	return &child
}

type streamRewrite struct {
	res    *resourceState
	edits  []pdfcontent.Edit
	usedX  map[string]bool
	pruneX bool
}

func newStreamRewrite(res *resourceState) *streamRewrite {
	return &streamRewrite{res: res, usedX: make(map[string]bool)}
}

type redactEngine struct {
	doc        *Document
	cfg        *redactConfig
	oc         *ocEvaluator
	fontCache  map[int]*loadedFont
	scans      map[int]*redactScan
	plans      map[int]*redactPlan
	report     *RedactReport
	glyphCount int
	issues     []string
	preview    bool
}

type walkState struct {
	eng         *redactEngine
	mode        rwMode
	page        *Page
	pageNum     int
	plan        *redactPlan
	scan        *redactScan
	pageBudget  *contentBudget
	glyphIndex  *int
	verifyIssue func(string)
}

func (w *walkState) pageHasTargets() bool {
	return w.plan != nil && (w.plan.hasTextTargets || len(w.plan.rects) > 0 || len(w.plan.targetedGlyphs) > 0)
}

func (w *walkState) needTextForPage() bool {
	if w.mode == rwVerify {
		return w.plan != nil && len(w.plan.rects) > 0
	}
	return w.pageHasTargets()
}

func (w *walkState) reportWarning(code RedactWarningCode, message string) {
	if w.eng.report == nil {
		return
	}
	for _, existing := range w.eng.report.Warnings {
		if existing.Code == code && existing.Page == w.pageNum && existing.Message == message {
			return
		}
	}
	if len(w.eng.report.Warnings) >= 1024 {
		return
	}
	w.eng.report.Warnings = append(w.eng.report.Warnings, RedactWarning{Code: code, Page: w.pageNum, Message: message})
}

func (w *walkState) addVerifyIssue(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if w.verifyIssue != nil {
		w.verifyIssue(msg)
		return
	}
	w.eng.issues = append(w.eng.issues, msg)
}

func (e *redactEngine) loadFont(res *resourceState, name string) *loadedFont {
	var dict pdfcore.Dict
	if res != nil {
		dict = res.current()
	}
	return e.doc.loadFontResource(dict, name, e.fontCache)
}

func (w *walkState) decodeStream(stream *pdfcore.Stream, budget *contentBudget) ([]byte, error) {
	if stream == nil {
		return nil, nil
	}
	if budget.bytesLeft < 0 {
		return nil, fmt.Errorf("%w: decoded content exceeds limit", ErrRedactLimit)
	}
	limit := budget.bytesLeft
	if limit == 0 {
		limit = 1
	}
	data, err := w.eng.doc.file.DecodeStreamLimit(stream, limit)
	if err != nil {
		if errors.Is(err, pdfcore.ErrStreamLimit) {
			return nil, fmt.Errorf("%w: decoded content exceeds %d bytes", ErrRedactLimit, w.eng.cfg.maxContentBytes)
		}
		return nil, fmt.Errorf("%w: decode content stream: %v", ErrRedactUnsupported, err)
	}
	if len(data) > budget.bytesLeft {
		return nil, fmt.Errorf("%w: decoded content exceeds %d bytes", ErrRedactLimit, w.eng.cfg.maxContentBytes)
	}
	budget.bytesLeft -= len(data)
	return data, nil
}

func (w *walkState) decodePageContent(page *Page, budget *contentBudget) ([]byte, error) {
	obj, ok := page.Dict.Get("Contents")
	if !ok {
		return nil, nil
	}
	var decode func(pdfcore.Object) ([]byte, error)
	decode = func(current pdfcore.Object) ([]byte, error) {
		resolved, err := w.eng.doc.file.Resolve(current)
		if err != nil {
			return nil, fmt.Errorf("%w: resolve page contents: %v", ErrRedactUnsupported, err)
		}
		switch value := resolved.(type) {
		case nil, pdfcore.Null:
			return nil, nil
		case *pdfcore.Stream:
			return w.decodeStream(value, budget)
		case pdfcore.Array:
			var out []byte
			for _, item := range value {
				part, err := decode(item)
				if err != nil {
					return nil, err
				}
				if len(out) > 0 {
					if budget.bytesLeft <= 0 {
						return nil, fmt.Errorf("%w: decoded content exceeds %d bytes", ErrRedactLimit, w.eng.cfg.maxContentBytes)
					}
					budget.bytesLeft--
					out = append(out, '\n')
				}
				out = append(out, part...)
			}
			return out, nil
		default:
			return nil, fmt.Errorf("%w: page Contents is not a stream or array", ErrRedactUnsupported)
		}
	}
	return decode(obj)
}

func (w *walkState) parseContent(data []byte, budget *contentBudget) (*pdfcontent.Stream, error) {
	if budget.tokensLeft <= 0 {
		return nil, fmt.Errorf("%w: content token limit exceeded", ErrRedactLimit)
	}
	stream, err := pdfcontent.Parse(data, pdfcontent.Options{
		MaxTokens: budget.tokensLeft,
		MaxDepth:  pdfcontent.DefaultMaxDepth,
	})
	budget.tokensLeft -= stream.TokenCount
	if budget.tokensLeft < 0 || errors.Is(err, pdfcontent.ErrLimit) {
		return nil, fmt.Errorf("%w: content token limit exceeded", ErrRedactLimit)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: malformed content stream: %v", ErrRedactUnsupported, err)
	}
	return stream, nil
}

func (e *redactEngine) analyzePage(pageNum int, page *Page) (*redactScan, error) {
	scan := &redactScan{}
	plan := e.plans[pageNum]
	if plan == nil {
		plan = &redactPlan{page: pageNum, targetedGlyphs: make(map[int]bool)}
		e.plans[pageNum] = plan
	}
	w := &walkState{
		eng:        e,
		mode:       rwAnalyze,
		page:       page,
		pageNum:    pageNum,
		plan:       plan,
		scan:       scan,
		pageBudget: &contentBudget{bytesLeft: e.cfg.maxContentBytes, tokensLeft: e.cfg.maxTokens},
	}
	res := newResourceState(e.doc, page.Resources)
	state := newRedactState(res, identityMatrix)
	data, err := w.decodePageContent(page, w.pageBudget)
	if err != nil {
		return nil, err
	}
	if len(data) > 0 {
		if err := w.walkContent(data, state, nil, 0, nil); err != nil {
			return nil, err
		}
	}
	e.scans[pageNum] = scan
	return scan, nil
}

func (w *walkState) walkContent(data []byte, st *redactState, out *streamRewrite, depth int, active []int) error {
	if depth > w.eng.cfg.maxFormDepth {
		return fmt.Errorf("%w: Form XObject nesting exceeds %d", ErrRedactLimit, w.eng.cfg.maxFormDepth)
	}
	stream, err := w.parseContent(data, w.pageBudget)
	if err != nil {
		return err
	}
	for _, op := range stream.Ops {
		if err := w.handleOp(op, st, out, depth, active); err != nil {
			return err
		}
	}
	if out != nil && out.pruneX {
		if err := out.res.pruneUnusedXObjects(out.usedX); err != nil {
			return fmt.Errorf("%w: prune XObject resources: %v", ErrRedactUnsupported, err)
		}
	}
	return nil
}

func (w *walkState) malformed(op pdfcontent.Operation, message string) error {
	if w.mode == rwRewrite || w.mode == rwVerify || w.pageHasTargets() || (w.plan != nil) {
		return fmt.Errorf("%w: %s at operator %q byte %d", ErrRedactUnsupported, message, op.Operator, op.OperatorSpan.Start)
	}
	return nil
}

func (w *walkState) handleOp(op pdfcontent.Operation, st *redactState, out *streamRewrite, depth int, active []int) error {
	switch op.Operator {
	case "q":
		if len(st.stack) >= 4096 {
			return fmt.Errorf("%w: graphics state stack limit exceeded", ErrRedactLimit)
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
			return w.malformed(op, "cm has invalid operands")
		}
		next := concatMatrix(matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}, st.ctm)
		if !finiteMatrix(next) {
			return w.malformed(op, "cm produces a non-finite matrix")
		}
		st.ctm = next
	case "w":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "w has an invalid operand")
		}
		st.lineWidth = value
	case "M":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "M has an invalid operand")
		}
		st.miterLimit = value
	case "gs":
		name, ok := opName(op, 0)
		if !ok {
			return w.malformed(op, "gs has an invalid operand")
		}
		entry, found := st.resources.lookupEntry("ExtGState", name)
		if found {
			if resolved, err := w.eng.doc.file.Resolve(entry); err == nil {
				if gs, ok := resolved.(pdfcore.Dict); ok {
					if value, ok := w.eng.doc.resolveFloat(gs, "LW"); ok && finiteFloat(value) {
						st.lineWidth = value
					}
					if value, ok := w.eng.doc.resolveFloat(gs, "ML"); ok && finiteFloat(value) {
						st.miterLimit = value
					}
				}
			}
		}
	case "BT":
		st.tm = identityMatrix
		st.tlm = identityMatrix
		st.inText = true
	case "ET":
		st.inText = false
	case "Tf":
		name, okName := opName(op, 0)
		size, okSize := opNumber(op, 1)
		if !okName || !okSize || !finiteFloat(size) {
			return w.malformed(op, "Tf has invalid operands")
		}
		font := w.eng.loadFont(st.resources, name)
		st.font = font
		st.fontSize = size
	case "Tm":
		values, ok := opNumbers(op, 6)
		if !ok {
			return w.malformed(op, "Tm has invalid operands")
		}
		m := matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}
		if !finiteMatrix(m) {
			return w.malformed(op, "Tm has a non-finite matrix")
		}
		st.tm = m
		st.tlm = m
	case "Td":
		values, ok := opNumbers(op, 2)
		if !ok {
			return w.malformed(op, "Td has invalid operands")
		}
		moveRedactTextLine(st, values[0], values[1])
	case "TD":
		values, ok := opNumbers(op, 2)
		if !ok {
			return w.malformed(op, "TD has invalid operands")
		}
		st.leading = -values[1]
		moveRedactTextLine(st, values[0], values[1])
	case "T*":
		moveRedactTextLine(st, 0, -st.leading)
	case "TL":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "TL has an invalid operand")
		}
		st.leading = value
	case "Tc":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "Tc has an invalid operand")
		}
		st.charSpacing = value
	case "Tw":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "Tw has an invalid operand")
		}
		st.wordSpacing = value
	case "Tz":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "Tz has an invalid operand")
		}
		st.horizScale = value
	case "Ts":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "Ts has an invalid operand")
		}
		st.textRise = value
	case "Tr":
		value, ok := opNumber(op, 0)
		if !ok || !finiteFloat(value) {
			return w.malformed(op, "Tr has an invalid operand")
		}
		st.renderMode = int(value)
	case "Tj", "TJ", "'", "\"":
		return w.handleTextShow(op, st, out)
	case "BMC":
		removed := st.hiddenActive()
		st.marked = append(st.marked, markedContent{removedStart: removed})
		if removed && w.mode == rwRewrite {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
		}
	case "BDC":
		return w.handleBDC(op, st, out)
	case "EMC":
		if len(st.marked) > 0 {
			entry := st.marked[len(st.marked)-1]
			st.marked = st.marked[:len(st.marked)-1]
			if entry.removedStart && w.mode == rwRewrite {
				out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
			}
		}
	case "Do":
		return w.handleDo(op, st, out, depth, active)
	case "BI":
		return w.handleInlineImage(op, st, out)
	case "sh":
		return w.handleShading(op, st, out)
	case "m":
		return w.pathMove(op, st)
	case "l":
		return w.pathLine(op, st)
	case "c":
		return w.pathCurve(op.Operator, op, st, 6)
	case "v", "y":
		return w.pathCurve(op.Operator, op, st, 4)
	case "re":
		return w.pathRect(op, st)
	case "h":
		// Closing the subpath does not change the bounding box.
	case "W", "W*":
		st.clipPending = true
	case "S", "s", "f", "F", "f*", "B", "B*", "b", "b*":
		return w.pathPaint(op, st, out)
	case "n":
		if st.clipPending && st.pathBBox != nil {
			applyClipBBox(st, *st.pathBBox)
		}
		st.resetPath()
	}
	return nil
}

func (st *redactState) resetPath() {
	st.pathBBox = nil
	st.pathScale = 0
	st.pathOpen = false
	st.clipPending = false
}

func moveRedactTextLine(st *redactState, tx, ty float64) {
	if !finiteFloat(tx) || !finiteFloat(ty) {
		return
	}
	next := concatMatrix(translateMatrix(tx, ty), st.tlm)
	if finiteMatrix(next) {
		st.tlm = next
		st.tm = next
	}
}

func applyClipBBox(st *redactState, box Rect) {
	if st.clipBBox == nil {
		cloned := box
		st.clipBBox = &cloned
		return
	}
	if clipped, ok := rectIntersect(*st.clipBBox, box); ok {
		st.clipBBox = &clipped
	} else {
		empty := Rect{X1: box.X1, Y1: box.Y1, X2: box.X1, Y2: box.Y1}
		st.clipBBox = &empty
	}
}

func (w *walkState) handleBDC(op pdfcontent.Operation, st *redactState, out *streamRewrite) error {
	wasHidden := st.hiddenActive()
	oc, err := w.eng.oc.markedContentOC(op, st.resources)
	if err != nil {
		return err
	}
	if oc == ocUnknown {
		return fmt.Errorf("%w: page %d optional content visibility cannot be determined", ErrRedactOptionalContent, w.pageNum)
	}
	switch oc {
	case ocHidden:
		if w.mode == rwVerify {
			w.addVerifyIssue("page %d hidden optional content marked content remains", w.pageNum)
			st.marked = append(st.marked, markedContent{ownHidden: true})
			return nil
		}
		if w.eng.cfg.optionalPolicy == OptionalContentRefuse {
			return fmt.Errorf("%w: page %d contains hidden optional content", ErrRedactOptionalContent, w.pageNum)
		}
		st.marked = append(st.marked, markedContent{ownHidden: true, removedStart: true})
		if w.scan != nil {
			w.scan.hiddenStripped = true
		}
		if w.mode == rwRewrite {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
			if w.eng.report != nil {
				w.eng.report.HiddenLayersStripped++
				w.reportWarning(RedactWarningHiddenOCGStripped, "hidden optional content marked content stripped")
			}
		}
	case ocVisible, ocNotOptional:
		removed := wasHidden
		st.marked = append(st.marked, markedContent{removedStart: removed})
		if removed && w.mode == rwRewrite {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
		}
	}
	return nil
}

// --- Text decoding and geometry ---

type textToken struct {
	start      int
	end        int
	text       string
	unmapped   bool
	width1000  float64
	singleByte bool
	code       uint32
}

func decodeTextTokens(font *loadedFont, raw []byte) []textToken {
	if font == nil {
		return nil
	}
	if font.type0 {
		return decodeType0Tokens(font, raw)
	}
	tokens := make([]textToken, 0, len(raw))
	for i, b := range raw {
		code := int(b)
		text, ok := font.textForSimple(code)
		unmapped := false
		if !ok {
			text = string(unicode.ReplacementChar)
			unmapped = true
		} else if strings.ContainsRune(text, unicode.ReplacementChar) {
			unmapped = true
		}
		width := font.widthForSimple(code)
		tokens = append(tokens, textToken{
			start: i, end: i + 1, text: text, unmapped: unmapped,
			width1000: width, singleByte: true, code: uint32(code),
		})
	}
	return tokens
}

func decodeType0Tokens(font *loadedFont, raw []byte) []textToken {
	cmap := font.toUnicode
	fallbackLength := font.cmapFallback
	if fallbackLength <= 0 {
		fallbackLength = 2
	}
	var tokens []textToken
	for pos := 0; pos < len(raw); {
		codeStart := pos
		length, value, _ := cmap.splitCode(raw, pos, fallbackLength)
		if length <= 0 {
			break
		}
		if pos+length > len(raw) {
			length = len(raw) - pos
		}
		codeBytes := raw[pos : pos+length]
		pos += length
		width := font.widthForCID(value)
		var text string
		var mapped bool
		if cmap != nil {
			text, mapped = cmap.lookup(length, value)
		}
		unmapped := false
		if !mapped {
			if cmap == nil && font.identity {
				if length == 2 && value >= 0xD800 && value <= 0xDBFF && pos+2 <= len(raw) {
					nextValue := rawCode(raw[pos : pos+2])
					if nextValue >= 0xDC00 && nextValue <= 0xDFFF {
						combined := make([]byte, 0, len(codeBytes)+2)
						combined = append(combined, codeBytes...)
						combined = append(combined, raw[pos:pos+2]...)
						text = decodeUTF16BE(combined)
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
				unmapped = true
			}
		}
		if strings.ContainsRune(text, unicode.ReplacementChar) {
			unmapped = true
		}
		tokens = append(tokens, textToken{
			start: codeStart, end: pos, text: text, unmapped: unmapped,
			width1000: width, singleByte: length == 1, code: value,
		})
	}
	return tokens
}

func redactGlyphGeometry(st *redactState, font *loadedFont, width1000 float64) (quad [4]Point, width, size float64, ok bool) {
	if font == nil || st == nil {
		return quad, 0, 0, false
	}
	th := st.horizScale / 100
	if !finiteFloat(th) || !finiteFloat(st.fontSize) || !finiteFloat(st.textRise) {
		return quad, 0, 0, false
	}
	base := concatMatrix(st.tm, st.ctm)
	if !finiteMatrix(base) {
		return quad, 0, 0, false
	}
	emToPage := concatMatrix(matrix{
		a: st.fontSize * th,
		d: st.fontSize,
		f: st.textRise,
	}, base)
	if !finiteMatrix(emToPage) {
		return quad, 0, 0, false
	}
	wEm := width1000 / 1000
	if !finiteFloat(wEm) {
		return quad, 0, 0, false
	}
	ymin := font.descent / 1000
	ymax := font.ascent / 1000
	if !finiteFloat(ymin) || !finiteFloat(ymax) || ymax <= ymin {
		ymin, ymax = -0.2, 0.8
	}
	emCorners := [4]Point{
		{X: 0, Y: ymin},
		{X: wEm, Y: ymin},
		{X: wEm, Y: ymax},
		{X: 0, Y: ymax},
	}
	for i, corner := range emCorners {
		quad[i] = emToPage.apply(corner)
		if !finitePoint(quad[i]) {
			return quad, 0, 0, false
		}
	}
	width = math.Hypot(quad[1].X-quad[0].X, quad[1].Y-quad[0].Y)
	size = st.fontSize * math.Hypot(base.c, base.d)
	if !finiteFloat(width) {
		width = 0
	}
	if !finiteFloat(size) {
		size = 0
	}
	return quad, width, size, true
}

func advanceRedactState(st *redactState, font *loadedFont, token textToken) {
	if font == nil || !finiteFloat(token.width1000) {
		return
	}
	th := st.horizScale / 100
	tx := ((token.width1000 / 1000 * st.fontSize) + st.charSpacing) * th
	if token.singleByte && token.code == 32 {
		tx += st.wordSpacing * th
	}
	if !finiteFloat(tx) {
		return
	}
	next := concatMatrix(translateMatrix(tx, 0), st.tm)
	if finiteMatrix(next) {
		st.tm = next
	}
}

func adjustRedactText(st *redactState, tx float64) {
	if !finiteFloat(tx) {
		return
	}
	next := concatMatrix(translateMatrix(tx, 0), st.tm)
	if finiteMatrix(next) {
		st.tm = next
	}
}

func tokenAdvanceDistance(st *redactState, token textToken) float64 {
	if !finiteFloat(token.width1000) {
		return 0
	}
	th := st.horizScale / 100
	tx := ((token.width1000 / 1000 * st.fontSize) + st.charSpacing) * th
	if token.singleByte && token.code == 32 {
		tx += st.wordSpacing * th
	}
	if !finiteFloat(tx) {
		return 0
	}
	return tx
}

func tjAdjustmentNumber(distance, fontSize, horizScale float64) string {
	denom := fontSize * (horizScale / 100)
	if !finiteFloat(denom) || math.Abs(denom) < 1e-12 {
		return ""
	}
	value := -1000 * distance / denom
	if !finiteFloat(value) || math.Abs(value) < 1e-9 {
		return ""
	}
	return pdfcore.FormatReal(value)
}

func hexPDFString(data []byte) string {
	if len(data) == 0 {
		return "<>"
	}
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(2 + len(data)*2)
	b.WriteByte('<')
	for _, c := range data {
		b.WriteByte(digits[c>>4])
		b.WriteByte(digits[c&0x0F])
	}
	b.WriteByte('>')
	return b.String()
}

func tjArray(elems []string) string {
	return "[" + strings.Join(elems, " ") + "] TJ"
}

func (w *walkState) unsupportedTextShow(op pdfcontent.Operation, st *redactState, font *loadedFont, rawBytes int) error {
	hidden := st.hiddenActive()
	name := "font"
	if font != nil {
		name = font.warningFont()
	}
	if hidden {
		return fmt.Errorf("%w: page %d hidden optional content uses unsupported %s", ErrRedactUnsupported, w.pageNum, name)
	}
	if w.plan != nil && w.plan.hasTextTargets {
		return fmt.Errorf("%w: page %d uses unsupported %s; text targets cannot be verified", ErrRedactUnsupported, w.pageNum, name)
	}
	if w.plan != nil && len(w.plan.rects) > 0 {
		quad, ok := conservativeTextRunQuad(st, font, rawBytes)
		if ok {
			for _, rect := range w.plan.rects {
				if quadIntersectsRect(quad, rect) {
					return fmt.Errorf("%w: page %d unsupported %s intersects a region target", ErrRedactUnsupported, w.pageNum, name)
				}
			}
		} else {
			return fmt.Errorf("%w: page %d unsupported %s could intersect a region target", ErrRedactUnsupported, w.pageNum, name)
		}
	}
	if w.mode == rwVerify {
		// Conservative verification: refuse if a region target page contains
		// unsupported text whose bbox cannot be established.
		return nil
	}
	return nil
}

func conservativeTextRunQuad(st *redactState, font *loadedFont, rawBytes int) ([4]Point, bool) {
	if rawBytes < 1 {
		rawBytes = 1
	}
	size := st.fontSize
	if !finiteFloat(size) || size == 0 {
		size = 1
	}
	th := st.horizScale / 100
	if !finiteFloat(th) || th == 0 {
		th = 1
	}
	widthEm := float64(rawBytes)
	if widthEm > 4096 {
		widthEm = 4096
	}
	ascent, descent := 0.8, -0.2
	if font != nil {
		if finiteFloat(font.ascent) && finiteFloat(font.descent) && font.ascent > 0 && font.descent < 0 {
			ascent, descent = font.ascent/1000, font.descent/1000
		}
	}
	base := concatMatrix(st.tm, st.ctm)
	if !finiteMatrix(base) {
		return [4]Point{}, false
	}
	emToPage := concatMatrix(matrix{a: size * th, d: size, f: st.textRise}, base)
	if !finiteMatrix(emToPage) {
		return [4]Point{}, false
	}
	quad := [4]Point{
		emToPage.apply(Point{X: 0, Y: descent}),
		emToPage.apply(Point{X: widthEm, Y: descent}),
		emToPage.apply(Point{X: widthEm, Y: ascent}),
		emToPage.apply(Point{X: 0, Y: ascent}),
	}
	for _, p := range quad {
		if !finitePoint(p) {
			return quad, false
		}
	}
	return quad, true
}

// processStringTokens decodes raw PDF string bytes using font and advances st.
// It returns TJ array elements for rewrite mode when glyphs are removed.
func (w *walkState) processStringTokens(raw []byte, st *redactState, font *loadedFont, hidden bool) ([]string, bool, error) {
	tokens := decodeTextTokens(font, raw)
	needText := hidden || w.needTextForPage()
	if !needText {
		return nil, false, nil
	}
	var elems []string
	var kept []byte
	removedDistance := 0.0
	changed := false
	flushKept := func() {
		if len(kept) > 0 {
			elems = append(elems, hexPDFString(kept))
			kept = nil
		}
	}
	flushAdvance := func() {
		if removedDistance == 0 {
			return
		}
		if number := tjAdjustmentNumber(removedDistance, st.fontSize, st.horizScale); number != "" {
			elems = append(elems, number)
		}
		removedDistance = 0
	}
	for _, token := range tokens {
		emitted := token.text != ""
		removed := false
		quadOK := false
		var quad [4]Point
		if emitted {
			quad, _, _, quadOK = redactGlyphGeometry(st, font, token.width1000)
		}
		switch w.mode {
		case rwAnalyze:
			if !hidden && emitted && quadOK {
				if token.unmapped && w.plan != nil && w.plan.hasTextTargets {
					return nil, false, fmt.Errorf("%w: page %d has an unmapped glyph; text targets cannot be verified", ErrRedactUnsupported, w.pageNum)
				}
				if w.eng.glyphCount >= w.eng.cfg.maxGlyphs {
					return nil, false, fmt.Errorf("%w: glyph limit %d exceeded", ErrRedactLimit, w.eng.cfg.maxGlyphs)
				}
				w.eng.glyphCount++
				w.scan.glyphs = append(w.scan.glyphs, redactGlyph{
					Text: token.text, Quad: quad, Width: math.Hypot(quad[1].X-quad[0].X, quad[1].Y-quad[0].Y),
					Size: st.fontSize, Unmapped: token.unmapped,
				})
			}
		case rwRewrite:
			if hidden {
				removed = true
				changed = true
				if emitted && w.eng.report != nil {
					w.eng.report.GlyphsRemoved++
				}
				if emitted {
					removedDistance += tokenAdvanceDistance(st, token)
				} else {
					removedDistance += tokenAdvanceDistance(st, token)
				}
				// Kept remains empty for hidden content.
				advanceRedactState(st, font, token)
				continue
			}
			if emitted && quadOK && w.plan != nil {
				if w.glyphIndex == nil {
					return nil, false, fmt.Errorf("%w: missing glyph index state", ErrRedactVerification)
				}
				idx := *w.glyphIndex
				if idx >= len(w.plan.glyphs) {
					return nil, false, fmt.Errorf("%w: glyph sequence mismatch on page %d", ErrRedactVerification, w.pageNum)
				}
				*w.glyphIndex++
				if w.plan.targetedGlyphs[idx] {
					removed = true
				}
				if !removed && len(w.plan.rects) > 0 {
					for _, rect := range w.plan.rects {
						if quadIntersectsRect(quad, rect) {
							removed = true
							break
						}
					}
				}
			} else if emitted && !quadOK && w.plan != nil && len(w.plan.rects) > 0 {
				// Analyze did not record this glyph, matching extraction.
			}
			if removed {
				changed = true
				if emitted && w.eng.report != nil {
					w.eng.report.GlyphsRemoved++
				}
				removedDistance += tokenAdvanceDistance(st, token)
			} else {
				if removedDistance != 0 {
					flushKept()
					flushAdvance()
				}
				kept = append(kept, raw[token.start:token.end]...)
			}
		case rwVerify:
			if emitted && quadOK && !hidden && w.plan != nil && len(w.plan.rects) > 0 {
				for _, rect := range w.plan.rects {
					if quadIntersectsRect(quad, rect) {
						w.addVerifyIssue("page %d glyph %q intersects a region target", w.pageNum, token.text)
						break
					}
				}
			}
		}
		advanceRedactState(st, font, token)
	}
	if w.mode == rwRewrite && changed && !hidden {
		flushKept()
		flushAdvance()
	} else if w.mode == rwRewrite && hidden && changed {
		// Hidden content may still have accumulated advance; emit one number.
		if len(kept) > 0 {
			flushKept()
		}
		flushAdvance()
	}
	if !changed {
		return nil, false, nil
	}
	if w.mode != rwRewrite {
		return nil, true, nil
	}
	return elems, true, nil
}

func (w *walkState) textOpStrings(op pdfcontent.Operation) ([][]byte, bool) {
	switch op.Operator {
	case "Tj", "'":
		raw, ok := opString(op, 0)
		if !ok {
			return nil, false
		}
		return [][]byte{raw}, true
	case "\"":
		if len(op.Operands) < 3 {
			return nil, false
		}
		if _, ok := opNumber(op, 0); !ok {
			return nil, false
		}
		if _, ok := opNumber(op, 1); !ok {
			return nil, false
		}
		raw, ok := opString(op, 2)
		if !ok {
			return nil, false
		}
		return [][]byte{raw}, true
	case "TJ":
		arr, ok := opArray(op, 0)
		if !ok {
			return nil, false
		}
		var out [][]byte
		for _, item := range arr {
			if s, ok := item.(pdfcore.String); ok {
				out = append(out, s.Value)
			} else if _, ok := pdfcore.IsNumber(item); !ok {
				return nil, false
			}
		}
		return out, true
	}
	return nil, false
}

func (w *walkState) handleTextShow(op pdfcontent.Operation, st *redactState, out *streamRewrite) error {
	stringsList, ok := w.textOpStrings(op)
	if !ok {
		return w.malformed(op, "text show operator has invalid operands")
	}
	// Operator-specific state updates happen before glyph decoding.
	var wordSpacing, charSpacing float64
	switch op.Operator {
	case "\"":
		wordSpacing, _ = opNumber(op, 0)
		charSpacing, _ = opNumber(op, 1)
		st.wordSpacing = wordSpacing
		st.charSpacing = charSpacing
		moveRedactTextLine(st, 0, -st.leading)
	case "'":
		moveRedactTextLine(st, 0, -st.leading)
	}
	hidden := st.hiddenActive()
	totalBytes := 0
	for _, raw := range stringsList {
		totalBytes += len(raw)
	}
	font := st.font
	unsupported := font == nil || font.unsupportedCode != "" || font.vertical
	if unsupported {
		if totalBytes == 0 {
			return nil
		}
		if err := w.unsupportedTextShow(op, st, font, totalBytes); err != nil {
			return err
		}
		return nil
	}
	if op.Operator == "TJ" {
		arr, _ := opArray(op, 0)
		var outElems []string
		anyChanged := false
		for _, item := range arr {
			switch value := item.(type) {
			case pdfcore.String:
				elems, changed, err := w.processStringTokens(value.Value, st, font, hidden)
				if err != nil {
					return err
				}
				if changed {
					anyChanged = true
					if w.mode == rwRewrite {
						outElems = append(outElems, elems...)
					}
				} else if w.mode == rwRewrite {
					outElems = append(outElems, hexPDFString(value.Value))
				}
			default:
				if number, ok := pdfcore.IsNumber(item); ok {
					if w.mode == rwRewrite {
						outElems = append(outElems, pdfcore.FormatReal(number))
					}
					tx := -number / 1000 * st.fontSize * (st.horizScale / 100)
					adjustRedactText(st, tx)
				} else {
					return w.malformed(op, "TJ array has a non-number/non-string element")
				}
			}
		}
		if anyChanged && w.mode == rwRewrite {
			replacement := ""
			if len(outElems) > 0 {
				replacement = tjArray(outElems) + "\n"
			}
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte(replacement)})
			if w.eng.report != nil {
				w.eng.report.TextOpsRewritten++
			}
		}
		return nil
	}
	// Tj, ', "
	raw := stringsList[0]
	elems, changed, err := w.processStringTokens(raw, st, font, hidden)
	if err != nil {
		return err
	}
	if !changed || w.mode != rwRewrite {
		return nil
	}
	replacement := ""
	switch op.Operator {
	case "Tj":
		if len(elems) > 0 {
			replacement = tjArray(elems) + "\n"
		}
	case "'":
		replacement = "T*"
		if len(elems) > 0 {
			replacement += " " + tjArray(elems)
		}
		replacement += "\n"
	case "\"":
		word, _ := opNumber(op, 0)
		char, _ := opNumber(op, 1)
		replacement = pdfcore.FormatReal(word) + " Tw " + pdfcore.FormatReal(char) + " Tc T*"
		if len(elems) > 0 {
			replacement += " " + tjArray(elems)
		}
		replacement += "\n"
	}
	out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte(replacement)})
	if w.eng.report != nil {
		w.eng.report.TextOpsRewritten++
	}
	return nil
}

// --- Path tracking ---

func (w *walkState) addPathPoint(st *redactState, x, y float64) error {
	if !finiteFloat(x) || !finiteFloat(y) {
		return fmt.Errorf("%w: path operand is not finite", ErrRedactUnsupported)
	}
	p := st.ctm.apply(Point{X: x, Y: y})
	if !finitePoint(p) {
		return fmt.Errorf("%w: transformed path point is not finite", ErrRedactUnsupported)
	}
	if st.pathBBox == nil {
		st.pathBBox = &Rect{X1: p.X, Y1: p.Y, X2: p.X, Y2: p.Y}
	} else {
		st.pathBBox.X1 = math.Min(st.pathBBox.X1, p.X)
		st.pathBBox.Y1 = math.Min(st.pathBBox.Y1, p.Y)
		st.pathBBox.X2 = math.Max(st.pathBBox.X2, p.X)
		st.pathBBox.Y2 = math.Max(st.pathBBox.Y2, p.Y)
	}
	scale := matrixScale(st.ctm)
	if scale > st.pathScale {
		st.pathScale = scale
	}
	st.pathOpen = true
	return nil
}

func (w *walkState) pathMove(op pdfcontent.Operation, st *redactState) error {
	values, ok := opNumbers(op, 2)
	if !ok {
		return w.malformed(op, "m has invalid operands")
	}
	return w.addPathPoint(st, values[0], values[1])
}

func (w *walkState) pathLine(op pdfcontent.Operation, st *redactState) error {
	values, ok := opNumbers(op, 2)
	if !ok {
		return w.malformed(op, "l has invalid operands")
	}
	return w.addPathPoint(st, values[0], values[1])
}

func (w *walkState) pathCurve(operator string, op pdfcontent.Operation, st *redactState, count int) error {
	values, ok := opNumbers(op, count)
	if !ok {
		return w.malformed(op, operator+" has invalid operands")
	}
	switch operator {
	case "c":
		if err := w.addPathPoint(st, values[0], values[1]); err != nil {
			return err
		}
		if err := w.addPathPoint(st, values[2], values[3]); err != nil {
			return err
		}
		return w.addPathPoint(st, values[4], values[5])
	case "v":
		if err := w.addPathPoint(st, values[0], values[1]); err != nil {
			return err
		}
		return w.addPathPoint(st, values[2], values[3])
	case "y":
		if err := w.addPathPoint(st, values[0], values[1]); err != nil {
			return err
		}
		return w.addPathPoint(st, values[2], values[3])
	}
	return nil
}

func (w *walkState) pathRect(op pdfcontent.Operation, st *redactState) error {
	values, ok := opNumbers(op, 4)
	if !ok {
		return w.malformed(op, "re has invalid operands")
	}
	x, y, width, height := values[0], values[1], values[2], values[3]
	corners := [4][2]float64{{x, y}, {x + width, y}, {x + width, y + height}, {x, y + height}}
	for _, corner := range corners {
		if err := w.addPathPoint(st, corner[0], corner[1]); err != nil {
			return err
		}
	}
	return nil
}

func isStrokedPaint(op string) bool {
	switch op {
	case "S", "s", "B", "B*", "b", "b*":
		return true
	}
	return false
}

func (w *walkState) pathPaint(op pdfcontent.Operation, st *redactState, out *streamRewrite) error {
	if st.clipPending && st.pathBBox != nil {
		applyClipBBox(st, *st.pathBBox)
	}
	hidden := st.hiddenActive()
	if st.pathBBox != nil {
		box := *st.pathBBox
		if isStrokedPaint(op.Operator) {
			scale := st.pathScale
			if current := matrixScale(st.ctm); current > scale {
				scale = current
			}
			lineWidth := st.lineWidth
			if !finiteFloat(lineWidth) || lineWidth <= 0 {
				lineWidth = 1
			}
			miter := st.miterLimit
			if !finiteFloat(miter) || miter <= 0 {
				miter = 10
			}
			margin := 0.5 * lineWidth * scale * miter
			if !finiteFloat(margin) || margin < 0 {
				margin = 1
			}
			box = expandRect(box, margin)
		}
		if hidden {
			if w.mode == rwRewrite {
				out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("n")})
				if w.eng.report != nil {
					w.eng.report.PathsNeutralized++
				}
			}
		} else if w.plan != nil && len(w.plan.rects) > 0 {
			intersects := false
			for _, rect := range w.plan.rects {
				if rectsIntersect(box, rect) {
					intersects = true
					break
				}
			}
			if intersects {
				switch w.mode {
				case rwRewrite:
					out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("n")})
					if w.eng.report != nil {
						w.eng.report.PathsNeutralized++
					}
				case rwVerify:
					w.addVerifyIssue("page %d painted path intersects a region target", w.pageNum)
				}
			}
		}
	} else if hidden && w.mode == rwRewrite {
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("n")})
		if w.eng.report != nil {
			w.eng.report.PathsNeutralized++
		}
	}
	st.resetPath()
	return nil
}

func (w *walkState) shadingClipBBox(st *redactState) Rect {
	if st.clipBBox != nil {
		return *st.clipBBox
	}
	// Without an explicit clipping path, a shading may cover the page. Use
	// the page CropBox (or MediaBox) as the visible bound; if it cannot be
	// established, use an unbounded rectangle.
	if w.page != nil {
		box := w.page.CropBox
		if normalized, ok := normalizeRedactRect(box); ok {
			return expandRect(normalized, 1)
		}
		if normalized, ok := normalizeRedactRect(w.page.MediaBox); ok {
			return expandRect(normalized, 1)
		}
	}
	return Rect{X1: -1e9, Y1: -1e9, X2: 1e9, Y2: 1e9}
}

func (w *walkState) handleShading(op pdfcontent.Operation, st *redactState, out *streamRewrite) error {
	hidden := st.hiddenActive()
	if hidden {
		if w.mode == rwRewrite {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("n")})
			if w.eng.report != nil {
				w.eng.report.ShadingsNeutralized++
			}
		}
		return nil
	}
	if w.plan == nil || len(w.plan.rects) == 0 {
		return nil
	}
	clip := w.shadingClipBBox(st)
	intersects := false
	for _, rect := range w.plan.rects {
		if rectsIntersect(clip, rect) {
			intersects = true
			break
		}
	}
	if !intersects {
		return nil
	}
	switch w.mode {
	case rwRewrite:
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("n")})
		if w.eng.report != nil {
			w.eng.report.ShadingsNeutralized++
		}
		w.reportWarning(RedactWarningShadingNeutralized, "shading neutralized because its clip region may overlap a target")
	case rwVerify:
		w.addVerifyIssue("page %d shading may intersect a region target", w.pageNum)
	}
	return nil
}

// --- Inline images and Do ---

func (st *redactState) unitSquareQuad() ([4]Point, bool) {
	corners := [4]Point{{0, 0}, {1, 0}, {1, 1}, {0, 1}}
	var quad [4]Point
	for i, corner := range corners {
		p := st.ctm.apply(corner)
		if !finitePoint(p) {
			return quad, false
		}
		quad[i] = p
	}
	return quad, true
}

func (w *walkState) handleInlineImage(op pdfcontent.Operation, st *redactState, out *streamRewrite) error {
	hidden := st.hiddenActive()
	if hidden {
		if w.mode == rwRewrite {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
			if w.eng.report != nil {
				w.eng.report.InlineImagesRemoved++
			}
		}
		return nil
	}
	if w.plan == nil || len(w.plan.rects) == 0 {
		return nil
	}
	quad, ok := st.unitSquareQuad()
	if !ok {
		return fmt.Errorf("%w: inline image has a non-finite transform", ErrRedactUnsupported)
	}
	intersects := false
	for _, rect := range w.plan.rects {
		if quadIntersectsRect(quad, rect) {
			intersects = true
			break
		}
	}
	if !intersects {
		return nil
	}
	switch w.mode {
	case rwVerify:
		w.addVerifyIssue("page %d inline image intersects a region target", w.pageNum)
	case rwAnalyze:
		if !w.eng.cfg.removeUnsupInline {
			return fmt.Errorf("%w: page %d inline image intersects a region target", ErrRedactUnsupported, w.pageNum)
		}
	case rwRewrite:
		if !w.eng.cfg.removeUnsupInline {
			return fmt.Errorf("%w: page %d inline image intersects a region target", ErrRedactUnsupported, w.pageNum)
		}
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
		if w.eng.report != nil {
			w.eng.report.InlineImagesRemoved++
		}
		w.reportWarning(RedactWarningUnsupportedImageRemoved, "intersecting inline image removed")
	}
	return nil
}

func (w *walkState) handleDo(op pdfcontent.Operation, st *redactState, out *streamRewrite, depth int, active []int) error {
	name, ok := opName(op, 0)
	if !ok {
		return w.malformed(op, "Do has an invalid operand")
	}
	entry, found := st.resources.lookupEntry("XObject", name)
	if !found {
		if out != nil {
			out.usedX[name] = true
		}
		return nil
	}
	resolved, err := w.eng.doc.file.Resolve(entry)
	if err != nil {
		return fmt.Errorf("%w: resolve XObject %q: %v", ErrRedactUnsupported, name, err)
	}
	stream, ok := resolved.(*pdfcore.Stream)
	if !ok {
		if out != nil {
			out.usedX[name] = true
		}
		return nil
	}
	oc, hasOC := w.eng.oc.xobjectOC(stream, st.resources)
	if hasOC {
		if oc == ocUnknown {
			return fmt.Errorf("%w: page %d XObject %q optional content visibility cannot be determined", ErrRedactOptionalContent, w.pageNum, name)
		}
		if oc == ocHidden {
			switch w.mode {
			case rwVerify:
				w.addVerifyIssue("page %d hidden optional content XObject %q remains", w.pageNum, name)
				return nil
			case rwAnalyze, rwRewrite:
				if w.eng.cfg.optionalPolicy == OptionalContentRefuse {
					return fmt.Errorf("%w: page %d XObject %q is hidden optional content", ErrRedactOptionalContent, w.pageNum, name)
				}
				if w.scan != nil {
					w.scan.hiddenStripped = true
				}
				if w.mode == rwRewrite {
					out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
					out.pruneX = true
					if w.eng.report != nil {
						w.eng.report.HiddenLayersStripped++
					}
					w.reportWarning(RedactWarningHiddenOCGStripped, "hidden optional content XObject removed")
				}
				return nil
			}
		}
	}
	hidden := st.hiddenActive()
	if hidden {
		switch w.mode {
		case rwAnalyze:
			return nil
		case rwRewrite:
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
			out.pruneX = true
			if w.eng.report != nil {
				subtype, _ := stream.Dict.NameValue("Subtype")
				if subtype == "Image" {
					w.eng.report.ImagesRemoved++
				} else {
					w.eng.report.FormsRedacted++
				}
			}
			return nil
		case rwVerify:
			// Outer hidden marked content issue was already recorded.
			return nil
		}
	}
	subtype, _ := stream.Dict.NameValue("Subtype")
	switch subtype {
	case "Image":
		if w.mode == rwRewrite {
			return w.handleImageRewrite(op, name, stream, st, out)
		}
		if w.mode == rwVerify {
			return w.handleImageVerify(op, name, stream, st)
		}
		return nil
	case "Form":
		return w.handleFormDo(op, name, stream, st, out, depth, active)
	default:
		if w.pageHasTargets() || w.mode == rwRewrite {
			return fmt.Errorf("%w: page %d XObject %q has unsupported subtype %q", ErrRedactUnsupported, w.pageNum, name, subtype)
		}
		if out != nil {
			out.usedX[name] = true
		}
		return nil
	}
}

func (w *walkState) handleFormDo(op pdfcontent.Operation, name string, stream *pdfcore.Stream, st *redactState, out *streamRewrite, depth int, active []int) error {
	if depth+1 > w.eng.cfg.maxFormDepth {
		return fmt.Errorf("%w: Form XObject depth exceeds %d", ErrRedactLimit, w.eng.cfg.maxFormDepth)
	}
	refNum := 0
	if ref, ok := opRefForXObject(st.resources, name); ok && ref.Num > 0 {
		refNum = ref.Num
		for _, activeNum := range active {
			if activeNum == refNum {
				return fmt.Errorf("%w: cyclic Form XObject %q", ErrRedactUnsupported, name)
			}
		}
	}
	formMatrix := identityMatrix
	if matrixObj, ok := stream.Dict.Get("Matrix"); ok {
		resolved := w.eng.doc.resolveObject(matrixObj)
		arr, ok := resolved.(pdfcore.Array)
		if !ok || len(arr) != 6 {
			return fmt.Errorf("%w: Form XObject %q has an invalid Matrix", ErrRedactUnsupported, name)
		}
		values := make([]float64, 6)
		for i := range arr {
			value, ok := pdfcore.IsNumber(w.eng.doc.resolveObject(arr[i]))
			if !ok || !finiteFloat(value) {
				return fmt.Errorf("%w: Form XObject %q has an invalid Matrix", ErrRedactUnsupported, name)
			}
			values[i] = value
		}
		formMatrix = matrix{a: values[0], b: values[1], c: values[2], d: values[3], e: values[4], f: values[5]}
	}
	var childRes *resourceState
	if resObj, ok := stream.Dict.Get("Resources"); ok {
		resolvedRes := w.eng.doc.resolveObject(resObj)
		resDict, ok := resolvedRes.(pdfcore.Dict)
		if !ok {
			return fmt.Errorf("%w: Form XObject %q has invalid Resources", ErrRedactUnsupported, name)
		}
		childRes = newResourceState(w.eng.doc, resDict)
	} else {
		childRes = newResourceState(w.eng.doc, st.resources.current())
	}
	childData, err := w.decodeStream(stream, w.pageBudget)
	if err != nil {
		return fmt.Errorf("form %q: %w", name, err)
	}
	childSt := st.cloneForForm(childRes, concatMatrix(formMatrix, st.ctm))
	nextActive := active
	if refNum != 0 {
		nextActive = make([]int, len(active)+1)
		copy(nextActive, active)
		nextActive[len(active)] = refNum
	}
	switch w.mode {
	case rwAnalyze, rwVerify:
		if err := w.walkContent(childData, childSt, nil, depth+1, nextActive); err != nil {
			return err
		}
		if out != nil && w.mode == rwAnalyze {
			out.usedX[name] = true
		}
		return nil
	case rwRewrite:
		childOut := newStreamRewrite(childRes)
		if err := w.walkContent(childData, childSt, childOut, depth+1, nextActive); err != nil {
			return err
		}
		if len(childOut.edits) == 0 {
			out.usedX[name] = true
			return nil
		}
		newData, err := pdfcontent.ApplyEdits(childData, childOut.edits)
		if err != nil {
			return fmt.Errorf("%w: rewrite Form XObject %q: %v", ErrRedactUnsupported, name, err)
		}
		newDict := stream.Dict.Clone()
		delete(newDict, "Filter")
		delete(newDict, "DecodeParms")
		delete(newDict, "DP")
		delete(newDict, "Length")
		delete(newDict, "F")
		delete(newDict, "FFilter")
		delete(newDict, "FDecodeParms")
		if childRes.owns() {
			newDict["Resources"] = childRes.own
		}
		newStream := &pdfcore.Stream{Dict: newDict, Data: deflate(newData)}
		if len(newData) > 0 {
			newStream.Dict["Filter"] = pdfcore.Name("FlateDecode")
		}
		newRef := w.eng.doc.file.AddObject(newStream)
		newName, err := out.res.addXObject(newRef, "RedactFm")
		if err != nil {
			return fmt.Errorf("%w: allocate form resource: %v", ErrRedactUnsupported, err)
		}
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("/" + newName + " Do")})
		out.usedX[newName] = true
		out.pruneX = true
		if w.eng.report != nil {
			w.eng.report.FormsRedacted++
		}
		return nil
	}
	return nil
}

func opRefForXObject(res *resourceState, name string) (pdfcore.Ref, bool) {
	entry, ok := res.lookupEntry("XObject", name)
	if !ok {
		return pdfcore.Ref{}, false
	}
	ref, ok := entry.(pdfcore.Ref)
	return ref, ok
}
