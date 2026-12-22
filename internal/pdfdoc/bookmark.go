package pdfdoc

import (
	"errors"
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Bookmark is an outline entry. Children are nested under the entry.
type Bookmark struct {
	Title    string
	Page     int
	Y        float64
	Level    int
	Open     bool
	Children []Bookmark
}

// Bookmarks returns the document outline tree. An empty document outline
// returns an empty slice.
func (d *Document) Bookmarks() ([]Bookmark, error) {
	outlinesObj, ok := d.catalog.Get("Outlines")
	if !ok {
		return nil, nil
	}
	resolved, err := d.file.Resolve(outlinesObj)
	if err != nil {
		return nil, err
	}
	root, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, nil
	}
	pageByRef := make(map[int]int, len(d.pages))
	for i, page := range d.pages {
		pageByRef[page.Ref.Num] = i + 1
	}
	visited := make(map[int]bool)
	return d.readOutlineSiblings(root, "First", pageByRef, 0, visited)
}

func (d *Document) readOutlineSiblings(parent pdfcore.Dict, firstKey string, pageByRef map[int]int, level int, visited map[int]bool) ([]Bookmark, error) {
	firstObj, ok := parent.Get(firstKey)
	if !ok {
		return nil, nil
	}
	firstRef, isRef := firstObj.(pdfcore.Ref)
	if !isRef {
		return nil, nil
	}
	var result []Bookmark
	current := firstRef
	for current.Num != 0 {
		if visited[current.Num] {
			return result, nil
		}
		visited[current.Num] = true
		obj, err := d.file.GetObject(current.Num)
		if err != nil {
			return nil, err
		}
		item, ok := obj.(pdfcore.Dict)
		if !ok {
			break
		}
		title, _ := item.TextValue("Title")
		bookmark := Bookmark{Title: title, Level: level, Open: true}
		if count, ok := item.IntValue("Count"); ok {
			bookmark.Open = count >= 0
		}
		if page, y := d.resolveOutlineDestination(item, pageByRef); page > 0 {
			bookmark.Page = page
			bookmark.Y = y
		}
		children, err := d.readOutlineSiblings(item, "First", pageByRef, level+1, visited)
		if err != nil {
			return nil, err
		}
		bookmark.Children = children
		result = append(result, bookmark)
		nextObj, ok := item.Get("Next")
		if !ok {
			break
		}
		nextRef, ok := nextObj.(pdfcore.Ref)
		if !ok {
			break
		}
		current = nextRef
	}
	return result, nil
}

func (d *Document) resolveOutlineDestination(item pdfcore.Dict, pageByRef map[int]int) (int, float64) {
	destObj, ok := item.Get("Dest")
	if !ok {
		if actionObj, hasAction := item.Get("A"); hasAction {
			resolved, err := d.file.Resolve(actionObj)
			if err == nil {
				if action, ok := resolved.(pdfcore.Dict); ok {
					if subtype, _ := action.NameValue("S"); subtype == "GoTo" {
						destObj, ok = action.Get("D")
						if !ok {
							return 0, 0
						}
					}
				}
			}
		}
		if destObj == nil {
			return 0, 0
		}
	}
	resolved, err := d.file.Resolve(destObj)
	if err != nil {
		return 0, 0
	}
	switch value := resolved.(type) {
	case pdfcore.Array:
		return d.pageFromDestArray(value, pageByRef)
	case pdfcore.Name:
		return d.resolveNamedDestination(string(value), pageByRef)
	case pdfcore.String:
		return d.resolveNamedDestination(pdfcore.DecodeTextString(value.Value), pageByRef)
	}
	return 0, 0
}

func (d *Document) pageFromDestArray(array pdfcore.Array, pageByRef map[int]int) (int, float64) {
	if len(array) == 0 {
		return 0, 0
	}
	if ref, ok := array[0].(pdfcore.Ref); ok {
		page := pageByRef[ref.Num]
		y := 0.0
		if len(array) >= 3 {
			if value, ok := pdfcore.IsNumber(array[2]); ok {
				y = value
			}
		}
		return page, y
	}
	if pageNum, ok := pdfcore.IsInteger(array[0]); ok {
		return int(pageNum), 0
	}
	return 0, 0
}

func (d *Document) resolveNamedDestination(name string, pageByRef map[int]int) (int, float64) {
	// Catalog /Dests dictionary.
	if destsObj, ok := d.catalog.Get("Dests"); ok {
		if resolved, err := d.file.Resolve(destsObj); err == nil {
			if dests, ok := resolved.(pdfcore.Dict); ok {
				if value, ok := dests.Get(name); ok {
					if resolvedValue, err := d.file.Resolve(value); err == nil {
						if array, ok := resolvedValue.(pdfcore.Array); ok {
							return d.pageFromDestArray(array, pageByRef)
						}
					}
				}
			}
		}
	}
	// Catalog /Names /Dests name tree.
	namesObj, ok := d.catalog.Get("Names")
	if !ok {
		return 0, 0
	}
	resolvedNames, err := d.file.Resolve(namesObj)
	if err != nil {
		return 0, 0
	}
	names, ok := resolvedNames.(pdfcore.Dict)
	if !ok {
		return 0, 0
	}
	destsObj, ok := names.Get("Dests")
	if !ok {
		return 0, 0
	}
	value, ok := d.lookupNameTree(destsObj, name, 0)
	if !ok {
		return 0, 0
	}
	if resolvedValue, err := d.file.Resolve(value); err == nil {
		switch v := resolvedValue.(type) {
		case pdfcore.Array:
			return d.pageFromDestArray(v, pageByRef)
		case pdfcore.Dict:
			if dest, ok := v.Get("D"); ok {
				if resolvedDest, err := d.file.Resolve(dest); err == nil {
					if array, ok := resolvedDest.(pdfcore.Array); ok {
						return d.pageFromDestArray(array, pageByRef)
					}
				}
			}
		}
	}
	return 0, 0
}

func (d *Document) lookupNameTree(nodeObj pdfcore.Object, name string, depth int) (pdfcore.Object, bool) {
	if depth > 32 {
		return nil, false
	}
	resolved, err := d.file.Resolve(nodeObj)
	if err != nil {
		return nil, false
	}
	node, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, false
	}
	if names, ok := node.ArrayValue("Names"); ok {
		for i := 0; i+1 < len(names); i += 2 {
			key, ok := names[i].(pdfcore.String)
			if ok && pdfcore.DecodeTextString(key.Value) == name {
				return names[i+1], true
			}
		}
	}
	if kids, ok := node.ArrayValue("Kids"); ok {
		for _, kid := range kids {
			if value, ok := d.lookupNameTree(kid, name, depth+1); ok {
				return value, true
			}
		}
	}
	return nil, false
}

// FlatBookmarks returns the outline as a flat slice with Level set.
func (d *Document) FlatBookmarks() ([]Bookmark, error) {
	tree, err := d.Bookmarks()
	if err != nil {
		return nil, err
	}
	var out []Bookmark
	var walk func(items []Bookmark, level int)
	walk = func(items []Bookmark, level int) {
		for _, item := range items {
			item.Level = level
			children := item.Children
			item.Children = nil
			out = append(out, item)
			walk(children, level+1)
		}
	}
	walk(tree, 0)
	return out, nil
}

// SetBookmarks replaces the document outline.
func (d *Document) SetBookmarks(bookmarks []Bookmark) error {
	// Drop the old outline reference first; unreferenced objects are removed by
	// Optimize or simply left for the garbage collector.
	delete(d.catalog, "Outlines")
	if len(bookmarks) == 0 {
		d.file.SetObject(d.catalogRef.Num, d.catalog)
		d.dirty = true
		return nil
	}
	pageRef := func(number int) (pdfcore.Ref, error) {
		if number < 1 || number > len(d.pages) {
			return pdfcore.Ref{}, fmt.Errorf("%w: bookmark page %d out of range", ErrInvalidPage, number)
		}
		return d.pages[number-1].Ref, nil
	}
	outlinesRef := d.file.Reserve()
	b := &outlineBuilder{doc: d, pageRef: pageRef}
	first, last, count, err := b.buildSiblings(outlinesRef, bookmarks)
	if err != nil {
		return err
	}
	outlines := pdfcore.Dict{
		"Type": pdfcore.Name("Outlines"),
	}
	if first.Num != 0 {
		outlines["First"] = first
		outlines["Last"] = last
		outlines["Count"] = pdfcore.Int(count)
	}
	d.file.SetObject(outlinesRef.Num, outlines)
	d.catalog["Outlines"] = outlinesRef
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}

type outlineBuilder struct {
	doc     *Document
	pageRef func(int) (pdfcore.Ref, error)
}

func (b *outlineBuilder) buildSiblings(parent pdfcore.Ref, items []Bookmark) (pdfcore.Ref, pdfcore.Ref, int, error) {
	if len(items) == 0 {
		return pdfcore.Ref{}, pdfcore.Ref{}, 0, nil
	}
	refs := make([]pdfcore.Ref, len(items))
	dicts := make([]pdfcore.Dict, len(items))
	for i := range items {
		refs[i] = b.doc.file.Reserve()
		dicts[i] = pdfcore.Dict{
			"Title":  pdfcore.EncodeTextString(items[i].Title),
			"Parent": parent,
		}
	}
	total := 0
	for i, item := range items {
		dict := dicts[i]
		if i > 0 {
			dict["Prev"] = refs[i-1]
		}
		if i+1 < len(items) {
			dict["Next"] = refs[i+1]
		}
		if item.Page > 0 {
			ref, err := b.pageRef(item.Page)
			if err != nil {
				return pdfcore.Ref{}, pdfcore.Ref{}, 0, err
			}
			dest := pdfcore.Array{ref, pdfcore.Name("XYZ"), pdfcore.Null{}, pdfcore.Real(item.Y), pdfcore.Null{}}
			dict["Dest"] = dest
		}
		childCount := 0
		if len(item.Children) > 0 {
			first, last, count, err := b.buildSiblings(refs[i], item.Children)
			if err != nil {
				return pdfcore.Ref{}, pdfcore.Ref{}, 0, err
			}
			dict["First"] = first
			dict["Last"] = last
			childCount = count
			if item.Open {
				dict["Count"] = pdfcore.Int(childCount)
			} else {
				dict["Count"] = pdfcore.Int(-childCount)
			}
		}
		b.doc.file.SetObject(refs[i].Num, dict)
		total += 1 + childCount
	}
	return refs[0], refs[len(refs)-1], total, nil
}

// AddBookmark appends a top-level bookmark pointing at a page.
func (d *Document) AddBookmark(title string, page int) error {
	if page < 1 || page > len(d.pages) {
		return fmt.Errorf("%w: bookmark page %d out of range", ErrInvalidPage, page)
	}
	existing, err := d.Bookmarks()
	if err != nil {
		return err
	}
	existing = append(existing, Bookmark{Title: title, Page: page, Open: true})
	return d.SetBookmarks(existing)
}

// ErrNoBookmark reports an outline operation on a missing bookmark.
var ErrNoBookmark = errors.New("pdfdoc: bookmark not found")
