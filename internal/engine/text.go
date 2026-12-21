package engine

import (
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	pdfFont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func fontKey(family, style string) string {
	return strings.ToLower(strings.TrimSpace(family)) + pdfFont.NormalizeStyle(style)
}

func coreDescriptor(face pdfFont.CoreFace) core.FontDescriptor {
	flags := 32
	if face.FixedPitch {
		flags |= 1
	}
	return core.FontDescriptor{
		Ascent: face.Ascent, Descent: face.Descent, CapHeight: face.CapHeight,
		Flags: flags, ItalicAngle: 0, StemV: 80, MissingWidth: 0,
		UnderlinePosition: face.UnderlinePosition, UnderlineThickness: face.UnderlineThickness,
		BBox: [4]int{-200, -250, 1000, 950},
	}
}

func (d *Document) ensureCoreFont(family, style string) (*fontEntry, error) {
	face, ok := pdfFont.CoreFaceFor(family, style)
	if !ok {
		return nil, core.NewError("set font", fmt.Sprintf("undefined font %s %s", family, style), core.ErrFontNotFound)
	}
	key := fontKey(family, style)
	if existing, ok := d.fonts[key]; ok {
		return existing, nil
	}
	entry := &fontEntry{
		key: key, family: strings.TrimSpace(family), style: pdfFont.NormalizeStyle(style),
		resourceName: fmt.Sprintf("F%d", len(d.fontOrder)+1),
		core:         &face, desc: coreDescriptor(face),
	}
	d.fonts[key] = entry
	d.fontOrder = append(d.fontOrder, entry)
	return entry, nil
}

// AddUTF8FontFromBytes parses and registers an embedded TrueType UTF-8 font.
// family is an arbitrary name used by SetFont; style is "", "B", "I" or "BI".
func (d *Document) AddUTF8FontFromBytes(family, style string, data []byte) error {
	if !d.ready("add font") {
		return d.err
	}
	family = strings.TrimSpace(family)
	if family == "" {
		return d.fail("add font", "font family is required", core.ErrInvalidFont)
	}
	if len(data) == 0 {
		return d.fail("add font", "font data is empty", core.ErrInvalidFont)
	}
	key := fontKey(family, style)
	if _, exists := d.fonts[key]; exists {
		return nil
	}
	ttf, err := pdfFont.ParseTrueType(data)
	if err != nil {
		return d.failErr("add font", fmt.Errorf("%w: %v", core.ErrInvalidFont, err))
	}
	desc := ttf.Descriptor()
	entry := &fontEntry{
		key: key, family: family, style: pdfFont.NormalizeStyle(style),
		resourceName: fmt.Sprintf("F%d", len(d.fontOrder)+1),
		ttf:          ttf,
		desc: core.FontDescriptor{
			Ascent: desc.Ascent, Descent: desc.Descent, CapHeight: desc.CapHeight,
			Flags: desc.Flags, ItalicAngle: desc.ItalicAngle, StemV: desc.StemV,
			MissingWidth:      desc.MissingWidth,
			UnderlinePosition: desc.UnderlinePosition, UnderlineThickness: desc.UnderlineThickness,
			BBox: [4]int{desc.XMin, desc.YMin, desc.XMax, desc.YMax},
		},
	}
	d.fonts[key] = entry
	d.fontOrder = append(d.fontOrder, entry)
	return nil
}

// AddUTF8FontFile registers an embedded font from a file path.
func (d *Document) AddUTF8FontFile(family, style, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return d.failErr("add font file", fmt.Errorf("%w: %v", core.ErrInvalidFont, err))
	}
	return d.AddUTF8FontFromBytes(family, style, data)
}

// AddUTF8FontReader registers an embedded font from a reader.
func (d *Document) AddUTF8FontReader(family, style string, r io.Reader) error {
	if r == nil {
		return d.fail("add font", "nil font reader", core.ErrInvalidFont)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return d.failErr("add font", fmt.Errorf("%w: %v", core.ErrInvalidFont, err))
	}
	return d.AddUTF8FontFromBytes(family, style, data)
}

// SetFont selects the current font. size is in points; zero keeps the current
// size. family may be empty to keep the current family.
func (d *Document) SetFont(family, style string, size float64) error {
	if !d.ready("set font") {
		return d.err
	}
	family = strings.TrimSpace(family)
	if family == "" {
		family = d.currentFamily
	}
	if family == "" {
		return d.fail("set font", "font family is required", core.ErrInvalidFont)
	}
	if size == 0 {
		size = d.fontSizePt
	}
	if size <= 0 || math.IsNaN(size) || math.IsInf(size, 0) {
		return d.fail("set font", "font size must be positive and finite", core.ErrInvalidFont)
	}
	key := fontKey(family, style)
	entry, ok := d.fonts[key]
	if !ok {
		var err error
		entry, err = d.ensureCoreFont(family, style)
		if err != nil {
			return d.failErr("set font", err)
		}
	}
	entry.used = true
	d.currentFont = entry
	d.currentFamily = entry.family
	d.currentStyle = entry.style
	d.fontSizePt = size
	return nil
}

func (d *Document) SetFontSize(size float64) {
	if !d.ready("set font size") {
		return
	}
	if size <= 0 || math.IsNaN(size) || math.IsInf(size, 0) {
		d.fail("set font size", "font size must be positive and finite", core.ErrInvalidFont)
		return
	}
	d.fontSizePt = size
}

// GetFontSize returns the current font size in points and in document units.
func (d *Document) GetFontSize() (ptSize, unitSize float64) {
	if d == nil {
		return 0, 0
	}
	return d.fontSizePt, d.fontSizePt / d.k
}

// GetFontDesc returns the descriptor of a registered font, or the current
// font's descriptor when family is empty.
func (d *Document) GetFontDesc(family, style string) core.FontDescriptor {
	if d == nil {
		return core.FontDescriptor{}
	}
	if strings.TrimSpace(family) == "" {
		if d.currentFont != nil {
			return d.currentFont.desc
		}
		return core.FontDescriptor{}
	}
	key := fontKey(family, style)
	if entry, ok := d.fonts[key]; ok {
		return entry.desc
	}
	if face, ok := pdfFont.CoreFaceFor(family, style); ok {
		return coreDescriptor(face)
	}
	return core.FontDescriptor{}
}

// HasGlyph reports whether the registered font family/style maps r to a
// glyph. It is useful for implementing font fallback chains. Core fonts are
// treated as covering their WinAnsi encoding range; TrueType fonts are checked
// against their cmap.
func (d *Document) HasGlyph(family, style string, r rune) bool {
	if d == nil {
		return false
	}
	key := fontKey(family, style)
	if entry, ok := d.fonts[key]; ok && entry != nil {
		if entry.ttf != nil {
			return entry.ttf.GlyphIndex(r) != 0
		}
		if entry.core != nil {
			return r >= 0x20 && r <= 0xFF
		}
		return false
	}
	if _, ok := pdfFont.CoreFaceFor(family, style); ok {
		return r >= 0x20 && r <= 0xFF
	}
	return false
}

// GetStringWidth returns the width of s in document units using the current
// font and size.
func (d *Document) GetStringWidth(s string) float64 {
	if d == nil || d.currentFont == nil {
		return 0
	}
	return d.textWidthUser(s, d.currentFont, d.fontSizePt, true)
}

func (d *Document) textWidthUser(text string, fe *fontEntry, sizePt float64, markUsed bool) float64 {
	if fe == nil || text == "" {
		return 0
	}
	var width1000 int
	if fe.core != nil {
		width1000 = fe.core.Width(text)
	} else if fe.ttf != nil {
		for _, r := range text {
			if markUsed {
				fe.ttf.MarkUsed(r)
			}
			width1000 += fe.ttf.Width1000(r)
		}
	}
	width := float64(width1000) * (sizePt / d.k) / 1000
	if n := len([]rune(text)); n > 1 {
		width += float64(n-1) * d.charSpacing
	}
	if d.wordSpacing != 0 {
		width += float64(strings.Count(text, " ")) * d.wordSpacing
	}
	scale := d.horzScaling
	if scale <= 0 {
		scale = 100
	}
	return width * scale / 100
}

func (d *Document) runeWidthUser(r rune, fe *fontEntry, sizePt float64) float64 {
	return d.runeWidthUserFor(r, fe, sizePt)
}

func (d *Document) runeWidthUserFor(r rune, fe *fontEntry, sizePt float64) float64 {
	if fe == nil {
		return 0
	}
	var width1000 int
	if fe.core != nil {
		width1000 = fe.core.Width(string(r))
	} else if fe.ttf != nil {
		width1000 = fe.ttf.Width1000(r)
	}
	width := float64(width1000)*(sizePt/d.k)/1000 + d.charSpacing
	if r == ' ' {
		width += d.wordSpacing
	}
	scale := d.horzScaling
	if scale <= 0 {
		scale = 100
	}
	return width * scale / 100
}

// wrapCellLines splits text into lines that fit maxWidth using the font fe and
// size sizePt, honoring explicit newlines and word boundaries. It mirrors the
// wrapping behavior of MultiCell and is shared with table rendering.
func (d *Document) wrapCellLines(text string, fe *fontEntry, sizePt float64, maxWidth float64) []string {
	text = strings.ReplaceAll(text, "\r", "")
	text = strings.TrimRight(text, "\n")
	runes := []rune(text)
	lines := make([]string, 0, 1)
	sep := -1
	i, j := 0, 0
	lineWidth := 0.0
	for i < len(runes) {
		r := runes[i]
		if r == '\n' {
			lines = append(lines, string(runes[j:i]))
			i++
			sep = -1
			j = i
			lineWidth = 0
			continue
		}
		if r == ' ' {
			sep = i
		}
		lineWidth += d.runeWidthUserFor(r, fe, sizePt)
		if lineWidth > maxWidth {
			if sep == -1 {
				if i == j {
					i++
				}
				lines = append(lines, string(runes[j:i]))
				sep = -1
				j = i
				lineWidth = 0
				continue
			}
			lines = append(lines, string(runes[j:sep]))
			i = sep + 1
			sep = -1
			j = i
			lineWidth = 0
			continue
		}
		i++
	}
	lines = append(lines, string(runes[j:i]))
	return lines
}

func encodeTTFHex(text string, fe *fontEntry) string {
	units := make([]uint16, 0, len(text))
	for _, r := range text {
		if r < 0 || r > 0xFFFF {
			r = 0xFFFD
		} else {
			fe.ttf.MarkUsed(r)
		}
		units = append(units, uint16(r))
	}
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u>>8), byte(u))
	}
	return pdfobj.HexString(raw)
}

func (d *Document) writeGS(p *page) {
	if p == nil || d.currentGS == nil {
		return
	}
	p.writef("/%s gs", d.currentGS.resourceName)
}

func (d *Document) writeTextState(p *page, fe *fontEntry, sizePt float64, color core.Color) string {
	scale := d.horzScaling
	if scale <= 0 {
		scale = 100
	}
	p.writef("%.3f %.3f %.3f rg", float64(color.R)/255, float64(color.G)/255, float64(color.B)/255)
	if d.textRenderMode == core.TextRenderStroke || d.textRenderMode == core.TextRenderFillStroke ||
		d.textRenderMode == core.TextRenderStrokeClip || d.textRenderMode == core.TextRenderFillStrokeClip {
		p.writef("%.3f %.3f %.3f RG", float64(color.R)/255, float64(color.G)/255, float64(color.B)/255)
	}
	var ops strings.Builder
	fmt.Fprintf(&ops, " /%s %s Tf", fe.resourceName, pdfobj.Num(sizePt))
	if d.charSpacing != 0 {
		fmt.Fprintf(&ops, " %s Tc", pdfobj.Num(d.charSpacing*d.k))
	}
	if d.wordSpacing != 0 {
		fmt.Fprintf(&ops, " %s Tw", pdfobj.Num(d.wordSpacing*d.k))
	}
	if scale != 100 {
		fmt.Fprintf(&ops, " %s Tz", pdfobj.Num(scale))
	}
	if d.textRise != 0 {
		fmt.Fprintf(&ops, " %s Ts", pdfobj.Num(d.textRise*d.k))
	}
	if d.textRenderMode != core.TextRenderFill {
		fmt.Fprintf(&ops, " %d Tr", int(d.textRenderMode))
	}
	return ops.String()
}

func (d *Document) drawTextAt(p *page, x, baseline float64, text string, fe *fontEntry, sizePt float64, color core.Color) {
	if p == nil || fe == nil || text == "" {
		return
	}
	d.writeGS(p)
	xPt := x * d.k
	yPt := p.heightPt - baseline*d.k
	state := d.writeTextState(p, fe, sizePt, color)
	if fe.core != nil {
		encoded := fe.core.Encode(text)
		p.writef("BT%s %s %s Td %s Tj ET", state, pdfobj.Num(xPt), pdfobj.Num(yPt), pdfobj.LiteralBytes(encoded))
		return
	}
	hex := encodeTTFHex(text, fe)
	p.writef("BT%s %s %s Td %s Tj ET", state, pdfobj.Num(xPt), pdfobj.Num(yPt), hex)
}

// TextRotated draws text rotated counter-clockwise by angle degrees around its
// baseline anchor (x, y) in document units from the top-left corner.
func (d *Document) TextRotated(x, y, angle float64, text string) {
	if !d.ensurePage("text rotated") {
		return
	}
	if d.currentFont == nil {
		d.fail("text rotated", "font has not been set; call SetFont first", core.ErrInvalidFont)
		return
	}
	if math.IsNaN(angle) || math.IsInf(angle, 0) {
		d.fail("text rotated", "angle must be finite", core.ErrInvalidOption)
		return
	}
	if text == "" {
		return
	}
	p := d.current
	d.writeGS(p)
	xPt := x * d.k
	yPt := p.heightPt - y*d.k
	rad := angle * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	state := d.writeTextState(p, d.currentFont, d.fontSizePt, d.textColor)
	if d.currentFont.core != nil {
		encoded := d.currentFont.core.Encode(text)
		p.writef("BT%s %s %s %s %s %s %s Tm %s Tj ET", state,
			pdfobj.Num(cos), pdfobj.Num(sin), pdfobj.Num(-sin), pdfobj.Num(cos),
			pdfobj.Num(xPt), pdfobj.Num(yPt), pdfobj.LiteralBytes(encoded))
		return
	}
	hex := encodeTTFHex(text, d.currentFont)
	p.writef("BT%s %s %s %s %s %s %s Tm %s Tj ET", state,
		pdfobj.Num(cos), pdfobj.Num(sin), pdfobj.Num(-sin), pdfobj.Num(cos),
		pdfobj.Num(xPt), pdfobj.Num(yPt), hex)
}

// Text draws a string at baseline position (x, y) in document units from the
// top-left corner. It does not move the cursor.
func (d *Document) Text(x, y float64, text string) {
	if !d.ensurePage("text") {
		return
	}
	if d.currentFont == nil {
		d.fail("text", "font has not been set; call SetFont first", core.ErrInvalidFont)
		return
	}
	d.drawTextAt(d.current, x, y, text, d.currentFont, d.fontSizePt, d.textColor)
}

// SetFontStyle changes only the style of the current family/size.
func (d *Document) SetFontStyle(style string) {
	if d != nil && d.currentFamily != "" {
		_ = d.SetFont(d.currentFamily, style, d.fontSizePt)
	}
}

func (d *Document) autoBreakIfNeeded(h float64) {
	if d.current == nil || h <= 0 || !d.autoPageBreak || d.inHeader || d.inFooter || d.err != nil {
		return
	}
	if d.y+h <= d.pageBreakTrigger {
		return
	}
	x := d.x
	if err := d.addPageSameSize(); err != nil {
		return
	}
	d.x = x
}

func alignContains(align string, char byte) bool {
	return strings.ContainsRune(strings.ToUpper(align), rune(char))
}

func (d *Document) cellVerticalOffset(align string, h float64) float64 {
	sizeUser := d.fontSizePt / d.k
	switch {
	case alignContains(align, 'T'):
		return (sizeUser - h) / 2
	case alignContains(align, 'B'):
		return (h - sizeUser) / 2
	case alignContains(align, 'A'):
		descent := -0.19 * sizeUser
		if d.currentFont != nil && d.currentFont.desc.Ascent != d.currentFont.desc.Descent {
			descent = float64(d.currentFont.desc.Descent) * sizeUser / float64(d.currentFont.desc.Ascent-d.currentFont.desc.Descent)
		}
		return (h-sizeUser)/2 - descent
	default:
		return 0
	}
}

// drawCellAt paints a cell at an explicit top-left position without changing
// the cursor. justify distributes spaces across the cell text width.
func (d *Document) drawCellAt(x, y, w, h float64, text, border string, align string, fill bool) {
	p := d.current
	if p == nil || h <= 0 {
		return
	}
	border = strings.ToUpper(border)
	if fill {
		d.writeGS(p)
		p.writef("%.3f %.3f %.3f rg", float64(d.fillColor.R)/255, float64(d.fillColor.G)/255, float64(d.fillColor.B)/255)
		yPDF := p.heightPt - (y+h)*d.k
		p.writef("%s %s %s %s re f", pdfobj.Num(x*d.k), pdfobj.Num(yPDF), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
	}
	if border != "" {
		full := border == "1"
		if full {
			border = "LTRB"
		}
		d.emitStrokeState(p)
		yPDF := p.heightPt - (y+h)*d.k
		left, top := x*d.k, p.heightPt-y*d.k
		right, bottom := (x+w)*d.k, yPDF
		if full {
			p.writef("%s %s %s %s re S", pdfobj.Num(left), pdfobj.Num(yPDF), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
		} else {
			if strings.ContainsRune(border, 'L') {
				p.writef("%s %s m %s %s l S", pdfobj.Num(left), pdfobj.Num(top), pdfobj.Num(left), pdfobj.Num(bottom))
			}
			if strings.ContainsRune(border, 'T') {
				p.writef("%s %s m %s %s l S", pdfobj.Num(left), pdfobj.Num(top), pdfobj.Num(right), pdfobj.Num(top))
			}
			if strings.ContainsRune(border, 'R') {
				p.writef("%s %s m %s %s l S", pdfobj.Num(right), pdfobj.Num(top), pdfobj.Num(right), pdfobj.Num(bottom))
			}
			if strings.ContainsRune(border, 'B') {
				p.writef("%s %s m %s %s l S", pdfobj.Num(left), pdfobj.Num(bottom), pdfobj.Num(right), pdfobj.Num(bottom))
			}
		}
	}
	if text == "" {
		return
	}
	if d.currentFont == nil {
		d.fail("cell", "font has not been set; call SetFont first", core.ErrInvalidFont)
		return
	}
	sizeUser := d.fontSizePt / d.k
	textWidth := d.textWidthUser(text, d.currentFont, d.fontSizePt, true)
	dx := d.cMargin
	if alignContains(align, 'R') {
		dx = w - d.cMargin - textWidth
	} else if alignContains(align, 'C') {
		dx = (w - textWidth) / 2
	}
	dy := d.cellVerticalOffset(align, h)
	baseline := y + dy + 0.5*h + 0.3*sizeUser
	if alignContains(align, 'J') && strings.Contains(text, " ") && textWidth < w-2*d.cMargin {
		available := w - 2*d.cMargin
		extra := available - textWidth
		if extra > 0 {
			d.drawJustifiedLine(x+d.cMargin, baseline, text, extra)
			return
		}
	}
	d.drawTextAt(p, x+dx, baseline, text, d.currentFont, d.fontSizePt, d.textColor)
}

func (d *Document) drawJustifiedLine(startX, baseline float64, text string, extraTotal float64) {
	d.drawJustifiedLineStyled(d.current, startX, baseline, text, d.currentFont, d.fontSizePt, d.textColor, extraTotal)
}

func (d *Document) drawJustifiedLineStyled(p *page, startX, baseline float64, text string, fe *fontEntry, sizePt float64, color core.Color, extraTotal float64) {
	words := strings.Split(text, " ")
	if len(words) <= 1 {
		d.drawTextAt(p, startX, baseline, text, fe, sizePt, color)
		return
	}
	gaps := len(words) - 1
	extra := extraTotal / float64(gaps)
	cursor := startX
	spaceWidth := d.textWidthUser(" ", fe, sizePt, true)
	for i, word := range words {
		if word != "" {
			d.drawTextAt(p, cursor, baseline, word, fe, sizePt, color)
			cursor += d.textWidthUser(word, fe, sizePt, true)
		}
		if i < len(words)-1 {
			d.drawTextAt(p, cursor, baseline, " ", fe, sizePt, color)
			cursor += spaceWidth + extra
		}
	}
}

// Cell draws a simple left-middle cell without borders, fill or line break.
func (d *Document) Cell(w, h float64, text string) {
	d.CellFormat(w, h, text, core.CellOptions{})
}

// CellFormat draws a rectangular cell with optional borders, background and
// text alignment, then advances the cursor according to LineBreak.
func (d *Document) CellFormat(w, h float64, text string, opts core.CellOptions) {
	if !d.ensurePage("cell") {
		return
	}
	if d.currentFont == nil {
		d.fail("cell", "font has not been set; call SetFont first", core.ErrInvalidFont)
		return
	}
	d.autoBreakIfNeeded(h)
	if d.err != nil || d.current == nil {
		return
	}
	if w == 0 {
		w = d.current.widthUser - d.rMargin - d.x
	}
	x, y := d.x, d.y
	if h > 0 {
		d.drawCellAt(x, y, w, h, text, string(opts.Border), normalizeAlign(opts.Align), opts.Fill)
		if text != "" && (opts.LinkURL != "" || opts.LinkPage > 0) {
			sizeUser := d.fontSizePt / d.k
			textWidth := d.textWidthUser(text, d.currentFont, d.fontSizePt, true)
			align := normalizeAlign(opts.Align)
			dx := d.cMargin
			if alignContains(align, 'R') {
				dx = w - d.cMargin - textWidth
			} else if alignContains(align, 'C') {
				dx = (w - textWidth) / 2
			}
			d.addLink(x+dx, y+0.5*h-0.5*sizeUser, textWidth, sizeUser, opts.LinkURL, opts.LinkPage, opts.LinkTop)
		}
	}
	switch opts.LineBreak {
	case core.LineBreakNext:
		d.y += h
		d.x = d.lMargin
	case core.LineBreakBelow:
		d.y += h
	default:
		d.x += w
	}
}

// MultiCell wraps text to the cell width and paints one cell per line. The
// cursor ends at the left margin below the last line.
func (d *Document) MultiCell(w, h float64, text string, opts core.MultiCellOptions) {
	if !d.ensurePage("multicell") {
		return
	}
	if d.currentFont == nil {
		d.fail("multicell", "font has not been set; call SetFont first", core.ErrInvalidFont)
		return
	}
	if w == 0 {
		w = d.current.widthUser - d.rMargin - d.x
	}
	maxWidth := w - 2*d.cMargin
	if maxWidth <= 0 {
		d.fail("multicell", "cell width leaves no room for text", core.ErrInvalidOption)
		return
	}
	align := normalizeAlign(opts.Align)
	if strings.TrimSpace(string(opts.Align)) == "" {
		align = string(core.AlignJustify)
	}
	border := string(opts.Border)
	lines := d.wrapCellLines(text, d.currentFont, d.fontSizePt, maxWidth)

	startX := d.x
	for index, line := range lines {
		d.autoBreakIfNeeded(h)
		if d.err != nil || d.current == nil {
			return
		}
		lineBorder := border
		if border == "1" {
			switch {
			case len(lines) == 1:
				lineBorder = "LTRB"
			case index == 0:
				lineBorder = "LTR"
			case index == len(lines)-1:
				lineBorder = "LRB"
			default:
				lineBorder = "LR"
			}
		} else if border != "" {
			hasLR := strings.ContainsAny(border, "LR")
			part := ""
			if hasLR {
				if strings.ContainsRune(border, 'L') {
					part += "L"
				}
				if strings.ContainsRune(border, 'R') {
					part += "R"
				}
			}
			if index == 0 && strings.ContainsRune(border, 'T') {
				part += "T"
			}
			if index == len(lines)-1 && strings.ContainsRune(border, 'B') {
				part += "B"
			}
			lineBorder = part
		}
		lineAlign := align
		if alignContains(align, 'J') && index == len(lines)-1 {
			lineAlign = string(core.AlignLeft)
		}
		y := d.y
		d.drawCellAt(startX, y, w, h, line, lineBorder, lineAlign, opts.Fill)
		d.y += h
	}
	d.x = d.lMargin
}

// Ln advances the cursor to the next line at the left margin.
func (d *Document) Ln(h float64) {
	if !d.ensurePage("ln") {
		return
	}
	d.y += h
	d.x = d.lMargin
}

func (d *Document) GetX() float64 {
	if d == nil {
		return 0
	}
	return d.x
}

func (d *Document) GetY() float64 {
	if d == nil {
		return 0
	}
	return d.y
}

func (d *Document) GetXY() (float64, float64) {
	if d == nil {
		return 0, 0
	}
	return d.x, d.y
}

func (d *Document) SetX(x float64) {
	if d == nil {
		return
	}
	if x < 0 && d.current != nil {
		d.x = d.current.widthUser + x
	} else {
		d.x = x
	}
}

func (d *Document) SetY(y float64) {
	if d == nil {
		return
	}
	d.x = d.lMargin
	if y < 0 && d.current != nil {
		d.y = d.current.heightUser + y
	} else {
		d.y = y
	}
}

func (d *Document) SetXY(x, y float64) {
	d.SetY(y)
	d.SetX(x)
}

func (d *Document) SetHomeXY() {
	if d == nil {
		return
	}
	d.x = d.lMargin
	d.y = d.tMargin
}

// utf16Units is used by finalization for TTF alias replacement.
func utf16Units(s string) []byte {
	units := utf16.Encode([]rune(s))
	raw := make([]byte, len(units)*2)
	for i, u := range units {
		raw[i*2] = byte(u >> 8)
		raw[i*2+1] = byte(u)
	}
	return raw
}
