package pdfdoc

import (
	"errors"
	"fmt"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Page label numbering styles from the PDF PageLabels number tree.
const (
	// PageLabelStyleDecimal uses decimal arabic numerals (1, 2, 3, ...).
	PageLabelStyleDecimal = "D"
	// PageLabelStyleRomanUpper uses uppercase roman numerals (I, II, III, ...).
	PageLabelStyleRomanUpper = "R"
	// PageLabelStyleRomanLower uses lowercase roman numerals (i, ii, iii, ...).
	PageLabelStyleRomanLower = "r"
	// PageLabelStyleAlphaUpper uses uppercase letters (A, B, C, ...).
	PageLabelStyleAlphaUpper = "A"
	// PageLabelStyleAlphaLower uses lowercase letters (a, b, c, ...).
	PageLabelStyleAlphaLower = "a"
)

// ErrInvalidPageLabel reports an invalid page label range or number tree.
var ErrInvalidPageLabel = errors.New("pdfdoc: invalid page label")

const (
	maxPageLabelTreeDepth   = 32
	maxPageLabelTreeNodes   = 4096
	maxPageLabelTreeEntries = 100_000
)

// PageLabelRange describes the printable labels for a consecutive run of
// pages, starting at StartPage (zero-based physical page index) and ending
// immediately before the next range or at the last page of the document.
//
// Style is one of PageLabelStyleDecimal ("D"), PageLabelStyleRomanUpper
// ("R"), PageLabelStyleRomanLower ("r"), PageLabelStyleAlphaUpper ("A"),
// PageLabelStyleAlphaLower ("a"), or "" to render only Prefix without a
// numeric portion. Prefix is prepended to every label. StartNumber is the
// first number in the range (1-based); zero defaults to 1 and is ignored when
// Style is empty.
type PageLabelRange struct {
	StartPage   int
	Style       string
	Prefix      string
	StartNumber int
}

func validPageLabelStyle(style string) bool {
	switch style {
	case "", PageLabelStyleDecimal, PageLabelStyleRomanUpper, PageLabelStyleRomanLower,
		PageLabelStyleAlphaUpper, PageLabelStyleAlphaLower:
		return true
	default:
		return false
	}
}

type pageLabelCollector struct {
	doc     *Document
	visited map[int]bool
	entries map[int]PageLabelRange
	nodes   int
	count   int
}

// PageLabels reads the catalog /PageLabels number tree. It returns ranges in
// ascending StartPage order with zero-based page indexes. A document without
// page labels returns a nil slice and a nil error. Malformed or out-of-range
// trees return an error wrapping ErrInvalidPageLabel.
func (d *Document) PageLabels() ([]PageLabelRange, error) {
	if d == nil || d.file == nil || d.catalog == nil {
		return nil, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	obj, ok := d.catalog.Get("PageLabels")
	if !ok {
		return nil, nil
	}
	c := &pageLabelCollector{
		doc:     d,
		visited: make(map[int]bool),
		entries: make(map[int]PageLabelRange),
	}
	if err := c.collect(obj, 0); err != nil {
		return nil, err
	}
	if len(c.entries) == 0 {
		return nil, nil
	}
	labels := make([]PageLabelRange, 0, len(c.entries))
	for _, label := range c.entries {
		labels = append(labels, label)
	}
	sort.Slice(labels, func(i, j int) bool { return labels[i].StartPage < labels[j].StartPage })
	for i, label := range labels {
		if label.StartPage < 0 || label.StartPage >= d.PageCount() {
			return nil, fmt.Errorf("%w: range start %d out of bounds for %d pages", ErrInvalidPageLabel, label.StartPage, d.PageCount())
		}
		if i > 0 && labels[i-1].StartPage >= label.StartPage {
			return nil, fmt.Errorf("%w: duplicate range start %d", ErrInvalidPageLabel, label.StartPage)
		}
	}
	return labels, nil
}

func (c *pageLabelCollector) collect(nodeObj pdfcore.Object, depth int) error {
	if depth > maxPageLabelTreeDepth {
		return fmt.Errorf("%w: number tree is too deep", ErrInvalidPageLabel)
	}
	if c.nodes >= maxPageLabelTreeNodes {
		return fmt.Errorf("%w: number tree has too many nodes", ErrInvalidPageLabel)
	}
	c.nodes++
	if ref, ok := nodeObj.(pdfcore.Ref); ok {
		if c.visited[ref.Num] {
			return fmt.Errorf("%w: cycle in number tree at object %d", ErrInvalidPageLabel, ref.Num)
		}
		c.visited[ref.Num] = true
	}
	resolved, err := c.doc.file.Resolve(nodeObj)
	if err != nil {
		return fmt.Errorf("%w: resolve number tree: %v", ErrInvalidPageLabel, err)
	}
	if pdfcore.IsNull(resolved) {
		return nil
	}
	node, ok := resolved.(pdfcore.Dict)
	if !ok {
		return fmt.Errorf("%w: number tree node is not a dictionary", ErrInvalidPageLabel)
	}
	if numsObj, ok := node.Get("Nums"); ok {
		numsResolved, err := c.doc.file.Resolve(numsObj)
		if err != nil {
			return fmt.Errorf("%w: resolve Nums: %v", ErrInvalidPageLabel, err)
		}
		nums, ok := numsResolved.(pdfcore.Array)
		if !ok {
			return fmt.Errorf("%w: Nums is not an array", ErrInvalidPageLabel)
		}
		if len(nums)%2 != 0 {
			return fmt.Errorf("%w: Nums array has odd length", ErrInvalidPageLabel)
		}
		for i := 0; i < len(nums); i += 2 {
			if c.count >= maxPageLabelTreeEntries {
				return fmt.Errorf("%w: too many label ranges", ErrInvalidPageLabel)
			}
			index, ok := pdfcore.IsInteger(nums[i])
			if !ok || index < 0 {
				return fmt.Errorf("%w: invalid page index in Nums", ErrInvalidPageLabel)
			}
			label, err := c.parseLabelDict(nums[i+1], int(index))
			if err != nil {
				return err
			}
			if _, exists := c.entries[label.StartPage]; exists {
				return fmt.Errorf("%w: duplicate range start %d", ErrInvalidPageLabel, label.StartPage)
			}
			c.entries[label.StartPage] = label
			c.count++
		}
	}
	if kidsObj, ok := node.Get("Kids"); ok {
		kidsResolved, err := c.doc.file.Resolve(kidsObj)
		if err != nil {
			return fmt.Errorf("%w: resolve Kids: %v", ErrInvalidPageLabel, err)
		}
		kids, ok := kidsResolved.(pdfcore.Array)
		if !ok {
			return fmt.Errorf("%w: Kids is not an array", ErrInvalidPageLabel)
		}
		for _, kid := range kids {
			if err := c.collect(kid, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *pageLabelCollector) parseLabelDict(obj pdfcore.Object, startPage int) (PageLabelRange, error) {
	resolved, err := c.doc.file.Resolve(obj)
	if err != nil {
		return PageLabelRange{}, fmt.Errorf("%w: resolve label dictionary: %v", ErrInvalidPageLabel, err)
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return PageLabelRange{}, fmt.Errorf("%w: label entry is not a dictionary", ErrInvalidPageLabel)
	}
	label := PageLabelRange{StartPage: startPage, StartNumber: 1}
	if styleObj, ok := dict.Get("S"); ok {
		style, ok := styleObj.(pdfcore.Name)
		if !ok {
			return PageLabelRange{}, fmt.Errorf("%w: S is not a name", ErrInvalidPageLabel)
		}
		if !validPageLabelStyle(string(style)) {
			return PageLabelRange{}, fmt.Errorf("%w: unsupported style %q", ErrInvalidPageLabel, string(style))
		}
		label.Style = string(style)
	}
	if prefixObj, ok := dict.Get("P"); ok {
		prefixResolved, err := c.doc.file.Resolve(prefixObj)
		if err != nil {
			return PageLabelRange{}, fmt.Errorf("%w: resolve P: %v", ErrInvalidPageLabel, err)
		}
		prefix, ok := prefixResolved.(pdfcore.String)
		if !ok {
			return PageLabelRange{}, fmt.Errorf("%w: P is not a string", ErrInvalidPageLabel)
		}
		label.Prefix = pdfcore.DecodeTextString(prefix.Value)
	}
	if startObj, ok := dict.Get("St"); ok {
		start, ok := pdfcore.IsInteger(startObj)
		if !ok || start < 1 {
			return PageLabelRange{}, fmt.Errorf("%w: St must be a positive integer", ErrInvalidPageLabel)
		}
		label.StartNumber = int(start)
	}
	return label, nil
}

// SetPageLabels replaces the catalog /PageLabels number tree with a flat
// sorted /Nums array built from ranges. StartPage is a zero-based physical
// page index and must be in [0, PageCount-1]. Ranges must be sorted by
// strictly increasing StartPage. Style must be allowed by PageLabelRange;
// StartNumber zero defaults to 1. Passing an empty slice clears the page
// labels.
func (d *Document) SetPageLabels(ranges []PageLabelRange) error {
	if d == nil || d.file == nil || d.catalog == nil {
		return fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	if len(ranges) == 0 {
		return d.ClearPageLabels()
	}
	nums := make(pdfcore.Array, 0, len(ranges)*2)
	previous := -1
	for i, label := range ranges {
		if label.StartPage < 0 || label.StartPage >= d.PageCount() {
			return fmt.Errorf("%w: range %d start page %d out of bounds for %d pages", ErrInvalidPageLabel, i, label.StartPage, d.PageCount())
		}
		if i > 0 && label.StartPage <= previous {
			return fmt.Errorf("%w: ranges must be sorted with strictly increasing start pages", ErrInvalidPageLabel)
		}
		previous = label.StartPage
		if !validPageLabelStyle(label.Style) {
			return fmt.Errorf("%w: unsupported style %q", ErrInvalidPageLabel, label.Style)
		}
		if label.Style == "" && label.Prefix == "" {
			return fmt.Errorf("%w: label range needs a style or prefix", ErrInvalidPageLabel)
		}
		if label.StartNumber < 0 {
			return fmt.Errorf("%w: start number must be positive", ErrInvalidPageLabel)
		}
		startNumber := label.StartNumber
		if startNumber == 0 {
			startNumber = 1
		}
		dict := pdfcore.Dict{}
		if label.Style != "" {
			dict["S"] = pdfcore.Name(label.Style)
			if startNumber != 1 {
				dict["St"] = pdfcore.Int(startNumber)
			}
		}
		if label.Prefix != "" {
			dict["P"] = pdfcore.EncodeTextString(label.Prefix)
		}
		nums = append(nums, pdfcore.Int(label.StartPage), dict)
	}
	tree := pdfcore.Dict{"Nums": nums}
	ref := d.file.AddObject(tree)
	d.catalog["PageLabels"] = ref
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}

// ClearPageLabels removes the catalog /PageLabels entry.
func (d *Document) ClearPageLabels() error {
	if d == nil || d.file == nil || d.catalog == nil {
		return fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	delete(d.catalog, "PageLabels")
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}
