// Command report builds a multi-page sales report with a gradient header,
// repeating table headers, barcode and page-number footer. Pass an output path
// as the first argument or it writes report.pdf.
package main

import (
	"fmt"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	out := "report.pdf"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	doc, err := pdfgen.New(
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithUnit(pdfgen.UnitMillimeter),
		pdfgen.WithMargins(15, 15, 15),
		pdfgen.WithAutoPageBreak(true, 20),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		fatal(err)
	}
	doc.SetTitle("Quarterly Sales Report")
	doc.SetAuthor("go-pdfgen example")
	doc.SetSubject("Example report with tables and gradients")
	doc.SetPageMode(pdfgen.PageModeUseOutlines)
	doc.AliasNbPages("{nb}")
	doc.SetFooterFunc(func() {
		if err := doc.SetFont("Helvetica", "", 8); err != nil {
			return
		}
		doc.SetTextColor(pdfgen.RGB(100, 110, 120))
		doc.SetXY(15, -15)
		doc.CellFormat(0, 6, fmt.Sprintf("Page %d of {nb}", doc.PageNo()), pdfgen.CellOptions{Align: pdfgen.AlignRight})
	})
	if err := doc.SetFont("Helvetica", "", 10); err != nil {
		fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		fatal(err)
	}

	// Header band with a multi-stop linear gradient.
	if err := doc.GradientRect(15, 15, 180, 28, pdfgen.Gradient{
		Kind: pdfgen.GradientLinear,
		X1:   15, Y1: 15, X2: 195, Y2: 15,
		Stops: []pdfgen.GradientStop{
			{Offset: 0, Color: pdfgen.RGB(20, 60, 110)},
			{Offset: 0.55, Color: pdfgen.RGB(40, 130, 160)},
			{Offset: 1, Color: pdfgen.RGB(70, 190, 150)},
		},
		Extend: true,
	}); err != nil {
		fatal(err)
	}
	if err := doc.SetFont("Helvetica", "B", 20); err != nil {
		fatal(err)
	}
	doc.SetTextColor(pdfgen.White)
	doc.Text(22, 34, "Quarterly Sales Report")
	if err := doc.SetFont("Helvetica", "", 10); err != nil {
		fatal(err)
	}
	doc.Text(22, 53, "Generated with go-pdfgen")

	// Code128 barcode identifying the report.
	if err := doc.Code128(145, 48, "RPT-2026-Q4", pdfgen.BarcodeOptions{
		Width: 50, Height: 10, ShowText: true,
		FontFamily: "Helvetica", FontSize: 8,
		Color: pdfgen.RGB(30, 40, 50),
	}); err != nil {
		fatal(err)
	}
	doc.SetY(68)

	headers := []string{"Product", "Description", "Units", "Revenue"}
	rows := make([][]string, 0, 28)
	for i := 0; i < 28; i++ {
		rows = append(rows, []string{
			fmt.Sprintf("SKU-%04d", 1000+i),
			"Enterprise license bundle with priority onboarding and annual support.",
			fmt.Sprintf("%d", 5+i),
			fmt.Sprintf("$%d.00", 1250+i*75),
		})
	}
	style := pdfgen.DefaultTableStyle()
	style.FontSize = 9
	style.HeaderFontSize = 9
	style.Padding = 1.5
	if err := doc.Table(headers, rows, pdfgen.TableOptions{
		Columns: []pdfgen.TableColumn{
			{Width: 40, Align: pdfgen.AlignLeft},
			{Align: pdfgen.AlignLeft},
			{Width: 22, Align: pdfgen.AlignRight},
			{Width: 30, Align: pdfgen.AlignRight},
		},
		Style:        &style,
		RepeatHeader: true,
	}); err != nil {
		fatal(err)
	}

	if err := doc.OutputFileAndClose(out); err != nil {
		fatal(err)
	}
	fmt.Println("wrote", out, "with", doc.PageCount(), "pages")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
