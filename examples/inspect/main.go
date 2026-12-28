// Command inspect generates a small PDF with metadata, XMP, page labels, an
// annotation and an attachment, runs pdfedit.Inspect, scrubs metadata with
// pdfedit.Document.ScrubMetadata and prints the before/after summaries.
package main

import (
	"fmt"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

const xmp = `<x:xmpmeta xmlns:x="adobe:ns:meta/">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:dc="http://purl.org/dc/elements/1.1/"
      xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
      xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
      <dc:title><rdf:Alt><rdf:li xml:lang="x-default">Inspection demo</rdf:li></rdf:Alt></dc:title>
      <pdf:Producer>go-pdfgen</pdf:Producer>
      <pdfaid:part>2</pdfaid:part>
      <pdfaid:conformance>B</pdfaid:conformance>
    </rdf:Description>
  </rdf:RDF>
</x:xmpmeta>`

func main() {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		fatal(err)
	}
	gen.SetTitle("Inspection demo")
	gen.SetAuthor("Example Author")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "First page")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText, X: 40, Y: 140, Width: 20, Height: 20,
		Contents: "Reviewer note",
	}); err != nil {
		fatal(err)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "notes.txt", MIMEType: "text/plain", Data: []byte("example attachment"),
	}); err != nil {
		fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "Second page")
	base, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}

	doc, err := pdfedit.Open(base)
	if err != nil {
		fatal(err)
	}
	if err := doc.SetXMP([]byte(xmp)); err != nil {
		fatal(err)
	}
	if err := doc.SetPageLabels([]pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleRomanLower, StartNumber: 1},
		{StartPage: 1, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 1},
	}); err != nil {
		fatal(err)
	}
	before, err := doc.Inspect()
	if err != nil {
		fatal(err)
	}
	fmt.Printf("before: pages=%d info=%d xmp=%t pdfa=%s-%s fonts=%d annotations=%d attachments=%d labels=%d risk=%v\n",
		before.PageCount, len(before.Info), before.HasXMP, before.XMP.PDFAPart, before.XMP.PDFAConformance,
		len(before.Fonts), before.AnnotationCount, before.AttachmentCount, len(before.PageLabels), before.RiskFlags)

	report, err := doc.ScrubMetadata(pdfedit.ScrubOptions{})
	if err != nil {
		fatal(err)
	}
	scrubbed, err := doc.Bytes(pdfedit.SaveOptions{})
	if err != nil {
		fatal(err)
	}
	after, err := pdfedit.Open(scrubbed)
	if err != nil {
		fatal(err)
	}
	afterReport, err := after.Inspect()
	if err != nil {
		fatal(err)
	}
	fmt.Printf("removed: info=%d xmp=%t annotations=%d attachments=%d form_fields=%d javascript=%d\n",
		report.RemovedInfoEntries, report.RemovedXMP, report.RemovedAnnotations,
		report.RemovedAttachments, report.RemovedFormFields, report.RemovedJavaScript)
	fmt.Printf("after: risk=%v labels=%d\n", afterReport.RiskFlags, len(afterReport.PageLabels))
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
