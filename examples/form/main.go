// Command form creates an encrypted interactive PDF with AcroForm fields,
// annotations and an embedded attachment. Pass an output path as the first
// argument or it writes interactive.pdf.
package main

import (
	"fmt"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	out := "interactive.pdf"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	permissions := pdfgen.Permissions{Print: true, Copy: true, Accessibility: true}
	doc, err := pdfgen.New(
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithUnit(pdfgen.UnitMillimeter),
		pdfgen.WithMargins(15, 15, 15),
		pdfgen.WithDeterministicOutput(true),
		pdfgen.WithEncryption(pdfgen.EncryptionOptions{
			UserPassword:  "reader",
			OwnerPassword: "owner",
			Algorithm:     pdfgen.EncryptionAES128,
			Permissions:   &permissions,
		}),
	)
	if err != nil {
		fatal(err)
	}
	doc.SetTitle("Interactive onboarding form")
	doc.SetAuthor("go-pdfgen example")
	if err := doc.SetFont("Helvetica", "B", 18); err != nil {
		fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		fatal(err)
	}
	doc.SetTextColor(pdfgen.RGB(20, 40, 80))
	doc.Text(15, 28, "Onboarding form")
	if err := doc.SetFont("Helvetica", "", 10); err != nil {
		fatal(err)
	}
	doc.SetTextColor(pdfgen.Black)
	doc.Text(15, 38, "Full name")
	doc.Text(15, 56, "Comments")
	doc.Text(15, 85, "Plan")
	doc.Text(95, 85, "Country")
	doc.Text(15, 105, "Accept terms")

	if err := doc.AddFormField(pdfgen.FormField{
		Name: "full_name", Type: pdfgen.FormFieldText, X: 15, Y: 40, Width: 120, Height: 10,
		Required: true,
	}); err != nil {
		fatal(err)
	}
	if err := doc.AddFormField(pdfgen.FormField{
		Name: "comments", Type: pdfgen.FormFieldText, X: 15, Y: 58, Width: 170, Height: 22,
		Multiline: true,
	}); err != nil {
		fatal(err)
	}
	plan := pdfgen.FormField{Name: "plan", Type: pdfgen.FormFieldRadio, Y: 87, Width: 5, Height: 5}
	plan.X, plan.Option = 15, "Basic"
	if err := doc.AddFormField(plan); err != nil {
		fatal(err)
	}
	plan.X, plan.Option, plan.Checked = 30, "Pro", true
	if err := doc.AddFormField(plan); err != nil {
		fatal(err)
	}
	plan.X, plan.Option, plan.Checked = 42, "Enterprise", false
	if err := doc.AddFormField(plan); err != nil {
		fatal(err)
	}
	if err := doc.AddFormField(pdfgen.FormField{
		Name: "country", Type: pdfgen.FormFieldDropdown, X: 95, Y: 87, Width: 60, Height: 10,
		Options: []string{"Argentina", "Uruguay", "Chile", "Other"}, Value: "Argentina",
	}); err != nil {
		fatal(err)
	}
	if err := doc.AddFormField(pdfgen.FormField{
		Name: "accept_terms", Type: pdfgen.FormFieldCheckbox, X: 15, Y: 107, Width: 6, Height: 6,
		Required: true,
	}); err != nil {
		fatal(err)
	}
	if err := doc.AddNote(195, 25, "Review the plan selection before submitting."); err != nil {
		fatal(err)
	}
	if err := doc.AddHighlight(13, 126, 60, 5, "Signature placeholder"); err != nil {
		fatal(err)
	}
	if err := doc.AttachFile("instructions.txt", []byte("Print this form, sign it and return it to HR.\n")); err != nil {
		fatal(err)
	}

	if err := doc.OutputFileAndClose(out); err != nil {
		fatal(err)
	}
	fmt.Println("wrote", out, "(user password: reader)")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
