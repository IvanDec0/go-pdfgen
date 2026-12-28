// Command catalog generates a small PDF with bookmarks, an attachment, a form
// field and page labels, extracts a reordered page subset and prints which
// catalog structures were preserved and remapped.
package main

import (
	"fmt"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if err := gen.AddPage(); err != nil {
			fatal(err)
		}
		gen.Text(50, 80, fmt.Sprintf("Catalog demo page %d", i))
		if i == 1 {
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "full_name", Type: pdfgen.FormFieldText,
				X: 50, Y: 120, Width: 120, Height: 20, Value: "Ada Lovelace",
			}); err != nil {
				fatal(err)
			}
		}
	}
	gen.AddBookmark(0, "Start", 1, 0)
	gen.AddBookmark(0, "End", 3, 0)
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "notes.txt", Description: "catalog demo", MIMEType: "text/plain", Data: []byte("example payload"),
	}); err != nil {
		fatal(err)
	}
	data, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		fatal(err)
	}
	if err := doc.SetPageLabels([]pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 1},
		{StartPage: 2, Style: pdfedit.PageLabelStyleAlphaUpper, Prefix: "app-", StartNumber: 1},
	}); err != nil {
		fatal(err)
	}
	extracted, report, err := doc.ExtractPagesWithReport([]int{3, 1})
	if err != nil {
		fatal(err)
	}
	fmt.Printf("operation=%s preserved=%v dropped=%v warnings=%d\n",
		report.Operation, report.Preserved, report.Dropped, len(report.Warnings))
	labels, err := extracted.PageLabels()
	if err != nil {
		fatal(err)
	}
	bookmarks, err := extracted.Bookmarks()
	if err != nil {
		fatal(err)
	}
	attachments, err := extracted.Attachments()
	if err != nil {
		fatal(err)
	}
	fmt.Printf("pages=%d labels=%v bookmarks=%d attachments=%d\n",
		extracted.PageCount(), labels, len(bookmarks), len(attachments))
	for _, bookmark := range bookmarks {
		fmt.Printf("bookmark %q -> page %d\n", bookmark.Title, bookmark.Page)
	}
	if fields, err := extracted.FormFields(); err == nil && len(fields) > 0 {
		fmt.Printf("field %q -> page %d\n", fields[0].Name, fields[0].Page)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
