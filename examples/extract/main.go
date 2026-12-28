// Command extract generates a small in-memory PDF and prints the positioned
// text extracted by pdfedit.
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
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "Extracted from a generated PDF.")
	gen.TextRotated(50, 140, 30, "Rotated glyphs")
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "Second page")
	data, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		fatal(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		fatal(err)
	}
	for _, page := range pages {
		fmt.Printf("page %d (%d glyphs): %s\n", page.Page, len(page.Glyphs), page.Text)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
