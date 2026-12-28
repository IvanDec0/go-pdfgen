// Command repair generates a small PDF, removes its cross-reference table,
// trailer and startxref, then recovers it with pdfedit.WithRepair and prints
// the structured recovery report and extracted text.
package main

import (
	"bytes"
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
	for i := 1; i <= 2; i++ {
		if err := gen.AddPage(); err != nil {
			fatal(err)
		}
		gen.Text(50, 80, fmt.Sprintf("Recovered page %d", i))
	}
	data, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}
	if idx := bytes.LastIndex(data, []byte("\nxref\n")); idx > 0 {
		data = data[:idx]
	}
	doc, err := pdfedit.Open(data, pdfedit.WithRepair(true))
	if err != nil {
		fatal(err)
	}
	report := doc.RepairReport()
	fmt.Printf("repaired=%t pages=%d objects=%d skipped=%d stream_fixes=%d\n",
		report.Repaired, report.PagesRecovered, report.ObjectsRecovered,
		report.ObjectsSkipped, report.StreamLengthsFixed)
	for _, warning := range report.Warnings {
		fmt.Printf("%s: %s\n", warning.Code, warning.Message)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		fatal(err)
	}
	for _, page := range pages {
		fmt.Printf("page %d: %s\n", page.Page, page.Text)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
