package pdfdoc

import (
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// PageDimensions is a width/height pair in points.
type PageDimensions struct {
	Width  float64
	Height float64
}

// DocumentInfo summarizes the document for inspection tools.
type DocumentInfo struct {
	Version       string
	PageCount     int
	PageDims      []PageDimensions
	Title         string
	Author        string
	Subject       string
	Keywords      string
	Creator       string
	Producer      string
	CreationDate  string
	ModDate       string
	Encrypted     bool
	Permissions   pdfcore.Permissions
	BookmarkCount int
	FormFields    int
	Attachments   int
	Tagged        bool
	Language      string
}

// Info returns a summary of the document metadata and structure.
func (d *Document) Info() (DocumentInfo, error) {
	meta, err := d.Metadata()
	if err != nil {
		return DocumentInfo{}, err
	}
	info := DocumentInfo{
		Version:      d.Version(),
		PageCount:    d.PageCount(),
		Title:        meta.Title,
		Author:       meta.Author,
		Subject:      meta.Subject,
		Keywords:     meta.Keywords,
		Creator:      meta.Creator,
		Producer:     meta.Producer,
		CreationDate: meta.CreationDate,
		ModDate:      meta.ModDate,
		Encrypted:    d.Encrypted(),
		Permissions:  d.Permissions(),
	}
	for _, p := range d.pages {
		info.PageDims = append(info.PageDims, PageDimensions{Width: p.PageWidth(), Height: p.PageHeight()})
	}
	if bookmarks, err := d.FlatBookmarks(); err == nil {
		info.BookmarkCount = len(bookmarks)
	}
	if fields, err := d.FormFields(); err == nil {
		info.FormFields = len(fields)
	}
	if attachments, err := d.Attachments(); err == nil {
		info.Attachments = len(attachments)
	}
	info.Tagged = d.Tagged()
	if lang, ok := d.Language(); ok {
		info.Language = lang
	}
	return info, nil
}

// Language returns the catalog language tag.
func (d *Document) Language() (string, bool) {
	value, ok := d.catalog.TextValue("Lang")
	if !ok {
		return "", false
	}
	return value, value != ""
}

// HasStructTreeRoot reports whether the catalog has a structure tree root.
func (d *Document) HasStructTreeRoot() bool {
	_, ok := d.catalog.Get("StructTreeRoot")
	return ok
}

// Marked reports whether MarkInfo/Marked is true.
func (d *Document) Marked() bool {
	markObj, ok := d.catalog.Get("MarkInfo")
	if !ok {
		return false
	}
	resolved, err := d.file.Resolve(markObj)
	if err != nil {
		return false
	}
	markInfo, ok := resolved.(pdfcore.Dict)
	if !ok {
		return false
	}
	marked, _ := markInfo.BoolValue("Marked")
	return marked
}

// Tagged reports whether the document declares tagged content.
func (d *Document) Tagged() bool {
	return d.HasStructTreeRoot() || d.Marked()
}

// OutputIntent is a catalog output intent entry.
type OutputIntent struct {
	Subtype                   string
	OutputConditionIdentifier string
	Info                      string
	RegistryName              string
	HasDestProfile            bool
}

// OutputIntents returns the catalog output intents.
func (d *Document) OutputIntents() []OutputIntent {
	obj, ok := d.catalog.Get("OutputIntents")
	if !ok {
		return nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		return nil
	}
	var out []OutputIntent
	for _, item := range arr {
		resolvedItem, err := d.file.Resolve(item)
		if err != nil {
			continue
		}
		dict, ok := resolvedItem.(pdfcore.Dict)
		if !ok {
			continue
		}
		intent := OutputIntent{}
		intent.Subtype, _ = dict.NameValue("S")
		intent.OutputConditionIdentifier, _ = dict.TextValue("OutputConditionIdentifier")
		intent.Info, _ = dict.TextValue("Info")
		intent.RegistryName, _ = dict.TextValue("RegistryName")
		_, intent.HasDestProfile = dict.Get("DestOutputProfile")
		out = append(out, intent)
	}
	return out
}

// FontInfo describes a font resource found in the document.
type FontInfo struct {
	Name     string
	Subtype  string
	BaseFont string
	Embedded bool
}

// Fonts returns the unique fonts referenced by page resources, including
// resources nested inside Form XObjects.
func (d *Document) Fonts() []FontInfo {
	seen := make(map[int]bool)
	var out []FontInfo
	visitedResources := make(map[int]bool)
	for _, page := range d.pages {
		if page.Resources != nil {
			d.collectFonts(page.Resources, seen, visitedResources, &out, 0)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].BaseFont != out[j].BaseFont {
			return out[i].BaseFont < out[j].BaseFont
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (d *Document) collectFonts(resources pdfcore.Dict, seen map[int]bool, visitedResources map[int]bool, out *[]FontInfo, depth int) {
	if resources == nil || depth > 16 {
		return
	}
	if fontObj, ok := resources.Get("Font"); ok {
		if resolved, err := d.file.Resolve(fontObj); err == nil {
			if fonts, ok := resolved.(pdfcore.Dict); ok {
				for name, fontEntry := range fonts {
					refNum := 0
					if ref, ok := fontEntry.(pdfcore.Ref); ok {
						refNum = ref.Num
						if seen[refNum] {
							continue
						}
						seen[refNum] = true
					}
					resolvedFont, err := d.file.Resolve(fontEntry)
					if err != nil {
						continue
					}
					fontDict, ok := resolvedFont.(pdfcore.Dict)
					if !ok {
						continue
					}
					info := FontInfo{Name: name}
					info.Subtype, _ = fontDict.NameValue("Subtype")
					info.BaseFont, _ = fontDict.NameValue("BaseFont")
					if info.BaseFont == "" {
						info.BaseFont, _ = fontDict.TextValue("BaseFont")
					}
					info.Embedded = d.fontEmbedded(fontDict)
					*out = append(*out, info)
				}
			}
		}
	}
	if xobjObj, ok := resources.Get("XObject"); ok {
		if resolved, err := d.file.Resolve(xobjObj); err == nil {
			if xobjects, ok := resolved.(pdfcore.Dict); ok {
				for _, entry := range xobjects {
					if ref, ok := entry.(pdfcore.Ref); ok {
						if visitedResources[ref.Num] {
							continue
						}
						visitedResources[ref.Num] = true
					}
					resolvedEntry, err := d.file.Resolve(entry)
					if err != nil {
						continue
					}
					stream, ok := resolvedEntry.(*pdfcore.Stream)
					if !ok {
						continue
					}
					if subtype, _ := stream.Dict.NameValue("Subtype"); subtype != "Form" {
						continue
					}
					if formResObj, ok := stream.Dict.Get("Resources"); ok {
						if resolvedRes, err := d.file.Resolve(formResObj); err == nil {
							if formRes, ok := resolvedRes.(pdfcore.Dict); ok {
								d.collectFonts(formRes, seen, visitedResources, out, depth+1)
							}
						}
					}
				}
			}
		}
	}
}

func (d *Document) fontEmbedded(font pdfcore.Dict) bool {
	subtype, _ := font.NameValue("Subtype")
	if subtype == "Type3" {
		return true
	}
	if d.fontDescriptorEmbedded(font) {
		return true
	}
	if subtype == "Type0" {
		if descendants, ok := font.ArrayValue("DescendantFonts"); ok && len(descendants) > 0 {
			if resolved, err := d.file.Resolve(descendants[0]); err == nil {
				if descendant, ok := resolved.(pdfcore.Dict); ok {
					return d.fontDescriptorEmbedded(descendant)
				}
			}
		}
	}
	return false
}

func (d *Document) fontDescriptorEmbedded(font pdfcore.Dict) bool {
	descObj, ok := font.Get("FontDescriptor")
	if !ok {
		return false
	}
	resolved, err := d.file.Resolve(descObj)
	if err != nil {
		return false
	}
	descriptor, ok := resolved.(pdfcore.Dict)
	if !ok {
		return false
	}
	for _, key := range []string{"FontFile", "FontFile2", "FontFile3"} {
		if _, ok := descriptor.Get(key); ok {
			return true
		}
	}
	return false
}

// FigureInfo describes a Figure structure element for accessibility checks.
type FigureInfo struct {
	Alt    string
	HasAlt bool
	Page   int
}

// StructureFigures returns all Figure elements in the structure tree.
func (d *Document) StructureFigures() []FigureInfo {
	rootObj, ok := d.catalog.Get("StructTreeRoot")
	if !ok {
		return nil
	}
	var out []FigureInfo
	visited := make(map[int]bool)
	d.walkStructElement(rootObj, visited, &out, 0)
	return out
}

func (d *Document) walkStructElement(obj pdfcore.Object, visited map[int]bool, out *[]FigureInfo, depth int) {
	if depth > 128 {
		return
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		if visited[ref.Num] {
			return
		}
		visited[ref.Num] = true
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return
	}
	switch value := resolved.(type) {
	case pdfcore.Array:
		for _, item := range value {
			d.walkStructElement(item, visited, out, depth+1)
		}
	case pdfcore.Dict:
		elementType, _ := value.NameValue("S")
		if elementType == "Figure" {
			alt, hasAlt := value.TextValue("Alt")
			figure := FigureInfo{Alt: alt, HasAlt: hasAlt && alt != ""}
			if p, ok := value.RefValue("Pg"); ok {
				figure.Page = d.pageIndex(p)
			}
			*out = append(*out, figure)
		}
		if kids, ok := value.Get("K"); ok {
			d.walkStructElement(kids, visited, out, depth+1)
		}
	}
}
