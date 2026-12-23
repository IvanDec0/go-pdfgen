package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// AnnotationInfo is a read-only projection of a page annotation.
type AnnotationInfo struct {
	Page     int
	Type     string
	Rect     Rect
	Contents string
	Author   string
	Subject  string
	URI      string
}

// TextAnnotationOptions configures a text annotation.
type TextAnnotationOptions struct {
	Author  string
	Subject string
	Color   [3]float64
	Open    bool
}

// Annotations returns annotations for a page (one-based) or for every page
// when page is zero.
func (d *Document) Annotations(page int) ([]AnnotationInfo, error) {
	if page < 0 || page > len(d.pages) {
		return nil, fmt.Errorf("%w: page %d out of range", ErrInvalidPage, page)
	}
	var out []AnnotationInfo
	for i, p := range d.pages {
		if page != 0 && i+1 != page {
			continue
		}
		annots, err := d.pageAnnotations(p)
		if err != nil {
			return nil, err
		}
		for _, annotRef := range annots {
			info, err := d.annotationInfo(i+1, annotRef)
			if err != nil {
				continue
			}
			out = append(out, info)
		}
	}
	return out, nil
}

// AnnotationCount returns the total number of annotations in the document.
func (d *Document) AnnotationCount() int {
	count := 0
	for _, p := range d.pages {
		annots, _ := d.pageAnnotations(p)
		count += len(annots)
	}
	return count
}

func (d *Document) pageAnnotations(page *Page) ([]pdfcore.Ref, error) {
	obj, ok := page.Dict.Get("Annots")
	if !ok {
		return nil, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		return nil, nil
	}
	refs := make([]pdfcore.Ref, 0, len(arr))
	for _, item := range arr {
		if ref, ok := item.(pdfcore.Ref); ok {
			refs = append(refs, ref)
		}
	}
	return refs, nil
}

func (d *Document) annotationInfo(page int, ref pdfcore.Ref) (AnnotationInfo, error) {
	obj, err := d.file.GetObject(ref.Num)
	if err != nil {
		return AnnotationInfo{}, err
	}
	dict, ok := obj.(pdfcore.Dict)
	if !ok {
		return AnnotationInfo{}, errors.New("pdfdoc: annotation is not a dictionary")
	}
	info := AnnotationInfo{Page: page}
	info.Type, _ = dict.NameValue("Subtype")
	if rectObj, ok := dict.Get("Rect"); ok {
		if rect, ok := rectFromObject(rectObj); ok {
			info.Rect = rect
		}
	}
	info.Contents, _ = dict.TextValue("Contents")
	info.Author, _ = dict.TextValue("T")
	info.Subject, _ = dict.TextValue("Subj")
	if actionObj, ok := dict.Get("A"); ok {
		if resolved, err := d.file.Resolve(actionObj); err == nil {
			if action, ok := resolved.(pdfcore.Dict); ok {
				if uri, ok := action.TextValue("URI"); ok {
					info.URI = uri
				}
			}
		}
	}
	return info, nil
}

func (d *Document) addAnnotation(page *Page, annotRef pdfcore.Ref) error {
	var arr pdfcore.Array
	if obj, ok := page.Dict.Get("Annots"); ok {
		resolved, err := d.file.Resolve(obj)
		if err == nil {
			if existing, ok := resolved.(pdfcore.Array); ok {
				arr = existing
			}
		}
	}
	arr = append(arr, annotRef)
	page.Dict["Annots"] = arr
	d.file.SetObject(page.Ref.Num, page.Dict)
	d.dirty = true
	return nil
}

// AddTextAnnotation adds a sticky-note style text annotation with a generated
// appearance stream.
func (d *Document) AddTextAnnotation(pageNumber int, rect Rect, contents string, opts TextAnnotationOptions) error {
	page, err := d.Page(pageNumber)
	if err != nil {
		return err
	}
	color := opts.Color
	if color == [3]float64{} {
		color = [3]float64{1, 0.9, 0.2}
	}
	width := rect.Width()
	height := rect.Height()
	if width <= 0 {
		width = 20
	}
	if height <= 0 {
		height = 20
	}
	appearance := d.buildTextAppearance(width, height, contents, color)
	appearanceRef := d.file.AddObject(appearance)
	annot := pdfcore.Dict{
		"Type":     pdfcore.Name("Annot"),
		"Subtype":  pdfcore.Name("Text"),
		"Rect":     rect.Array(),
		"Contents": pdfcore.EncodeTextString(contents),
		"Name":     pdfcore.Name("Comment"),
		"F":        pdfcore.Int(4),
		"C":        pdfcore.Array{pdfcore.Real(color[0]), pdfcore.Real(color[1]), pdfcore.Real(color[2])},
		"AP":       pdfcore.Dict{"N": appearanceRef},
		"P":        page.Ref,
	}
	if opts.Author != "" {
		annot["T"] = pdfcore.EncodeTextString(opts.Author)
	}
	if opts.Subject != "" {
		annot["Subj"] = pdfcore.EncodeTextString(opts.Subject)
	}
	if opts.Open {
		annot["Open"] = pdfcore.Bool(true)
	}
	annotRef := d.file.AddObject(annot)
	return d.addAnnotation(page, annotRef)
}

// AddLinkAnnotation adds a URI link annotation over rect.
func (d *Document) AddLinkAnnotation(pageNumber int, rect Rect, uri string) error {
	page, err := d.Page(pageNumber)
	if err != nil {
		return err
	}
	if strings.TrimSpace(uri) == "" {
		return errors.New("pdfdoc: link URI is required")
	}
	annot := pdfcore.Dict{
		"Type":    pdfcore.Name("Annot"),
		"Subtype": pdfcore.Name("Link"),
		"Rect":    rect.Array(),
		"Border":  pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(0)},
		"A": pdfcore.Dict{
			"S":   pdfcore.Name("URI"),
			"URI": pdfcore.EncodeTextString(uri),
		},
		"P": page.Ref,
	}
	annotRef := d.file.AddObject(annot)
	return d.addAnnotation(page, annotRef)
}

// RemoveAnnotations deletes every annotation from a page.
func (d *Document) RemoveAnnotations(pageNumber int) error {
	page, err := d.Page(pageNumber)
	if err != nil {
		return err
	}
	delete(page.Dict, "Annots")
	d.file.SetObject(page.Ref.Num, page.Dict)
	d.dirty = true
	return nil
}

// FlattenAnnotations draws each annotation appearance into page content and
// removes all annotation dictionaries.
func (d *Document) FlattenAnnotations() error {
	for _, page := range d.pages {
		annots, err := d.pageAnnotations(page)
		if err != nil {
			return err
		}
		for _, ref := range annots {
			obj, err := d.file.GetObject(ref.Num)
			if err != nil {
				continue
			}
			annot, ok := obj.(pdfcore.Dict)
			if !ok {
				continue
			}
			if err := d.flattenOneAnnotation(page, annot); err != nil {
				return err
			}
		}
		if _, ok := page.Dict.Get("Annots"); ok {
			delete(page.Dict, "Annots")
			d.file.SetObject(page.Ref.Num, page.Dict)
		}
	}
	d.dirty = true
	return nil
}

func (d *Document) flattenOneAnnotation(page *Page, annot pdfcore.Dict) error {
	rect := Rect{X1: 0, Y1: 0, X2: 20, Y2: 20}
	if rectObj, ok := annot.Get("Rect"); ok {
		if parsed, ok := rectFromObject(rectObj); ok {
			rect = parsed
		}
	}
	subtype, _ := annot.NameValue("Subtype")
	// Link annotations have no visible appearance; dropping them is the
	// intended flatten behavior.
	if subtype == "Link" {
		return nil
	}
	if appearance, ok := d.annotationAppearance(annot); ok {
		return d.drawFormAtRect(page, appearance, rect)
	}
	contents, _ := annot.TextValue("Contents")
	if contents == "" {
		return nil
	}
	fontName, err := d.addTextFont(page, "Helvetica")
	if err != nil {
		return err
	}
	fontSize := rect.Height() * 0.6
	if fontSize < 6 {
		fontSize = 6
	}
	if fontSize > 24 {
		fontSize = 24
	}
	content := fmt.Sprintf("q 0.9 0.9 0.9 rg %s %s %s %s re f Q\nBT /%s %s Tf %s %s Td %s Tj ET\n",
		pdfcore.FormatReal(rect.X1), pdfcore.FormatReal(rect.Y1),
		pdfcore.FormatReal(rect.Width()), pdfcore.FormatReal(rect.Height()),
		fontName, pdfcore.FormatReal(fontSize),
		pdfcore.FormatReal(rect.X1+2), pdfcore.FormatReal(rect.Y1+2),
		pdfLiteralString(contents))
	return d.appendContent(page, []byte(content), true)
}

func (d *Document) annotationAppearance(annot pdfcore.Dict) (*pdfcore.Stream, bool) {
	apObj, ok := annot.Get("AP")
	if !ok {
		return nil, false
	}
	resolvedAP, err := d.file.Resolve(apObj)
	if err != nil {
		return nil, false
	}
	ap, ok := resolvedAP.(pdfcore.Dict)
	if !ok {
		return nil, false
	}
	normalObj, ok := ap.Get("N")
	if !ok {
		return nil, false
	}
	resolvedNormal, err := d.file.Resolve(normalObj)
	if err != nil {
		return nil, false
	}
	switch value := resolvedNormal.(type) {
	case *pdfcore.Stream:
		return value, true
	case pdfcore.Dict:
		state, _ := annot.NameValue("AS")
		if state == "" {
			for key := range value {
				state = key
				break
			}
		}
		if stateObj, ok := value.Get(state); ok {
			if resolved, err := d.file.Resolve(stateObj); err == nil {
				if stream, ok := resolved.(*pdfcore.Stream); ok {
					return stream, true
				}
			}
		}
	}
	return nil, false
}

func (d *Document) drawFormAtRect(page *Page, stream *pdfcore.Stream, rect Rect) error {
	bbox := rect
	if bboxObj, ok := stream.Dict.Get("BBox"); ok {
		if parsed, ok := rectFromObject(bboxObj); ok && parsed.Width() > 0 && parsed.Height() > 0 {
			bbox = parsed
		}
	}
	if bbox.Width() <= 0 || bbox.Height() <= 0 || rect.Width() <= 0 || rect.Height() <= 0 {
		return nil
	}
	formDict := stream.Dict.Clone()
	formDict["Type"] = pdfcore.Name("XObject")
	formDict["Subtype"] = pdfcore.Name("Form")
	formDict["BBox"] = bbox.Array()
	delete(formDict, "Length")
	formRef := d.file.AddObject(&pdfcore.Stream{Dict: formDict, Data: append([]byte(nil), stream.Data...)})
	name, err := d.addXObject(page, formRef, "Annot")
	if err != nil {
		return err
	}
	sx := rect.Width() / bbox.Width()
	sy := rect.Height() / bbox.Height()
	tx := rect.X1 - bbox.X1*sx
	ty := rect.Y1 - bbox.Y1*sy
	content := fmt.Sprintf("q %s 0 0 %s %s %s cm /%s Do Q\n",
		pdfcore.FormatReal(sx), pdfcore.FormatReal(sy),
		pdfcore.FormatReal(tx), pdfcore.FormatReal(ty), name)
	return d.appendContent(page, []byte(content), true)
}

func (d *Document) buildTextAppearance(width, height float64, contents string, color [3]float64) *pdfcore.Stream {
	// Sticky-note icon: colored square, folded corner and three text lines.
	// The annotation /Contents carries the full note; drawing the text inside
	// the small icon clips it and looks broken.
	lineColor := pdfcore.FormatReal(color[0]*0.55 + 0.05)
	var b strings.Builder
	b.WriteString(fmt.Sprintf("q %s %s %s rg 0 0 %s %s re f\n",
		pdfcore.FormatReal(color[0]), pdfcore.FormatReal(color[1]), pdfcore.FormatReal(color[2]),
		pdfcore.FormatReal(width), pdfcore.FormatReal(height)))
	b.WriteString(fmt.Sprintf("0 0 0 RG 0.8 w 0.4 0.4 %s %s re S\n",
		pdfcore.FormatReal(width-0.8), pdfcore.FormatReal(height-0.8)))
	// Folded corner.
	fold := math.Min(width, height) * 0.28
	b.WriteString(fmt.Sprintf("0.95 0.95 0.9 rg %s %s m %s %s l %s %s l h f\n",
		pdfcore.FormatReal(width-fold), pdfcore.FormatReal(height),
		pdfcore.FormatReal(width), pdfcore.FormatReal(height-fold),
		pdfcore.FormatReal(width), pdfcore.FormatReal(height)))
	// Three short text lines.
	b.WriteString(fmt.Sprintf("%s %s %s RG 1.2 w 1 1 1 m 1 1 l\n", lineColor, lineColor, lineColor))
	for i := 0; i < 3; i++ {
		y := height - fold - 4 - float64(i)*math.Max(4, (height-fold-6)/4)
		if y < 3 {
			break
		}
		endX := width - 5
		if i == 2 {
			endX = width * 0.62
		}
		b.WriteString(fmt.Sprintf("%s %s m %s %s l S\n",
			pdfcore.FormatReal(4), pdfcore.FormatReal(y), pdfcore.FormatReal(endX), pdfcore.FormatReal(y)))
	}
	b.WriteString("Q\n")
	_ = contents
	stream := &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":    pdfcore.Name("XObject"),
			"Subtype": pdfcore.Name("Form"),
			"BBox":    pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(width), pdfcore.Real(height)},
			"Filter":  pdfcore.Name("FlateDecode"),
		},
		Data: deflate([]byte(b.String())),
	}
	return stream
}
