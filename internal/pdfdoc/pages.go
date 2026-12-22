package pdfdoc

import (
	"errors"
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
		for key, value := range v {
			imported, err := im.importObject(value)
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

// importPage copies one page (with inherited attributes materialized) into the
// destination importer.
func importPage(im *importer, page *Page) (pdfcore.Ref, error) {
	newRef := im.dst.Reserve()
	im.remap[refKey{num: page.Ref.Num, gen: page.Ref.Gen}] = newRef

	dict := page.Dict.Clone()
	delete(dict, "Parent")
	dict["Type"] = pdfcore.Name("Page")
	dict["MediaBox"] = page.MediaBox.Array()
	if page.HasCropBox {
		dict["CropBox"] = page.CropBox.Array()
	} else {
		delete(dict, "CropBox")
	}
	if page.Rotation != 0 {
		dict["Rotate"] = pdfcore.Int(page.Rotation)
	} else {
		delete(dict, "Rotate")
	}
	if page.ResourcesRef != nil {
		dict["Resources"] = *page.ResourcesRef
	} else if page.Resources != nil {
		dict["Resources"] = page.Resources
	} else {
		delete(dict, "Resources")
	}
	imported, err := im.importObject(dict)
	if err != nil {
		return pdfcore.Ref{}, err
	}
	importedDict, ok := imported.(pdfcore.Dict)
	if !ok {
		return pdfcore.Ref{}, errors.New("pdfdoc: imported page is not a dictionary")
	}
	im.dst.SetObject(newRef.Num, importedDict)
	return newRef, nil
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
	for _, key := range []string{"PageLayout", "PageMode", "ViewerPreferences", "Lang", "MarkInfo", "Metadata"} {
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
	if len(numbers) == 0 {
		return nil, fmt.Errorf("%w: no pages requested", ErrInvalidPage)
	}
	seen := make(map[int]bool, len(numbers))
	refs := make([]pdfcore.Ref, 0, len(numbers))
	out := New()
	im := newImporter(out.file, d.file)
	for _, number := range numbers {
		if number < 1 || number > len(d.pages) {
			return nil, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
		}
		if seen[number] {
			return nil, fmt.Errorf("%w: duplicate page %d", ErrInvalidPage, number)
		}
		seen[number] = true
		ref, err := importPage(im, d.pages[number-1])
		if err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	if err := out.setPageRefs(refs); err != nil {
		return nil, err
	}
	if err := copyDocumentInfo(out, d, im); err != nil {
		return nil, err
	}
	return out, nil
}

// Merge combines documents in order into a new document. Document metadata is
// copied from the first document.
func Merge(docs []*Document) (*Document, error) {
	if len(docs) == 0 {
		return nil, fmt.Errorf("%w: no documents to merge", ErrInvalidDocument)
	}
	out := New()
	refs := make([]pdfcore.Ref, 0)
	for index, src := range docs {
		if src == nil {
			return nil, fmt.Errorf("%w: document %d is nil", ErrInvalidDocument, index)
		}
		im := newImporter(out.file, src.file)
		for _, page := range src.pages {
			ref, err := importPage(im, page)
			if err != nil {
				return nil, err
			}
			refs = append(refs, ref)
		}
		if index == 0 {
			if err := copyDocumentInfo(out, src, im); err != nil {
				return nil, err
			}
		}
	}
	if err := out.setPageRefs(refs); err != nil {
		return nil, err
	}
	return out, nil
}

// MergeWithRanges merges documents using one page range expression per input.
// An empty range expression selects every page of that input.
func MergeWithRanges(docs []*Document, ranges []string) (*Document, error) {
	if len(ranges) > 0 && len(ranges) != len(docs) {
		return nil, fmt.Errorf("%w: expected %d page ranges", ErrInvalidSelection, len(docs))
	}
	out := New()
	refs := make([]pdfcore.Ref, 0)
	for index, src := range docs {
		if src == nil {
			return nil, fmt.Errorf("%w: document %d is nil", ErrInvalidDocument, index)
		}
		spec := ""
		if index < len(ranges) {
			spec = ranges[index]
		}
		numbers, err := ParsePageSelection(spec, src.PageCount())
		if err != nil {
			return nil, err
		}
		im := newImporter(out.file, src.file)
		for _, number := range numbers {
			ref, err := importPage(im, src.pages[number-1])
			if err != nil {
				return nil, err
			}
			refs = append(refs, ref)
		}
		if index == 0 {
			if err := copyDocumentInfo(out, src, im); err != nil {
				return nil, err
			}
		}
	}
	if err := out.setPageRefs(refs); err != nil {
		return nil, err
	}
	return out, nil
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
	kept := make([]*Page, 0, len(d.pages)-len(remove))
	for i, page := range d.pages {
		if remove[i+1] {
			continue
		}
		kept = append(kept, page)
	}
	d.pages = kept
	for i, page := range d.pages {
		page.Index = i + 1
	}
	d.dirty = true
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
	d.pages = next
	for i, page := range d.pages {
		page.Index = i + 1
	}
	d.dirty = true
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
