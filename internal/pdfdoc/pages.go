package pdfdoc

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// PageInfo describes a page's geometry without exposing PDF dictionaries.
type PageInfo struct {
	Number        int
	Width         float64
	Height        float64
	RotatedWidth  float64
	RotatedHeight float64
	Rotation      int
	MediaBox      Rect
	CropBox       Rect
	HasCropBox    bool
}

// PageInfos returns geometry information for every page.
func (d *Document) PageInfos() []PageInfo {
	out := make([]PageInfo, len(d.pages))
	for i, p := range d.pages {
		out[i] = PageInfo{
			Number:        i + 1,
			Width:         p.PageWidth(),
			Height:        p.PageHeight(),
			RotatedWidth:  p.RotatedWidth(),
			RotatedHeight: p.RotatedHeight(),
			Rotation:      p.Rotation,
			MediaBox:      p.MediaBox,
			CropBox:       p.CropBox,
			HasCropBox:    p.HasCropBox,
		}
	}
	return out
}

// PageDimensions returns the media box width and height of a page.
func (d *Document) PageDimensions(number int) (float64, float64, error) {
	page, err := d.Page(number)
	if err != nil {
		return 0, 0, err
	}
	return page.PageWidth(), page.PageHeight(), nil
}

type refKey struct {
	num int
	gen int
}

// importer copies objects from one file into another, remapping indirect
// references and preserving shared structure within a single import session.
type importer struct {
	dst   *pdfcore.File
	src   *pdfcore.File
	remap map[refKey]pdfcore.Ref
}

func newImporter(dst, src *pdfcore.File) *importer {
	return &importer{dst: dst, src: src, remap: make(map[refKey]pdfcore.Ref)}
}

func (im *importer) importRef(ref pdfcore.Ref) (pdfcore.Ref, error) {
	key := refKey{num: ref.Num, gen: ref.Gen}
	if existing, ok := im.remap[key]; ok {
		return existing, nil
	}
	obj, err := im.src.GetObject(ref.Num)
	if err != nil {
		return pdfcore.Ref{}, err
	}
	newRef := im.dst.Reserve()
	im.remap[key] = newRef
	imported, err := im.importObject(obj)
	if err != nil {
		return pdfcore.Ref{}, err
	}
	im.dst.SetObject(newRef.Num, imported)
	return newRef, nil
}

func (im *importer) importObject(obj pdfcore.Object) (pdfcore.Object, error) {
	switch v := obj.(type) {
	case pdfcore.Ref:
		return im.importRef(v)
	case pdfcore.Array:
		out := make(pdfcore.Array, len(v))
		for i, item := range v {
			imported, err := im.importObject(item)
			if err != nil {
				return nil, err
			}
			out[i] = imported
		}
		return out, nil
	case pdfcore.Dict:
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			imported, err := im.importObject(v[key])
			if err != nil {
				return nil, err
			}
			out[key] = imported
		}
		return out, nil
	case *pdfcore.Stream:
		if v == nil {
			return pdfcore.Null{}, nil
		}
		importedDict, err := im.importObject(v.Dict)
		if err != nil {
			return nil, err
		}
		return &pdfcore.Stream{Dict: importedDict.(pdfcore.Dict), Data: append([]byte(nil), v.Data...)}, nil
	default:
		return pdfcore.Clone(obj), nil
	}
}

func (d *Document) setPageRefs(refs []pdfcore.Ref) error {
	kids := make(pdfcore.Array, len(refs))
	for i, ref := range refs {
		kids[i] = ref
	}
	d.pagesRoot["Type"] = pdfcore.Name("Pages")
	d.pagesRoot["Kids"] = kids
	d.pagesRoot["Count"] = pdfcore.Int(len(refs))
	d.file.SetObject(d.pagesRootRef.Num, d.pagesRoot)
	d.catalog["Pages"] = d.pagesRootRef
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.pages = nil
	if err := d.loadPages(); err != nil {
		return err
	}
	d.dirty = true
	return nil
}

func copyDocumentInfo(dst, src *Document, im *importer) error {
	info, err := src.file.Info()
	if err != nil {
		return err
	}
	if info != nil {
		imported, err := im.importObject(info)
		if err != nil {
			return err
		}
		if dict, ok := imported.(pdfcore.Dict); ok {
			ref := dst.file.AddObject(dict)
			dst.file.Trailer()["Info"] = ref
		}
	}
	for _, key := range []string{"PageLayout", "PageMode", "ViewerPreferences", "Lang", "Metadata"} {
		value, ok := src.catalog.Get(key)
		if !ok {
			continue
		}
		imported, err := im.importObject(value)
		if err != nil {
			return err
		}
		dst.catalog[key] = imported
	}
	dst.file.SetObject(dst.catalogRef.Num, dst.catalog)
	return nil
}

// ExtractPages builds a new document containing the requested pages in the
// given order.
func (d *Document) ExtractPages(numbers []int) (*Document, error) {
	doc, _, err := d.ExtractPagesWithReport(numbers)
	return doc, err
}

// ExtractPagesWithReport behaves like ExtractPages and also returns the
// structured operation report describing which catalog structures were
// preserved, remapped or dropped.
func (d *Document) ExtractPagesWithReport(numbers []int) (*Document, OperationReport, error) {
	if len(numbers) == 0 {
		return nil, OperationReport{}, fmt.Errorf("%w: no pages requested", ErrInvalidPage)
	}
	seen := make(map[int]bool, len(numbers))
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return nil, OperationReport{}, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		if seen[number] {
			return nil, OperationReport{}, fmt.Errorf("%w: duplicate page %d", ErrInvalidPage, number)
		}
		seen[number] = true
	}
	out := New()
	op := newOperationCarry(out, "extract-pages")
	op.setDocsCount(1)
	ctx, err := op.preparePages(d, numbers)
	if err != nil {
		return nil, OperationReport{}, err
	}
	if err := copyDocumentInfo(out, d, ctx.im); err != nil {
		return nil, OperationReport{}, err
	}
	identity := len(numbers) == d.PageCount()
	for i, number := range numbers {
		if number != i+1 {
			identity = false
			break
		}
	}
	if err := op.carryPreparedSource(ctx, identity, true); err != nil {
		return nil, OperationReport{}, err
	}
	if err := out.setPageRefs(ctx.newPageRefs); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.writeAccumulated(); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.applyPageLabels(); err != nil {
		return nil, OperationReport{}, err
	}
	if _, err := out.Optimize(); err != nil {
		return nil, OperationReport{}, err
	}
	report := op.finalizeReport()
	return out, report, nil
}

// Merge combines documents in order into a new document. Document metadata is
// copied from the first document.
func Merge(docs []*Document) (*Document, error) {
	doc, _, err := MergeWithReport(docs)
	return doc, err
}

// MergeWithReport behaves like Merge and also returns the structured operation
// report.
func MergeWithReport(docs []*Document) (*Document, OperationReport, error) {
	return mergeDocuments(docs, nil, false)
}

// MergeWithRanges merges documents using one page range expression per input.
// An empty range expression selects every page of that input.
func MergeWithRanges(docs []*Document, ranges []string) (*Document, error) {
	doc, _, err := MergeWithRangesWithReport(docs, ranges)
	return doc, err
}

// MergeWithRangesWithReport behaves like MergeWithRanges and also returns the
// structured operation report.
func MergeWithRangesWithReport(docs []*Document, ranges []string) (*Document, OperationReport, error) {
	return mergeDocuments(docs, ranges, true)
}

func mergeDocuments(docs []*Document, ranges []string, useRanges bool) (*Document, OperationReport, error) {
	if len(docs) == 0 {
		return nil, OperationReport{}, fmt.Errorf("%w: no documents to merge", ErrInvalidDocument)
	}
	if useRanges && len(ranges) > 0 && len(ranges) != len(docs) {
		return nil, OperationReport{}, fmt.Errorf("%w: expected %d page ranges", ErrInvalidSelection, len(docs))
	}
	for index, src := range docs {
		if src == nil {
			return nil, OperationReport{}, fmt.Errorf("%w: document %d is nil", ErrInvalidDocument, index)
		}
	}
	operation := "merge"
	if useRanges {
		operation = "merge-with-ranges"
	}
	out := New()
	op := newOperationCarry(out, operation)
	op.setDocsCount(len(docs))
	refs := make([]pdfcore.Ref, 0)
	for index, src := range docs {
		op.nextDocIndex(index)
		var selected []int
		if useRanges {
			spec := ""
			if index < len(ranges) {
				spec = ranges[index]
			}
			numbers, err := ParsePageSelection(spec, src.PageCount())
			if err != nil {
				return nil, OperationReport{}, err
			}
			selected = numbers
		} else {
			selected = make([]int, src.PageCount())
			for i := range selected {
				selected[i] = i + 1
			}
		}
		ctx, err := op.preparePages(src, selected)
		if err != nil {
			return nil, OperationReport{}, err
		}
		if index == 0 {
			if err := copyDocumentInfo(out, src, ctx.im); err != nil {
				return nil, OperationReport{}, err
			}
		}
		if err := op.carryPreparedSource(ctx, false, index == 0); err != nil {
			return nil, OperationReport{}, err
		}
		refs = append(refs, ctx.newPageRefs...)
	}
	if err := out.setPageRefs(refs); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.writeAccumulated(); err != nil {
		return nil, OperationReport{}, err
	}
	if err := op.applyPageLabels(); err != nil {
		return nil, OperationReport{}, err
	}
	if _, err := out.Optimize(); err != nil {
		return nil, OperationReport{}, err
	}
	report := op.finalizeReport()
	return out, report, nil
}

// RemovePages deletes the selected pages from the document.
func (d *Document) RemovePages(numbers []int) error {
	if len(numbers) == 0 {
		return fmt.Errorf("%w: no pages selected", ErrInvalidPage)
	}
	remove := make(map[int]bool, len(numbers))
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		remove[number] = true
	}
	if len(remove) >= len(d.pages) {
		return fmt.Errorf("%w: cannot remove every page", ErrInvalidPage)
	}
	oldPages := append([]*Page(nil), d.pages...)
	oldToNew := make(map[int]int, len(oldPages))
	kept := make([]*Page, 0, len(oldPages)-len(remove))
	newToOld := make([]int, 0, len(oldPages)-len(remove))
	for i, page := range oldPages {
		oldNum := i + 1
		if remove[oldNum] {
			oldToNew[oldNum] = 0
			continue
		}
		oldToNew[oldNum] = len(kept) + 1
		kept = append(kept, page)
		newToOld = append(newToOld, i)
	}
	report := OperationReport{Operation: "remove-pages"}
	hadLabels := false
	if _, ok := d.catalog.Get("PageLabels"); ok {
		hadLabels = true
	}
	labels, labelErr := d.PageLabels()
	if err := d.applyPageSetChange(&report, oldPages, kept, oldToNew, newToOld, labels, labelErr, hadLabels, true, true); err != nil {
		return err
	}
	report.normalize()
	d.lastReport = report.clone()
	return nil
}

// ReorderPages rearranges the document according to order, a permutation of
// one-based page numbers.
func (d *Document) ReorderPages(order []int) error {
	if len(order) != len(d.pages) {
		return fmt.Errorf("%w: order must contain %d pages", ErrInvalidSelection, len(d.pages))
	}
	seen := make(map[int]bool, len(order))
	next := make([]*Page, len(order))
	for i, number := range order {
		if number < 1 || number > len(d.pages) {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		if seen[number] {
			return fmt.Errorf("%w: duplicate page %d", ErrInvalidSelection, number)
		}
		seen[number] = true
		next[i] = d.pages[number-1]
	}
	identity := true
	for i, page := range next {
		if page != d.pages[i] {
			identity = false
			break
		}
	}
	if identity {
		d.pages = next
		for i, page := range d.pages {
			page.Index = i + 1
		}
		d.dirty = true
		report := OperationReport{Operation: "reorder-pages"}
		report.normalize()
		d.lastReport = report.clone()
		return nil
	}
	oldPages := append([]*Page(nil), d.pages...)
	oldToNew := make(map[int]int, len(oldPages))
	newToOld := make([]int, len(next))
	for newIndex, page := range next {
		oldIndex := -1
		for i, oldPage := range oldPages {
			if oldPage == page {
				oldIndex = i
				break
			}
		}
		oldNum := oldIndex + 1
		oldToNew[oldNum] = newIndex + 1
		newToOld[newIndex] = oldIndex
	}
	report := OperationReport{Operation: "reorder-pages"}
	hadLabels := false
	if _, ok := d.catalog.Get("PageLabels"); ok {
		hadLabels = true
	}
	labels, labelErr := d.PageLabels()
	if err := d.applyPageSetChange(&report, oldPages, next, oldToNew, newToOld, labels, labelErr, hadLabels, true, false); err != nil {
		return err
	}
	report.normalize()
	d.lastReport = report.clone()
	return nil
}

// RotatePages adds a clockwise rotation (a multiple of 90 degrees) to the
// selected pages.
func (d *Document) RotatePages(numbers []int, degrees int) error {
	if degrees%90 != 0 {
		return fmt.Errorf("%w: rotation must be a multiple of 90", ErrInvalidPage)
	}
	if len(numbers) == 0 {
		return fmt.Errorf("%w: no pages selected", ErrInvalidPage)
	}
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		page := d.pages[number-1]
		page.Rotation = normalizeRotation(page.Rotation + degrees)
		page.Dict["Rotate"] = pdfcore.Int(page.Rotation)
		d.file.SetObject(page.Ref.Num, page.Dict)
	}
	d.dirty = true
	return nil
}

// CropPages sets the CropBox for the selected pages.
func (d *Document) CropPages(numbers []int, box Rect) error {
	if box.Width() <= 0 || box.Height() <= 0 {
		return fmt.Errorf("%w: crop box must have positive size", ErrInvalidPage)
	}
	if len(numbers) == 0 {
		return fmt.Errorf("%w: no pages selected", ErrInvalidPage)
	}
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		page := d.pages[number-1]
		page.CropBox = box
		page.HasCropBox = true
		page.Dict["CropBox"] = box.Array()
		d.file.SetObject(page.Ref.Num, page.Dict)
	}
	d.dirty = true
	return nil
}

// CropMargins shrinks each selected page's crop box by the given margins
// (left, top, right, bottom) in points, relative to its media box.
func (d *Document) CropMargins(numbers []int, left, top, right, bottom float64) error {
	if left < 0 || top < 0 || right < 0 || bottom < 0 {
		return fmt.Errorf("%w: margins must be non-negative", ErrInvalidPage)
	}
	if len(numbers) == 0 {
		return fmt.Errorf("%w: no pages selected", ErrInvalidPage)
	}
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		page := d.pages[number-1]
		media := page.MediaBox
		x1 := minFloat(media.X1, media.X2) + left
		y1 := minFloat(media.Y1, media.Y2) + bottom
		x2 := maxFloat(media.X1, media.X2) - right
		y2 := maxFloat(media.Y1, media.Y2) - top
		if x2 <= x1 || y2 <= y1 {
			return fmt.Errorf("%w: margins leave no page area on page %d", ErrInvalidPage, number)
		}
		box := Rect{X1: x1, Y1: y1, X2: x2, Y2: y2}
		page.CropBox = box
		page.HasCropBox = true
		page.Dict["CropBox"] = box.Array()
		d.file.SetObject(page.Ref.Num, page.Dict)
	}
	d.dirty = true
	return nil
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
