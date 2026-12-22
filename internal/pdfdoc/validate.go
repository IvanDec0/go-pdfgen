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
	kids, _ := d.pagesRoot.ArrayValue("Kids")
	if count, ok := d.pagesRoot.IntValue("Count"); ok && int(count) != len(kids) {
		return fmt.Errorf("%w: page tree Count %d does not match %d kids", ErrInvalidDocument, count, len(kids))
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
