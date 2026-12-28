// Command redact generates a small PDF containing a text secret, an
// annotation and metadata, previews matches with FindMatches, redacts the
// secret and sanitizes the document with pdfedit.Redact, and prints the
// verification report and remaining extracted text. An optional output path
// receives the redacted PDF.
package main

import (
	"fmt"
	"os"
	"strings"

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
	gen.SetTitle("Redaction demo")
	gen.SetAuthor("Example Author")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "Public paragraph with SECRET-12345 inside")
	gen.Text(50, 130, "Another line stays visible")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText, X: 40, Y: 160, Width: 20, Height: 20,
		Contents: "Reviewer note with SECRET annotation",
	}); err != nil {
		fatal(err)
	}
	gen.AddBookmark(0, "SECRET bookmark title", 1, 0)
	data, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}
	opts := pdfedit.RedactOptions{
		Targets: []pdfedit.RedactTarget{
			{Page: 1, Regex: `SECRET-\d+`},
			{Page: 1, Term: "SECRET"},
		},
	}
	matches, err := pdfedit.FindMatches(data, opts)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("preview matches: %d\n", len(matches))
	out, report, err := pdfedit.Redact(data, opts)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("verified=%t glyphs_removed=%d glyphs=%d metadata_removed=%d annotations_removed=%d bookmarks_removed=%d\n",
		report.Verified, report.GlyphsRemoved, report.TextOpsRewritten,
		report.RemovedInfoEntries, report.RemovedAnnotations, report.OutlinesRemoved)
	doc, err := pdfedit.Open(out)
	if err != nil {
		fatal(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		fatal(err)
	}
	fmt.Println("remaining text:", pages[0].Text)
	if len(os.Args) > 1 && !strings.Contains(pages[0].Text, "SECRET") {
		if err := os.WriteFile(os.Args[1], out, 0o644); err != nil {
			fatal(err)
		}
		fmt.Println("wrote", os.Args[1])
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
