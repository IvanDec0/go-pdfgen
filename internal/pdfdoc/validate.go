package pdfdoc

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// ValidationIssue describes one structural validation problem.
type ValidationIssue struct {
	Severity string
	Message  string
	Page     int
}

// Validate checks the basic structural integrity of the document: catalog,
// page tree count, page dictionaries and content streams.
func (d *Document) Validate() error {
	if d.catalog == nil {
		return fmt.Errorf("%w: missing catalog", ErrInvalidDocument)
	}
	if typ, ok := d.catalog.NameValue("Type"); ok && typ != "Catalog" {
		return fmt.Errorf("%w: catalog Type is %q", ErrInvalidDocument, typ)
	}
	if count, ok := d.pagesRoot.IntValue("Count"); ok {
		leaves, err := d.countPageTreeLeaves(d.pagesRoot, map[int]bool{}, 0)
		if err != nil {
			return fmt.Errorf("%w: page tree: %v", ErrInvalidDocument, err)
		}
		if int(count) != leaves {
			return fmt.Errorf("%w: page tree Count %d does not match %d pages", ErrInvalidDocument, count, leaves)
		}
	}
	for i, page := range d.pages {
		if page.MediaBox.Width() <= 0 || page.MediaBox.Height() <= 0 {
			return fmt.Errorf("%w: page %d has an empty MediaBox", ErrInvalidPage, i+1)
		}
		if _, err := d.pageContent(page); err != nil {
			return fmt.Errorf("%w: page %d content: %v", ErrInvalidPage, i+1, err)
		}
	}
	return nil
}

func (d *Document) countPageTreeLeaves(node pdfcore.Dict, visited map[int]bool, depth int) (int, error) {
	if depth > 64 {
		return 0, fmt.Errorf("page tree is too deep")
	}
	kidsObj, _ := node.Get("Kids")
	kids, _ := kidsObj.(pdfcore.Array)
	nodeType, _ := node.NameValue("Type")
	isPages := nodeType == "Pages" || nodeType == "" && func() bool { _, ok := node.Get("Kids"); return ok }()
	if !isPages {
		return 1, nil
	}
	total := 0
	for _, kid := range kids {
		ref, isRef := kid.(pdfcore.Ref)
		var dict pdfcore.Dict
		if isRef {
			if visited[ref.Num] {
				return 0, fmt.Errorf("cycle in page tree")
			}
			visited[ref.Num] = true
			resolved, err := d.file.Resolve(ref)
			if err != nil {
				return 0, err
			}
			var ok bool
			dict, ok = resolved.(pdfcore.Dict)
			if !ok {
				return 0, fmt.Errorf("page tree node is not a dictionary")
			}
		} else {
			var ok bool
			dict, ok = kid.(pdfcore.Dict)
			if !ok {
				return 0, fmt.Errorf("page tree node is not a dictionary")
			}
		}
		count, err := d.countPageTreeLeaves(dict, visited, depth+1)
		if err != nil {
			return 0, err
		}
		total += count
	}
	return total, nil
}

// PageContent returns the decoded content streams of a page.
func (d *Document) PageContent(pageNumber int) ([]byte, error) {
	page, err := d.Page(pageNumber)
	if err != nil {
		return nil, err
	}
	return d.pageContent(page)
}

// Catalog exposes the document catalog dictionary for advanced inspection.
func (d *Document) Catalog() pdfcore.Dict { return d.catalog }
