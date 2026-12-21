package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

const tableEpsilon = 1e-6

var (
	defaultTableHeaderFill  = core.RGB(228, 236, 247)
	defaultTableZebraFill   = core.RGB(246, 248, 251)
	defaultTableBorderColor = core.RGB(180, 190, 200)
)

type resolvedTableStyle struct {
	bodyFont, headerFont       *fontEntry
	bodySize, headerSize       float64
	textColor, headerTextColor core.Color
	headerFill                 core.Color
	headerFillSet              bool
	rowFill                    core.Color
	rowFillSet                 bool
	zebra                      bool
	zebraFill                  core.Color
	borderColor                core.Color
	borderWidth                float64
	border                     string
	padding                    float64
	lineHeight                 float64
	minRowHeight               float64
}

func isZeroColor(c core.Color) bool { return c == (core.Color{}) }

func (d *Document) lookupFontEntry(family, style string) (*fontEntry, error) {
	family = strings.TrimSpace(family)
	if family == "" {
		family = d.currentFamily
	}
	if family == "" {
		return nil, core.NewError("table", "font family is required", core.ErrInvalidFont)
	}
	key := fontKey(family, style)
	if entry, ok := d.fonts[key]; ok {
		entry.used = true
		return entry, nil
	}
	entry, err := d.ensureCoreFont(family, style)
	if err != nil {
		return nil, err
	}
	entry.used = true
	return entry, nil
}

func validFiniteNonNegative(v float64) bool {
	return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (d *Document) resolveTableStyle(opt *core.TableStyle) (*resolvedTableStyle, error) {
	style := core.DefaultTableStyle()
	if opt != nil {
		style = *opt
	}
	bodyFamily := strings.TrimSpace(style.FontFamily)
	if bodyFamily == "" {
		bodyFamily = d.currentFamily
	}
	bodyStyle := style.FontStyle
	bodySize := style.FontSize
	if bodySize == 0 {
		bodySize = d.fontSizePt
	}
	if bodySize <= 0 || math.IsNaN(bodySize) || math.IsInf(bodySize, 0) {
		return nil, core.NewError("table", "font size must be positive and finite", core.ErrInvalidFont)
	}
	headerFamily := strings.TrimSpace(style.HeaderFontFamily)
	if headerFamily == "" {
		headerFamily = bodyFamily
	}
	headerStyle := style.HeaderFontStyle
	if headerStyle == "" {
		headerStyle = bodyStyle
	}
	headerSize := style.HeaderFontSize
	if headerSize == 0 {
		headerSize = bodySize
	}
	if headerSize <= 0 || math.IsNaN(headerSize) || math.IsInf(headerSize, 0) {
		return nil, core.NewError("table", "header font size must be positive and finite", core.ErrInvalidFont)
	}
	bodyFont, err := d.lookupFontEntry(bodyFamily, bodyStyle)
	if err != nil {
		return nil, err
	}
	headerFont, err := d.lookupFontEntry(headerFamily, headerStyle)
	if err != nil {
		return nil, err
	}

	textColor := style.TextColor
	if isZeroColor(textColor) {
		textColor = core.Black
	}
	headerTextColor := style.HeaderTextColor
	if isZeroColor(headerTextColor) {
		headerTextColor = textColor
	}
	headerFill := style.HeaderFill
	if isZeroColor(headerFill) {
		headerFill = defaultTableHeaderFill
	}
	rowFill := style.RowFill
	rowFillSet := !isZeroColor(rowFill)
	zebraFill := style.ZebraFill
	if isZeroColor(zebraFill) {
		zebraFill = defaultTableZebraFill
	}
	borderColor := style.BorderColor
	if isZeroColor(borderColor) {
		borderColor = defaultTableBorderColor
	}
	border := strings.ToUpper(strings.TrimSpace(string(style.Border)))
	if style.HideBorders {
		border = ""
	} else if border == "" {
		border = "1"
	}
	padding := style.Padding
	if padding == 0 {
		padding = millimetersToUser(1.5, d.k)
	}
	if !validFiniteNonNegative(padding) {
		return nil, core.NewError("table", "padding must be finite and non-negative", core.ErrInvalidOption)
	}
	borderWidth := style.BorderWidth
	if borderWidth == 0 {
		borderWidth = millimetersToUser(0.2, d.k)
	}
	if !validFiniteNonNegative(borderWidth) {
		return nil, core.NewError("table", "border width must be finite and non-negative", core.ErrInvalidOption)
	}
	lineHeight := style.LineHeight
	if lineHeight == 0 {
		lineHeight = 1.25
	}
	if lineHeight <= 0 || math.IsNaN(lineHeight) || math.IsInf(lineHeight, 0) {
		return nil, core.NewError("table", "line height must be positive and finite", core.ErrInvalidOption)
	}
	if !validFiniteNonNegative(style.MinRowHeight) {
		return nil, core.NewError("table", "minimum row height must be finite and non-negative", core.ErrInvalidOption)
	}
	return &resolvedTableStyle{
		bodyFont:        bodyFont,
		headerFont:      headerFont,
		bodySize:        bodySize,
		headerSize:      headerSize,
		textColor:       textColor,
		headerTextColor: headerTextColor,
		headerFill:      headerFill,
		headerFillSet:   !style.NoHeaderFill,
		rowFill:         rowFill,
		rowFillSet:      rowFillSet,
		zebra:           style.Zebra,
		zebraFill:       zebraFill,
		borderColor:     borderColor,
		borderWidth:     borderWidth,
		border:          border,
		padding:         padding,
		lineHeight:      lineHeight,
		minRowHeight:    style.MinRowHeight,
	}, nil
}

type preparedTableRow struct {
	lines     [][]string
	maxLines  int
	height    float64
	font      *fontEntry
	sizePt    float64
	sizeUser  float64
	lineH     float64
	textColor core.Color
}

func (d *Document) prepareTableRow(cells []string, cols int, widths []float64, st *resolvedTableStyle, font *fontEntry, sizePt float64, color core.Color) (*preparedTableRow, error) {
	row := &preparedTableRow{
		lines:     make([][]string, cols),
		font:      font,
		sizePt:    sizePt,
		sizeUser:  sizePt / d.k,
		textColor: color,
	}
	row.lineH = row.sizeUser * st.lineHeight
	for i := 0; i < cols; i++ {
		text := ""
		if i < len(cells) {
			text = cells[i]
		}
		maxWidth := widths[i] - 2*st.padding
		if maxWidth <= 0 {
			return nil, core.NewError("table", fmt.Sprintf("column %d is too narrow for cell padding", i+1), core.ErrInvalidOption)
		}
		lines := d.wrapCellLines(text, font, sizePt, maxWidth)
		row.lines[i] = lines
		if len(lines) > row.maxLines {
			row.maxLines = len(lines)
		}
	}
	if row.maxLines < 1 {
		row.maxLines = 1
	}
	row.height = float64(row.maxLines)*row.lineH + 2*st.padding
	if row.height < st.minRowHeight {
		row.height = st.minRowHeight
	}
	return row, nil
}

func (d *Document) tableFillRect(p *page, x, y, w, h float64, fill core.Color) {
	d.writeGS(p)
	p.writef("%.3f %.3f %.3f rg %s %s %s %s re f",
		float64(fill.R)/255, float64(fill.G)/255, float64(fill.B)/255,
		pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-(y+h)*d.k), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
}

func (d *Document) tableCellBorders(p *page, x, y, w, h float64, border string, color core.Color, width float64) {
	border = strings.ToUpper(strings.TrimSpace(border))
	if border == "" || width <= 0 {
		return
	}
	full := border == "1"
	if full {
		border = "LTRB"
	}
	p.writef("%.3f %.3f %.3f RG %s w 0 J 0 j [] 0 d",
		float64(color.R)/255, float64(color.G)/255, float64(color.B)/255, pdfobj.Num(width*d.k))
	if border == "LTRB" {
		p.writef("%s %s %s %s re S",
			pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-(y+h)*d.k), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
		return
	}
	left, top := x*d.k, p.heightPt-y*d.k
	right, bottom := (x+w)*d.k, p.heightPt-(y+h)*d.k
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

func (d *Document) drawTableRowChunk(startX, y float64, widths []float64, aligns []string, row *preparedTableRow, startLine, endLine int, height float64, st *resolvedTableStyle, fill *core.Color, border string) {
	p := d.current
	if p == nil {
		return
	}
	totalWidth := 0.0
	for _, w := range widths {
		totalWidth += w
	}
	if fill != nil {
		d.tableFillRect(p, startX, y, totalWidth, height, *fill)
	}
	x := startX
	for i, w := range widths {
		align := "L"
		if i < len(aligns) {
			align = aligns[i]
		}
		lines := row.lines[i]
		for lineIdx := startLine; lineIdx < endLine && lineIdx < len(lines); lineIdx++ {
			text := lines[lineIdx]
			if text == "" {
				continue
			}
			lineTop := y + st.padding + float64(lineIdx-startLine)*row.lineH
			baseline := lineTop + 0.5*row.lineH + 0.3*row.sizeUser
			maxWidth := w - 2*st.padding
			textWidth := d.textWidthUser(text, row.font, row.sizePt, true)
			if alignContains(align, 'J') && lineIdx < len(lines)-1 && strings.Contains(text, " ") && textWidth < maxWidth {
				extra := maxWidth - textWidth
				if extra > 0 {
					d.drawJustifiedLineStyled(p, x+st.padding, baseline, text, row.font, row.sizePt, row.textColor, extra)
					continue
				}
			}
			dx := st.padding
			if alignContains(align, 'C') {
				dx = (w - textWidth) / 2
			} else if alignContains(align, 'R') {
				dx = w - st.padding - textWidth
			}
			if dx < 0 {
				dx = 0
			}
			d.drawTextAt(p, x+dx, baseline, text, row.font, row.sizePt, row.textColor)
		}
		if border != "" {
			d.tableCellBorders(p, x, y, w, height, border, st.borderColor, st.borderWidth)
		}
		x += w
	}
}

// Table renders a paginated table starting at the current cursor position. An
// optional header row is drawn first and can be repeated on every new page.
// Rows that do not fit move to the next page when possible and otherwise split
// across pages line by line. Cells wrap text to their column width and honor
// per-column horizontal alignment. The cursor ends at the left margin below
// the table. It returns the document's sticky error, if any.
func (d *Document) Table(headers []string, rows [][]string, opts core.TableOptions) error {
	if !d.ensurePage("table") {
		return d.err
	}
	if d.currentFont == nil {
		return d.fail("table", "font has not been set; call SetFont first", core.ErrInvalidFont)
	}
	st, err := d.resolveTableStyle(opts.Style)
	if err != nil {
		return d.failErr("table", err)
	}
	cols := len(headers)
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	if len(opts.Columns) > cols {
		cols = len(opts.Columns)
	}
	if cols == 0 {
		return d.fail("table", "table requires at least one column", core.ErrInvalidOption)
	}
	startX := d.x
	available := d.current.widthUser - startX - d.rMargin
	if available <= 0 || math.IsNaN(available) || math.IsInf(available, 0) {
		return d.fail("table", "no horizontal space available for table", core.ErrInvalidOption)
	}
	widths := make([]float64, cols)
	fixedSum := 0.0
	autoCount := 0
	for i := 0; i < cols; i++ {
		w := 0.0
		if i < len(opts.Columns) {
			w = opts.Columns[i].Width
		}
		if !validFiniteNonNegative(w) {
			return d.fail("table", "column widths must be finite and non-negative", core.ErrInvalidOption)
		}
		if w > 0 {
			widths[i] = w
			fixedSum += w
		} else {
			autoCount++
		}
	}
	if !validFiniteNonNegative(opts.Width) {
		return d.fail("table", "table width must be finite and non-negative", core.ErrInvalidOption)
	}
	totalWidth := opts.Width
	if totalWidth == 0 {
		totalWidth = available
	}
	if autoCount > 0 {
		remainingWidth := totalWidth - fixedSum
		if remainingWidth <= 0 {
			return d.fail("table", "fixed column widths leave no room for auto columns", core.ErrInvalidOption)
		}
		each := remainingWidth / float64(autoCount)
		for i := range widths {
			if widths[i] == 0 {
				widths[i] = each
			}
		}
	} else {
		if opts.Width > 0 && fixedSum > opts.Width+tableEpsilon {
			return d.fail("table", "fixed column widths exceed table width", core.ErrInvalidOption)
		}
		totalWidth = fixedSum
	}
	aligns := make([]string, cols)
	for i := 0; i < cols; i++ {
		a := "L"
		if i < len(opts.Columns) {
			if s := strings.ToUpper(strings.TrimSpace(string(opts.Columns[i].Align))); s != "" {
				a = s
			}
		}
		aligns[i] = a
	}

	var headerRow *preparedTableRow
	if len(headers) > 0 {
		headerRow, err = d.prepareTableRow(headers, cols, widths, st, st.headerFont, st.headerSize, st.headerTextColor)
		if err != nil {
			return d.failErr("table", err)
		}
	}
	dataRows := make([]*preparedTableRow, len(rows))
	for i, row := range rows {
		prepared, prepErr := d.prepareTableRow(row, cols, widths, st, st.bodyFont, st.bodySize, st.textColor)
		if prepErr != nil {
			return d.failErr("table", prepErr)
		}
		dataRows[i] = prepared
	}

	y := d.y
	d.x = startX
	repeatHeader := headerRow != nil && opts.RepeatHeader
	breakPage := func(withHeader bool) error {
		if err := d.addPageSameSize(); err != nil {
			return err
		}
		d.x = startX
		y = d.y
		if withHeader && repeatHeader {
			fill := st.headerFill
			d.drawTableRowChunk(startX, y, widths, aligns, headerRow, 0, headerRow.maxLines, headerRow.height, st, &fill, st.border)
			y += headerRow.height
		}
		return nil
	}

	if headerRow != nil {
		if d.autoPageBreak && y > d.tMargin+tableEpsilon {
			need := headerRow.height
			if len(dataRows) > 0 {
				need += dataRows[0].height
			}
			if y+need > d.pageBreakTrigger+tableEpsilon {
				if err := breakPage(false); err != nil {
					return err
				}
			}
		}
		var fill *core.Color
		if st.headerFillSet {
			fill = &st.headerFill
		}
		d.drawTableRowChunk(startX, y, widths, aligns, headerRow, 0, headerRow.maxLines, headerRow.height, st, fill, st.border)
		y += headerRow.height
	}

	for index, row := range dataRows {
		var fill *core.Color
		if st.zebra && index%2 == 1 {
			zebra := st.zebraFill
			fill = &zebra
		} else if st.rowFillSet {
			base := st.rowFill
			fill = &base
		}
		remaining := row.maxLines
		lineStart := 0
		freshForRow := false
		for remaining > 0 {
			whole := lineStart == 0
			chunkHeight := float64(remaining)*row.lineH + 2*st.padding
			if whole && chunkHeight < st.minRowHeight {
				chunkHeight = st.minRowHeight
			}
			fits := !d.autoPageBreak || y+chunkHeight <= d.pageBreakTrigger+tableEpsilon
			if fits {
				d.drawTableRowChunk(startX, y, widths, aligns, row, lineStart, lineStart+remaining, chunkHeight, st, fill, st.border)
				y += chunkHeight
				break
			}
			if whole && !freshForRow {
				freshTop := d.tMargin
				if repeatHeader {
					freshTop += headerRow.height
				}
				if y > d.tMargin+tableEpsilon && freshTop+row.height <= d.pageBreakTrigger+tableEpsilon {
					if err := breakPage(true); err != nil {
						return err
					}
					freshForRow = true
					continue
				}
			}
			fitLines := 0
			availableHeight := d.pageBreakTrigger - y - 2*st.padding
			if row.lineH > 0 {
				fitLines = int(math.Floor(availableHeight/row.lineH + 1e-9))
			}
			if fitLines > remaining {
				fitLines = remaining
			}
			if fitLines < 1 {
				if !freshForRow && y > d.tMargin+tableEpsilon {
					if err := breakPage(true); err != nil {
						return err
					}
					freshForRow = true
					continue
				}
				fitLines = remaining
			}
			chunkHeight = float64(fitLines)*row.lineH + 2*st.padding
			d.drawTableRowChunk(startX, y, widths, aligns, row, lineStart, lineStart+fitLines, chunkHeight, st, fill, st.border)
			y += chunkHeight
			lineStart += fitLines
			remaining -= fitLines
			if remaining > 0 {
				if err := breakPage(true); err != nil {
					return err
				}
				freshForRow = true
			}
		}
	}
	d.x = d.lMargin
	d.y = y
	return d.err
}
