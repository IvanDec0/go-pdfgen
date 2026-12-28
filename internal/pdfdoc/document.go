// Package pdfdoc is the document model and operations layer of the editor. It
// sits on top of internal/pdfcore: pdfcore knows PDF syntax, pdfdoc knows
// pages, the page tree and document-level operations.
package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Errors returned by the document layer.
var (
	ErrInvalidPage     = errors.New("pdfdoc: invalid page")
	ErrInvalidDocument = errors.New("pdfdoc: invalid document")
	ErrUnsupported     = errors.New("pdfdoc: unsupported")
	ErrEncrypted       = pdfcore.ErrEncrypted
	ErrWrongPassword   = pdfcore.ErrWrongPassword
)

// OpenOptions configures opening a PDF document.
type OpenOptions struct {
	Password string
	// Repair enables bounded recovery from damaged cross-reference data,
	// truncated files, wrong stream lengths and missing trailer fields. The
	// outcome is available from Document.RepairReport.
	Repair bool
}

// Rect is a PDF rectangle in user space units (points).
type Rect struct {
	X1 float64
	Y1 float64
	X2 float64
	Y2 float64
}

// Width returns the absolute width of the rectangle.
func (r Rect) Width() float64 { return math.Abs(r.X2 - r.X1) }

// Height returns the absolute height of the rectangle.
func (r Rect) Height() float64 { return math.Abs(r.Y2 - r.Y1) }

// Array converts the rectangle into a PDF array.
func (r Rect) Array() pdfcore.Array {
	return pdfcore.Array{pdfcore.Real(r.X1), pdfcore.Real(r.Y1), pdfcore.Real(r.X2), pdfcore.Real(r.Y2)}
}

// Page is a resolved page tree leaf with inherited attributes materialized.
type Page struct {
	Ref            pdfcore.Ref
	Dict           pdfcore.Dict
	Index          int
	MediaBox       Rect
	CropBox        Rect
	HasCropBox     bool
	Rotation       int
	Resources      pdfcore.Dict
	ResourcesRef   *pdfcore.Ref
	resourcesOwned bool
}

// PageWidth returns the media box width.
func (p *Page) PageWidth() float64 { return p.MediaBox.Width() }

// PageHeight returns the media box height.
func (p *Page) PageHeight() float64 { return p.MediaBox.Height() }

// RotatedWidth returns the displayed width after page rotation.
func (p *Page) RotatedWidth() float64 {
	if p.Rotation == 90 || p.Rotation == 270 {
		return p.MediaBox.Height()
	}
	return p.MediaBox.Width()
}

// RotatedHeight returns the displayed height after page rotation.
func (p *Page) RotatedHeight() float64 {
	if p.Rotation == 90 || p.Rotation == 270 {
		return p.MediaBox.Width()
	}
	return p.MediaBox.Height()
}

// Document is an editable PDF document.
type Document struct {
	file         *pdfcore.File
	catalogRef   pdfcore.Ref
	catalog      pdfcore.Dict
	pagesRootRef pdfcore.Ref
	pagesRoot    pdfcore.Dict
	pages        []*Page

	password string

	encryptOnSave *pdfcore.EncryptOptions
	decryptOnSave bool
	dirty         bool

	lastReport OperationReport
}

// Open parses a PDF document from memory.
func Open(data []byte, opts OpenOptions) (*Document, error) {
	file, err := pdfcore.Open(data, pdfcore.OpenOptions{Password: opts.Password, Repair: opts.Repair})
	if err != nil {
		return nil, err
	}
	catalog, err := file.Catalog()
	if err != nil {
		return nil, err
	}
	catalogRef, ok := file.Trailer()["Root"].(pdfcore.Ref)
	if !ok {
		catalogRef = file.AddObject(catalog)
		file.Trailer()["Root"] = catalogRef
	}
	pagesObj, ok := catalog["Pages"]
	if !ok {
		return nil, errors.New("pdfdoc: catalog is missing Pages")
	}
	pagesRef, ok := pagesObj.(pdfcore.Ref)
	if !ok {
		dict, ok := pagesObj.(pdfcore.Dict)
		if !ok {
			return nil, errors.New("pdfdoc: catalog Pages is not a dictionary")
		}
		pagesRef = file.AddObject(dict)
		catalog["Pages"] = pagesRef
	}
	pagesRootObj, err := file.Resolve(pagesRef)
	if err != nil {
		return nil, err
	}
	pagesRoot, ok := pagesRootObj.(pdfcore.Dict)
	if !ok {
		return nil, errors.New("pdfdoc: page tree root is not a dictionary")
	}
	doc := &Document{
		file:         file,
		catalogRef:   catalogRef,
		catalog:      catalog,
		pagesRootRef: pagesRef,
		pagesRoot:    pagesRoot,
		password:     opts.Password,
	}
	if err := doc.loadPages(); err != nil {
		return nil, err
	}
	return doc, nil
}

// New creates an empty PDF document.
func New() *Document {
	file := pdfcore.NewFile()
	catalog, _ := file.Catalog()
	rootObj, _ := catalog["Pages"].(pdfcore.Ref)
	pagesRootObj, _ := file.Resolve(rootObj)
	pagesRoot, _ := pagesRootObj.(pdfcore.Dict)
	return &Document{
		file:         file,
		catalogRef:   pdfcore.Ref{Num: 1},
		catalog:      catalog,
		pagesRootRef: rootObj,
		pagesRoot:    pagesRoot,
	}
}

// File exposes the underlying syntax document for advanced use.
func (d *Document) File() *pdfcore.File { return d.file }

// Version returns the PDF version.
func (d *Document) Version() string { return d.file.Version() }

// Encrypted reports whether the document was opened encrypted.
func (d *Document) Encrypted() bool { return d.file.Encrypted() }

// Permissions returns the effective permission flags.
func (d *Document) Permissions() pdfcore.Permissions { return d.file.Permissions() }

// PageCount returns the number of pages.
func (d *Document) PageCount() int { return len(d.pages) }

// Pages returns the resolved pages in document order. Callers must not retain
// the slice across mutations.
func (d *Document) Pages() []*Page { return d.pages }

// Page returns the page with the given one-based page number.
func (d *Document) Page(number int) (*Page, error) {
	if number < 1 || number > len(d.pages) {
		return nil, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, number, len(d.pages))
	}
	return d.pages[number-1], nil
}

type inheritedAttrs struct {
	mediaBox     *Rect
	cropBox      *Rect
	hasCrop      bool
	rotate       *int
	resources    pdfcore.Dict
	resourcesRef *pdfcore.Ref
}

func (d *Document) loadPages() error {
	visited := make(map[int]bool)
	kidsObj, _ := d.pagesRoot.Get("Kids")
	kids, _ := kidsObj.(pdfcore.Array)
	// The root may carry inherited attributes.
	rootInherited := attrsFromDict(d.file, d.pagesRoot, inheritedAttrs{})
	for i, kid := range kids {
		if err := d.walkPageNode(kid, d.pagesRootRef, rootInherited, visited, 0); err != nil {
			return err
		}
		_ = i
	}
	// Normalize indexes.
	for i, p := range d.pages {
		p.Index = i + 1
	}
	return nil
}

func (d *Document) walkPageNode(kid pdfcore.Object, parentRef pdfcore.Ref, inherited inheritedAttrs, visited map[int]bool, depth int) error {
	if depth > 64 {
		return errors.New("pdfdoc: page tree is too deep")
	}
	ref, isRef := kid.(pdfcore.Ref)
	var dict pdfcore.Dict
	if isRef {
		if visited[ref.Num] {
			return errors.New("pdfdoc: cycle in page tree")
		}
		visited[ref.Num] = true
		obj, err := d.file.GetObject(ref.Num)
		if err != nil {
			return err
		}
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			return err
		}
		var ok bool
		dict, ok = resolved.(pdfcore.Dict)
		if !ok {
			return errors.New("pdfdoc: page tree node is not a dictionary")
		}
	} else {
		var ok bool
		dict, ok = kid.(pdfcore.Dict)
		if !ok {
			return errors.New("pdfdoc: page tree node is not a dictionary")
		}
		ref = d.file.AddObject(dict)
	}
	attrs := attrsFromDict(d.file, dict, inherited)
	nodeType, _ := dict.NameValue("Type")
	isPages := nodeType == "Pages"
	if nodeType == "" {
		_, hasKids := dict.Get("Kids")
		isPages = hasKids
	}
	if isPages {
		kidsObj, _ := dict.Get("Kids")
		kids, _ := kidsObj.(pdfcore.Array)
		for i, child := range kids {
			// Normalize direct page dictionaries into indirect objects.
			if childDict, ok := child.(pdfcore.Dict); ok {
				childRef := d.file.AddObject(childDict)
				kids[i] = childRef
				child = childRef
			}
			if err := d.walkPageNode(child, ref, attrs, visited, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	// Leaf page.
	if ref.Num == 0 {
		ref = d.file.AddObject(dict)
	}
	page := &Page{
		Ref:      ref,
		Dict:     dict,
		MediaBox: defaultMediaBox(),
		Rotation: 0,
	}
	if attrs.mediaBox != nil {
		page.MediaBox = *attrs.mediaBox
	}
	if attrs.hasCrop {
		page.CropBox = *attrs.cropBox
		page.HasCropBox = true
	} else {
		page.CropBox = page.MediaBox
	}
	if attrs.rotate != nil {
		page.Rotation = normalizeRotation(*attrs.rotate)
	}
	if attrs.resources != nil {
		page.Resources = attrs.resources
		page.ResourcesRef = attrs.resourcesRef
	}
	d.pages = append(d.pages, page)
	return nil
}

func attrsFromDict(file *pdfcore.File, dict pdfcore.Dict, inherited inheritedAttrs) inheritedAttrs {
	out := inherited
	resolve := func(obj pdfcore.Object) pdfcore.Object {
		if file == nil {
			return obj
		}
		if resolved, err := file.Resolve(obj); err == nil {
			return resolved
		}
		return obj
	}
	if obj, ok := dict.Get("MediaBox"); ok {
		if rect, ok := rectFromObject(resolve(obj)); ok {
			out.mediaBox = &rect
		}
	}
	if obj, ok := dict.Get("CropBox"); ok {
		if rect, ok := rectFromObject(resolve(obj)); ok {
			out.cropBox = &rect
			out.hasCrop = true
		}
	}
	if obj, ok := dict.Get("Rotate"); ok {
		if value, ok := pdfcore.IsInteger(resolve(obj)); ok {
			rot := int(value)
			out.rotate = &rot
		}
	}
	if obj, ok := dict.Get("Resources"); ok {
		if ref, isRef := obj.(pdfcore.Ref); isRef {
			if res, ok := resolve(obj).(pdfcore.Dict); ok {
				copyRef := ref
				out.resources = res
				out.resourcesRef = &copyRef
			}
		} else if res, ok := obj.(pdfcore.Dict); ok {
			out.resources = res
			out.resourcesRef = nil
		}
	}
	return out
}

func defaultMediaBox() Rect {
	return Rect{X1: 0, Y1: 0, X2: 612, Y2: 792}
}

func rectFromObject(obj pdfcore.Object) (Rect, bool) {
	arr, ok := obj.(pdfcore.Array)
	if !ok || len(arr) != 4 {
		return Rect{}, false
	}
	values := [4]float64{}
	for i := 0; i < 4; i++ {
		value, ok := pdfcore.IsNumber(arr[i])
		if !ok {
			return Rect{}, false
		}
		values[i] = value
	}
	return Rect{X1: values[0], Y1: values[1], X2: values[2], Y2: values[3]}, true
}

func normalizeRotation(rotation int) int {
	rotation %= 360
	if rotation < 0 {
		rotation += 360
	}
	return rotation
}

// rebuildPageTree writes the current page list back into the page tree and
// materializes inherited attributes onto each page dictionary.
func (d *Document) rebuildPageTree() error {
	if d.catalog == nil {
		return ErrInvalidDocument
	}
	kids := make(pdfcore.Array, 0, len(d.pages))
	for _, page := range d.pages {
		if page.Dict == nil {
			return errors.New("pdfdoc: page has no dictionary")
		}
		page.Dict["Type"] = pdfcore.Name("Page")
		page.Dict["Parent"] = d.pagesRootRef
		page.Dict["MediaBox"] = page.MediaBox.Array()
		if page.HasCropBox {
			page.Dict["CropBox"] = page.CropBox.Array()
		} else {
			delete(page.Dict, "CropBox")
		}
		if page.Rotation != 0 {
			page.Dict["Rotate"] = pdfcore.Int(page.Rotation)
		} else {
			delete(page.Dict, "Rotate")
		}
		if page.ResourcesRef != nil {
			page.Dict["Resources"] = *page.ResourcesRef
		} else if page.Resources != nil {
			page.Dict["Resources"] = page.Resources
		} else {
			delete(page.Dict, "Resources")
		}
		d.file.SetObject(page.Ref.Num, page.Dict)
		kids = append(kids, page.Ref)
	}
	d.pagesRoot["Type"] = pdfcore.Name("Pages")
	d.pagesRoot["Kids"] = kids
	d.pagesRoot["Count"] = pdfcore.Int(len(d.pages))
	d.file.SetObject(d.pagesRootRef.Num, d.pagesRoot)
	d.catalog["Pages"] = d.pagesRootRef
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}

// SaveOptions controls document serialization.
type SaveOptions struct {
	Decrypt bool
	Encrypt *pdfcore.EncryptOptions
	Version string
}

// Bytes serializes the document.
func (d *Document) Bytes(opts SaveOptions) ([]byte, error) {
	if d.dirty || len(d.pages) > 0 {
		if err := d.rebuildPageTree(); err != nil {
			return nil, err
		}
	}
	writeOpts := pdfcore.WriteOptions{Version: opts.Version}
	switch {
	case opts.Encrypt != nil:
		writeOpts.Encrypt = opts.Encrypt
	case d.encryptOnSave != nil && !opts.Decrypt:
		writeOpts.Encrypt = d.encryptOnSave
	case d.decryptOnSave || opts.Decrypt:
		writeOpts.Decrypt = true
	}
	return d.file.Bytes(writeOpts)
}

// Save writes the document to path.
func (d *Document) Save(path string, opts SaveOptions) error {
	data, err := d.Bytes(opts)
	if err != nil {
		return err
	}
	return writeFile(path, data)
}

// pageRefs returns the current page references sorted by document order.
func (d *Document) pageRefs() []pdfcore.Ref {
	refs := make([]pdfcore.Ref, len(d.pages))
	for i, p := range d.pages {
		refs[i] = p.Ref
	}
	return refs
}

func (d *Document) refreshPages() error {
	d.pages = nil
	return d.loadPages()
}

// sortUniqueInts returns sorted unique one-based page numbers.
func sortUniqueInts(values []int) []int {
	seen := make(map[int]bool, len(values))
	out := make([]int, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	sort.Ints(out)
	return out
}
