package pdfdoc

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// pageContent returns the decoded content stream bytes of a page.
func (d *Document) pageContent(page *Page) ([]byte, error) {
	obj, ok := page.Dict.Get("Contents")
	if !ok {
		return nil, nil
	}
	return d.contentBytes(obj)
}

func (d *Document) contentBytes(obj pdfcore.Object) ([]byte, error) {
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	switch value := resolved.(type) {
	case *pdfcore.Stream:
		return d.file.DecodeStream(value)
	case pdfcore.Array:
		var out bytes.Buffer
		for _, item := range value {
			part, err := d.contentBytes(item)
			if err != nil {
				return nil, err
			}
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.Write(part)
		}
		return out.Bytes(), nil
	}
	return nil, nil
}

// appendContent adds a content stream to a page. When onTop is false the new
// stream is prepended (useful for backgrounds).
func (d *Document) appendContent(page *Page, content []byte, onTop bool) error {
	if len(content) == 0 {
		return nil
	}
	stream := &pdfcore.Stream{
		Dict: pdfcore.Dict{"Filter": pdfcore.Name("FlateDecode")},
		Data: deflate(content),
	}
	newRef := d.file.AddObject(stream)

	var refs pdfcore.Array
	if existing, ok := page.Dict.Get("Contents"); ok {
		// Normalize existing content into an array of indirect references.
		resolved, err := d.file.Resolve(existing)
		if err == nil {
			switch value := resolved.(type) {
			case *pdfcore.Stream:
				if ref, isRef := existing.(pdfcore.Ref); isRef {
					refs = append(refs, ref)
				} else {
					existingRef := d.file.AddObject(value)
					refs = append(refs, existingRef)
				}
			case pdfcore.Array:
				for _, item := range value {
					if ref, isRef := item.(pdfcore.Ref); isRef {
						refs = append(refs, ref)
						continue
					}
					if streamItem, ok := item.(*pdfcore.Stream); ok {
						refs = append(refs, d.file.AddObject(streamItem))
					}
				}
			}
		}
	}
	if onTop {
		refs = append(refs, newRef)
	} else {
		refs = append(pdfcore.Array{newRef}, refs...)
	}
	if len(refs) == 1 {
		page.Dict["Contents"] = refs[0]
	} else {
		page.Dict["Contents"] = refs
	}
	d.file.SetObject(page.Ref.Num, page.Dict)
	d.dirty = true
	return nil
}

// ensureResources returns a mutable Resources dictionary for a page.
func (d *Document) ensureResources(page *Page) (pdfcore.Dict, error) {
	if !page.resourcesOwned {
		if page.ResourcesRef != nil {
			resolved, err := d.file.Resolve(*page.ResourcesRef)
			if err != nil {
				return nil, err
			}
			if dict, ok := resolved.(pdfcore.Dict); ok {
				page.Resources = dict.Clone()
			}
		} else if page.Resources != nil {
			page.Resources = page.Resources.Clone()
		}
		page.ResourcesRef = nil
		page.resourcesOwned = true
	}
	if page.Resources == nil {
		page.Resources = make(pdfcore.Dict)
	}
	page.Dict["Resources"] = page.Resources
	d.file.SetObject(page.Ref.Num, page.Dict)
	return page.Resources, nil
}

func (d *Document) ensureResourceSubdict(page *Page, key string) (pdfcore.Dict, error) {
	resources, err := d.ensureResources(page)
	if err != nil {
		return nil, err
	}
	obj, ok := resources.Get(key)
	if !ok {
		sub := make(pdfcore.Dict)
		resources[key] = sub
		return sub, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	if dict, ok := resolved.(pdfcore.Dict); ok {
		cloned := dict.Clone()
		resources[key] = cloned
		return cloned, nil
	}
	sub := make(pdfcore.Dict)
	resources[key] = sub
	return sub, nil
}

func uniqueResourceName(dict pdfcore.Dict, prefix string) string {
	for i := 1; ; i++ {
		name := fmt.Sprintf("%s%d", prefix, i)
		if _, exists := dict[name]; !exists {
			return name
		}
	}
}

// addTextFont returns a resource name for a standard Type1 font on the page.
func (d *Document) addTextFont(page *Page, baseFont string) (string, error) {
	if baseFont == "" {
		baseFont = "Helvetica"
	}
	fonts, err := d.ensureResourceSubdict(page, "Font")
	if err != nil {
		return "", err
	}
	for name, obj := range fonts {
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			continue
		}
		if dict, ok := resolved.(pdfcore.Dict); ok {
			if existing, _ := dict.NameValue("BaseFont"); existing == baseFont {
				return name, nil
			}
		}
	}
	fontDict := pdfcore.Dict{
		"Type":     pdfcore.Name("Font"),
		"Subtype":  pdfcore.Name("Type1"),
		"BaseFont": pdfcore.Name(baseFont),
		"Encoding": pdfcore.Name("WinAnsiEncoding"),
	}
	ref := d.file.AddObject(fontDict)
	name := uniqueResourceName(fonts, "F")
	fonts[name] = ref
	return name, nil
}

func (d *Document) addExtGState(page *Page, alpha float64) (string, error) {
	states, err := d.ensureResourceSubdict(page, "ExtGState")
	if err != nil {
		return "", err
	}
	state := pdfcore.Dict{
		"Type": pdfcore.Name("ExtGState"),
		"ca":   pdfcore.Real(alpha),
		"CA":   pdfcore.Real(alpha),
	}
	ref := d.file.AddObject(state)
	name := uniqueResourceName(states, "GS")
	states[name] = ref
	return name, nil
}

func (d *Document) addXObject(page *Page, streamRef pdfcore.Ref, prefix string) (string, error) {
	xobjects, err := d.ensureResourceSubdict(page, "XObject")
	if err != nil {
		return "", err
	}
	name := uniqueResourceName(xobjects, prefix)
	xobjects[name] = streamRef
	return name, nil
}

// pdfLiteralString formats a Go string as a PDF literal string.
func pdfLiteralString(value string) string {
	var b strings.Builder
	b.WriteByte('(')
	for i := 0; i < len(value); i++ {
		c := value[i]
		switch c {
		case '(', ')', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// pageIndex returns the one-based index of a page reference.
func (d *Document) pageIndex(ref pdfcore.Ref) int {
	for i, page := range d.pages {
		if page.Ref.Num == ref.Num {
			return i + 1
		}
	}
	return 0
}

var errPageNotFound = errors.New("pdfdoc: page not found")
