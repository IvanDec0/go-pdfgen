package pdfedit_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func TestExtractTextPublicAPI(t *testing.T) {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "First page")
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Second page")
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{Pages: []int{2, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].Page != 2 || pages[1].Page != 1 {
		t.Fatalf("pages = %+v", pages)
	}
	if pages[0].Text != "Second page" || pages[1].Text != "First page" {
		t.Fatalf("texts = %q, %q", pages[0].Text, pages[1].Text)
	}
	var _ [4]pdfedit.Point = pages[0].Glyphs[0].Quad
	bounds := pages[0].Glyphs[0].Bounds()
	if bounds.Width() <= 0 || bounds.Height() <= 0 {
		t.Fatalf("glyph bounds = %+v", bounds)
	}
	one, err := doc.ExtractPageText(1, pdfedit.TextOptions{})
	if err != nil || one.Page != 1 || one.Text != "First page" {
		t.Fatalf("single page = %+v, %v", one, err)
	}
	if _, err := doc.ExtractText(pdfedit.TextOptions{MaxGlyphs: 1}); !errors.Is(err, pdfedit.ErrTextLimit) {
		t.Fatalf("limit err = %v, want ErrTextLimit", err)
	}
	_ = pdfedit.TextWarning{Code: pdfedit.TextWarningType3Font, Page: 1}
}

func Example() {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	if err := gen.AddPage(); err != nil {
		panic(err)
	}
	gen.Text(50, 100, "Hello, PDF!")
	data, err := gen.Bytes()
	if err != nil {
		panic(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		panic(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		panic(err)
	}
	fmt.Println(pages[0].Text)
	// Output: Hello, PDF!
}
