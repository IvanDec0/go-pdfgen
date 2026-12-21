// Command basic creates a small one-page PDF with text, vector shapes and a
// link. Pass an output path as the first argument or it writes basic.pdf.
package main

import (
	"fmt"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	out := "basic.pdf"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	doc, err := pdfgen.New(
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithOrientation(pdfgen.Portrait),
		pdfgen.WithUnit(pdfgen.UnitMillimeter),
		pdfgen.WithMargins(15, 15, 15),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		fatal(err)
	}
	doc.SetTitle("go-pdfgen basic example")
	doc.SetAuthor("go-pdfgen")
	if err := doc.SetFont("Helvetica", "B", 22); err != nil {
		fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		fatal(err)
	}
	doc.SetTextColor(pdfgen.RGB(20, 40, 80))
	doc.Text(15, 30, "Hello, PDF")

	if err := doc.SetFont("Helvetica", "", 11); err != nil {
		fatal(err)
	}
	doc.SetTextColor(pdfgen.Black)
	doc.MultiCell(120, 6, "A pure-Go PDF 1.7 library with tables, forms, annotations, gradients, barcodes and encryption.", pdfgen.MultiCellOptions{
		Align: pdfgen.AlignLeft,
	})

	doc.SetFillColor(pdfgen.RGB(70, 130, 180))
	doc.SetDrawColor(pdfgen.RGB(20, 40, 80))
	doc.SetLineWidth(0.4)
	doc.RoundedRect(15, 65, 60, 25, 3, "", pdfgen.PaintFillStroke)
	doc.Circle(95, 77, 12, pdfgen.PaintFill)
	doc.SetTextColor(pdfgen.White)
	if err := doc.SetFont("Helvetica", "B", 12); err != nil {
		fatal(err)
	}
	doc.Text(21, 81, "Vector shapes")

	doc.SetTextColor(pdfgen.RGB(20, 40, 80))
	if err := doc.SetFont("Helvetica", "", 11); err != nil {
		fatal(err)
	}
	doc.LinkString(15, 105, 70, 7, "https://github.com/IvanDec0/go-pdfgen")
	doc.Text(15, 109, "https://github.com/IvanDec0/go-pdfgen")

	if err := doc.OutputFileAndClose(out); err != nil {
		fatal(err)
	}
	fmt.Println("wrote", out)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
