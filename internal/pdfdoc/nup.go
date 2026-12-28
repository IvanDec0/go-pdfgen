package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// NUpOptions configures n-up imposition and booklet creation.
type NUpOptions struct {
	PerSheet    int
	Paper       string
	Orientation string
	Border      bool
	Booklet     bool
	Binding     string
	Margin      float64
	Gutter      float64
}

var paperSizes = map[string][2]float64{
	"A3":     {842, 1191},
	"A4":     {595, 842},
	"A5":     {420, 595},
	"LETTER": {612, 792},
	"LEGAL":  {612, 1008},
}

// NUpExpectedPageCount reports the output page count for a source page count.
func NUpExpectedPageCount(pageCount, perSheet int, booklet bool) int {
	if pageCount < 1 || perSheet < 1 {
		return 0
	}
	if booklet {
		return 2 * int(math.Ceil(float64(pageCount)/float64(2*perSheet)))
	}
	return int(math.Ceil(float64(pageCount) / float64(perSheet)))
}

// NUpPaperDimensions returns the point dimensions of a standard paper size.
func NUpPaperDimensions(paper, orientation string) (float64, float64, bool) {
	size, ok := paperSizes[strings.ToUpper(strings.TrimSpace(paper))]
	if !ok {
		return 0, 0, false
	}
	width, height := size[0], size[1]
	if strings.ToLower(strings.TrimSpace(orientation)) == "landscape" {
		width, height = height, width
	}
	return width, height, true
}

// NUp imposes the document pages onto larger sheets and returns a new
// document.
func (d *Document) NUp(opts NUpOptions) (*Document, error) {
	doc, _, err := d.NUpWithReport(opts)
	return doc, err
}

// NUpWithReport behaves like NUp and also returns the structured operation
// report. Interactive form fields are dropped with a warning because widget
// geometry cannot be safely remapped onto imposed sheets.
func (d *Document) NUpWithReport(opts NUpOptions) (*Document, OperationReport, error) {
	if opts.PerSheet == 0 {
		opts.PerSheet = 2
	}
	switch opts.PerSheet {
	case 2, 4, 6, 8, 9, 16:
	default:
		return nil, OperationReport{}, fmt.Errorf("pdfdoc: unsupported per-sheet value %d", opts.PerSheet)
	}
	if opts.Booklet {
		switch opts.PerSheet {
		case 2, 4, 6, 8:
		default:
			return nil, OperationReport{}, fmt.Errorf("pdfdoc: unsupported booklet per-sheet value %d", opts.PerSheet)
		}
	}
	paper := strings.ToUpper(strings.TrimSpace(opts.Paper))
	if paper == "" {
		paper = "A4"
	}
	width, height, ok := NUpPaperDimensions(paper, opts.Orientation)
	if !ok {
		return nil, OperationReport{}, fmt.Errorf("pdfdoc: unsupported paper %q", opts.Paper)
	}
	if opts.Margin < 0 {
		opts.Margin = 0
	}
	if opts.Gutter < 0 {
		opts.Gutter = 0
	}
	if opts.Binding == "" {
		opts.Binding = "long"
	}
	cols, rows := chooseGrid(opts.PerSheet, width, height)
	out := New()
	op := newOperationCarry(out, "nup")
	op.setDocsCount(1)
	im := newImporter(out.file, d.file)
	formCache := make(map[int]pdfcore.Ref)
	formSize := make(map[int][2]float64)

	var order []int // one-based source page numbers, 0 means blank
	if opts.Booklet {
		order = bookletOrder(d.PageCount(), opts.PerSheet, cols, rows, strings.ToLower(opts.Binding))
	} else {
		order = make([]int, d.PageCount())
		for i := range order {
			order[i] = i + 1
		}
	}

	sourceToOutputNum := make(map[int]int)
	sourceToOutputRef := make(map[int]pdfcore.Ref)
	sheetSource := make([]int, 0)
	for start := 0; start < len(order); start += opts.PerSheet {
		page, err := out.newBlankPage(width, height)
		if err != nil {
			return nil, OperationReport{}, err
		}
		sheetNum := len(out.pages)
		chosenSource := 0
		var content strings.Builder
		content.WriteString("q\n")
		cellW := (width - 2*opts.Margin - float64(cols-1)*opts.Gutter) / float64(cols)
		cellH := (height - 2*opts.Margin - float64(rows-1)*opts.Gutter) / float64(rows)
		if cellW <= 0 || cellH <= 0 {
			return nil, OperationReport{}, errors.New("pdfdoc: margins and gutter leave no cell area")
		}
		for slot := 0; slot < opts.PerSheet; slot++ {
			index := start + slot
			if index >= len(order) {
				break
			}
			row := slot / cols
			col := slot % cols
			cellX := opts.Margin + float64(col)*(cellW+opts.Gutter)
			cellY := height - opts.Margin - float64(row+1)*cellH - float64(row)*opts.Gutter
			if opts.Border {
				content.WriteString(fmt.Sprintf("q 0 0 0 RG 2 w %s %s %s %s re S Q\n",
					pdfcore.FormatReal(cellX), pdfcore.FormatReal(cellY),
					pdfcore.FormatReal(cellW), pdfcore.FormatReal(cellH)))
			}
			sourcePage := order[index]
			if sourcePage == 0 {
				continue
			}
			if chosenSource == 0 {
				chosenSource = sourcePage
			}
			if _, exists := sourceToOutputNum[sourcePage]; !exists {
				sourceToOutputNum[sourcePage] = sheetNum
				sourceToOutputRef[sourcePage] = page.Ref
			}
			srcPage := d.pages[sourcePage-1]
			pageKey := refKey{num: srcPage.Ref.Num, gen: srcPage.Ref.Gen}
			if _, exists := im.remap[pageKey]; !exists {
				im.remap[pageKey] = page.Ref
			}
			formRef, cached := formCache[sourcePage]
			var dispW, dispH float64
			if cached {
				size := formSize[sourcePage]
				dispW, dispH = size[0], size[1]
			} else {
				ref, w, h, err := buildPageForm(im, srcPage)
				if err != nil {
					return nil, OperationReport{}, err
				}
				formRef, dispW, dispH = ref, w, h
				formCache[sourcePage] = ref
				formSize[sourcePage] = [2]float64{w, h}
			}
			name, err := out.addXObject(page, formRef, "Fm")
			if err != nil {
				return nil, OperationReport{}, err
			}
			scale := math.Min(cellW/dispW, cellH/dispH)
			drawW, drawH := dispW*scale, dispH*scale
			tx := cellX + (cellW-drawW)/2
			ty := cellY + (cellH-drawH)/2
			content.WriteString(fmt.Sprintf("q %s 0 0 %s %s %s cm /%s Do Q\n",
				pdfcore.FormatReal(scale), pdfcore.FormatReal(scale),
				pdfcore.FormatReal(tx), pdfcore.FormatReal(ty), name))
		}
		content.WriteString("Q\n")
		if err := out.appendContent(page, []byte(content.String()), true); err != nil {
			return nil, OperationReport{}, err
		}
		sheetSource = append(sheetSource, chosenSource)
	}

	op.pageCount = len(out.pages)
	pageRefMap := make(map[int]pdfcore.Ref, len(sourceToOutputRef))
	for i, page := range d.pages {
		sourceNum := i + 1
		if ref, ok := sourceToOutputRef[sourceNum]; ok {
			pageRefMap[page.Ref.Num] = ref
		}
	}
	ctx := &carryContext{
		op:              op,
		src:             d,
		dst:             out,
		im:              im,
		pageMap:         sourceToOutputNum,
		pageRefMap:      pageRefMap,
		oldPageRefToNum: make(map[int]int, len(d.pages)),
		newPageRefSet:   make(map[int]bool, len(pageRefMap)),
		destNameMap:     make(map[string]string),
		droppedDest:     make(map[string]bool),
		actionCache:     make(map[refKey]actionCopyEntry),
		actionProgress:  make(map[refKey]bool),
		fixedActions:    make(map[int]actionFixResult),
	}
	for i, page := range d.pages {
		ctx.oldPageRefToNum[page.Ref.Num] = i + 1
	}
	for _, ref := range pageRefMap {
		ctx.newPageRefSet[ref.Num] = true
	}
	if err := copyDocumentInfo(out, d, im); err != nil {
		return nil, OperationReport{}, err
	}
	ctx.prepareDestinations()
	if err := ctx.carryNames(); err != nil {
		return nil, OperationReport{}, err
	}
	if err := ctx.carryOutlines(); err != nil {
		return nil, OperationReport{}, err
	}
	if formObj, ok := d.catalog.Get("AcroForm"); ok && !pdfcore.IsNull(formObj) {
		op.report.warn(OperationWarningForms, "AcroForm dropped: interactive form fields cannot be remapped to n-up sheets")
		op.report.drop("forms")
	}
	if err := ctx.carryOutputIntents(); err != nil {
		return nil, OperationReport{}, err
	}
	labels, labelErr := d.PageLabels()
	if labelErr != nil {
		if _, ok := d.catalog.Get("PageLabels"); ok {
			op.report.warn(OperationWarningPageLabels, "page labels dropped: %v", labelErr)
			op.report.drop("page-labels")
		}
	} else if len(labels) > 0 {
		newToOld := make([]int, len(sheetSource))
		for i, sourcePage := range sheetSource {
			if sourcePage >= 1 && sourcePage <= d.PageCount() {
				newToOld[i] = sourcePage - 1
			} else {
				newToOld[i] = -1
			}
		}
		if mapped := remapPageLabels(labels, newToOld); len(mapped) > 0 {
			op.pageLabels = mapped
			op.report.preserve("page-labels")
		}
	}
	if err := ctx.carryStructTree(false); err != nil {
		return nil, OperationReport{}, err
	}
	if err := ctx.carryOpenActionAA(true); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.writeAccumulated(); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.applyPageLabels(); err != nil {
		return nil, OperationReport{}, err
	}
	if err := out.rebuildPageTree(); err != nil {
		return nil, OperationReport{}, err
	}
	if _, err := out.Optimize(); err != nil {
		return nil, OperationReport{}, err
	}
	report := op.finalizeReport()
	return out, report, nil
}

func chooseGrid(perSheet int, paperW, paperH float64) (int, int) {
	if perSheet == 2 {
		if paperW >= paperH {
			return 2, 1
		}
		return 1, 2
	}
	bestCols, bestRows := 1, perSheet
	bestScore := math.Inf(1)
	paperAspect := paperW / paperH
	for cols := 1; cols <= perSheet; cols++ {
		if perSheet%cols != 0 {
			continue
		}
		rows := perSheet / cols
		cellAspect := (paperW / float64(cols)) / (paperH / float64(rows))
		score := math.Abs(math.Log(cellAspect / paperAspect))
		// Prefer wider grids when scores tie (landscape-friendly).
		if score < bestScore-1e-9 || (math.Abs(score-bestScore) < 1e-9 && cols > bestCols) {
			bestScore = score
			bestCols, bestRows = cols, rows
		}
	}
	return bestCols, bestRows
}

func bookletOrder(pageCount, perSheet, cols, rows int, binding string) []int {
	sheets := int(math.Ceil(float64(pageCount) / float64(2*perSheet)))
	totalSlots := sheets * 2 * perSheet
	order := make([]int, totalSlots)
	value := func(page int) int {
		if page < 1 || page > pageCount {
			return 0
		}
		return page
	}
	N := totalSlots
	if perSheet == 2 {
		for s := 0; s < sheets; s++ {
			front := s * 2 * perSheet
			back := front + perSheet
			left := N - 2*s
			right := 1 + 2*s
			order[front] = value(left)
			order[front+1] = value(right)
			if cols == 1 {
				// Vertical stacking: the back side is rotated 180 degrees.
				order[back] = value(N - 1 - 2*s)
				order[back+1] = value(2 + 2*s)
			} else {
				order[back] = value(2 + 2*s)
				order[back+1] = value(N - 1 - 2*s)
			}
		}
		return order
	}
	if perSheet == 4 {
		for s := 0; s < sheets; s++ {
			n := s * 4
			front := s * 2 * perSheet
			back := front + perSheet
			frontPages := []int{N - n, 1 + n, 3 + n, N - 2 - n}
			backPages := []int{2 + n, N - 1 - n, N - 3 - n, 4 + n}
			if cols == 2 && rows == 2 && cols > rows {
				// Landscape back side mapping.
				backPages = []int{4 + n, N - 3 - n, N - 1 - n, 2 + n}
			}
			for i := 0; i < 4; i++ {
				order[front+i] = value(frontPages[i])
				order[back+i] = value(backPages[i])
			}
		}
		return order
	}
	// Generic alternating imposition for 6/8-up booklets.
	for s := 0; s < sheets; s++ {
		offset := s * perSheet
		front := s * 2 * perSheet
		back := front + perSheet
		for j := 0; j < perSheet; j++ {
			var page int
			if j%2 == 0 {
				page = N - offset - j/2
			} else {
				page = 1 + offset + j/2
			}
			order[front+j] = value(page)
			var backPage int
			if j%2 == 0 {
				backPage = 2 + offset + j/2
			} else {
				backPage = N - 1 - offset - j/2
			}
			order[back+j] = value(backPage)
		}
	}
	return order
}

func (d *Document) newBlankPage(width, height float64) (*Page, error) {
	resources := make(pdfcore.Dict)
	dict := pdfcore.Dict{
		"Type":      pdfcore.Name("Page"),
		"MediaBox":  pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(width), pdfcore.Real(height)},
		"Resources": resources,
	}
	ref := d.file.AddObject(dict)
	page := &Page{
		Ref:            ref,
		Dict:           dict,
		Index:          len(d.pages) + 1,
		MediaBox:       Rect{X1: 0, Y1: 0, X2: width, Y2: height},
		CropBox:        Rect{X1: 0, Y1: 0, X2: width, Y2: height},
		Resources:      resources,
		resourcesOwned: true,
	}
	d.pages = append(d.pages, page)
	d.dirty = true
	return page, nil
}

// buildPageForm creates a Form XObject for a source page in the destination
// importer's file and returns its reference plus displayed dimensions.
func buildPageForm(im *importer, page *Page) (pdfcore.Ref, float64, float64, error) {
	src := im.src
	doc := &Document{file: src}
	content, err := doc.pageContent(page)
	if err != nil {
		return pdfcore.Ref{}, 0, 0, err
	}
	box := page.MediaBox
	x0, y0 := minFloat(box.X1, box.X2), minFloat(box.Y1, box.Y2)
	width, height := box.Width(), box.Height()
	rotation := normalizeRotation(page.Rotation)
	dispW, dispH := width, height
	var matrix string
	switch rotation {
	case 90:
		dispW, dispH = height, width
		matrix = fmt.Sprintf("0 -1 1 0 0 %s cm", pdfcore.FormatReal(width))
	case 180:
		matrix = fmt.Sprintf("-1 0 0 -1 %s %s cm", pdfcore.FormatReal(width), pdfcore.FormatReal(height))
	case 270:
		dispW, dispH = height, width
		matrix = fmt.Sprintf("0 1 -1 0 %s 0 cm", pdfcore.FormatReal(height))
	}
	var wrapped strings.Builder
	wrapped.WriteString("q 1 0 0 1 ")
	wrapped.WriteString(pdfcore.FormatReal(-x0))
	wrapped.WriteByte(' ')
	wrapped.WriteString(pdfcore.FormatReal(-y0))
	wrapped.WriteString(" cm ")
	if matrix != "" {
		wrapped.WriteString(matrix)
		wrapped.WriteByte(' ')
	}
	wrapped.WriteString("q\n")
	wrapped.Write(content)
	wrapped.WriteString("\nQ Q\n")

	var resources pdfcore.Object = pdfcore.Dict{}
	if page.ResourcesRef != nil {
		imported, err := im.importRef(*page.ResourcesRef)
		if err != nil {
			return pdfcore.Ref{}, 0, 0, err
		}
		resources = imported
	} else if page.Resources != nil {
		imported, err := im.importObject(page.Resources)
		if err != nil {
			return pdfcore.Ref{}, 0, 0, err
		}
		resources = imported
	}
	streamDict := pdfcore.Dict{
		"Type":      pdfcore.Name("XObject"),
		"Subtype":   pdfcore.Name("Form"),
		"BBox":      pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(dispW), pdfcore.Real(dispH)},
		"Resources": resources,
		"Filter":    pdfcore.Name("FlateDecode"),
	}
	ref := im.dst.AddObject(&pdfcore.Stream{Dict: streamDict, Data: deflate([]byte(wrapped.String()))})
	return ref, dispW, dispH, nil
}
