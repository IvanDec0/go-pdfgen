package pdfedit_test

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

const publicXMP = `<x:xmpmeta xmlns:x="adobe:ns:meta/">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:dc="http://purl.org/dc/elements/1.1/"
      xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
      xmlns:xmp="http://ns.adobe.com/xap/1.0/"
      xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
      <dc:title><rdf:Alt><rdf:li xml:lang="x-default">PUBLIC_XMP_TITLE</rdf:li></rdf:Alt></dc:title>
      <dc:creator><rdf:Seq><rdf:li>PUBLIC_XMP_CREATOR</rdf:li></rdf:Seq></dc:creator>
      <dc:subject><rdf:Bag><rdf:li>PUBLIC_XMP_SUBJECT</rdf:li></rdf:Bag></dc:subject>
      <pdf:Producer>PUBLIC_XMP_PRODUCER</pdf:Producer>
      <pdf:Keywords>PUBLIC_XMP_KEYWORDS</pdf:Keywords>
      <xmp:CreatorTool>PUBLIC_XMP_TOOL</xmp:CreatorTool>
      <xmp:CreateDate>2026-12-28T00:00:00Z</xmp:CreateDate>
      <xmp:ModifyDate>2026-12-28T01:00:00Z</xmp:ModifyDate>
      <pdfaid:part>2</pdfaid:part>
      <pdfaid:conformance>B</pdfaid:conformance>
    </rdf:Description>
  </rdf:RDF>
</x:xmpmeta>`

func makePublicFixture(t *testing.T) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	gen.SetTitle("PUBLIC_TITLE_SENTINEL")
	gen.SetAuthor("PUBLIC_AUTHOR_SENTINEL")
	gen.SetSubject("PUBLIC_SUBJECT_SENTINEL")
	gen.SetKeywords("PUBLIC_KEYWORD_SENTINEL")
	gen.SetCreator("PUBLIC_CREATOR_SENTINEL")
	gen.SetProducer("PUBLIC_PRODUCER_SENTINEL")
	gen.SetCustomMetadata("Department", "PUBLIC_CUSTOM_SENTINEL")
	gen.SetLanguage("en-US")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "PUBLIC_CONTENT_KEEP")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText, X: 40, Y: 140, Width: 20, Height: 20,
		Contents: "PUBLIC_ANNOTATION_SENTINEL",
		Title:    "PUBLIC_ANNOTATION_AUTHOR",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "PUBLIC_FORM_NAME", Type: pdfgen.FormFieldText,
		X: 50, Y: 200, Width: 120, Height: 20, Value: "PUBLIC_FORM_VALUE_SENTINEL",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "PUBLIC_ATTACHMENT_NAME.txt", Description: "PUBLIC_ATTACHMENT_DESC",
		MIMEType: "text/plain", Data: []byte("PUBLIC_ATTACHMENT_CONTENT_SENTINEL"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "PUBLIC_CONTENT_KEEP_PAGE_2")
	gen.AddBookmark(0, "Overview", 1, 0)
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInspectScrubPageLabelsPublicAPI(t *testing.T) {
	doc, err := pdfedit.Open(makePublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.SetXMP([]byte(publicXMP)); err != nil {
		t.Fatal(err)
	}
	labels := []pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleRomanLower, StartNumber: 1},
		{StartPage: 1, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 5},
	}
	if err := doc.SetPageLabels(labels); err != nil {
		t.Fatal(err)
	}
	report, err := doc.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if report.PageCount != 2 || report.Encrypted || len(report.Info) == 0 {
		t.Fatalf("basic report = %+v", report)
	}
	info := map[string]string{}
	for _, entry := range report.Info {
		info[entry.Key] = entry.Value
	}
	if info["Title"] != "PUBLIC_TITLE_SENTINEL" || info["Department"] != "PUBLIC_CUSTOM_SENTINEL" {
		t.Fatalf("Info = %+v", report.Info)
	}
	if !report.HasXMP || report.XMP.Title != "PUBLIC_XMP_TITLE" ||
		report.XMP.PDFAPart != "2" || report.XMP.PDFAConformance != "B" {
		t.Fatalf("XMP = %+v", report.XMP)
	}
	if len(report.Fonts) == 0 || report.Fonts[0].BaseFont != "Helvetica" {
		t.Fatalf("Fonts = %+v", report.Fonts)
	}
	if report.AnnotationCount == 0 || report.AttachmentCount != 1 ||
		report.AttachmentNames[0] != "PUBLIC_ATTACHMENT_NAME.txt" ||
		report.FormFieldCount != 1 || report.BookmarkCount != 1 {
		t.Fatalf("structure counts = %+v", report)
	}
	if !report.HasPageLabels || len(report.PageLabels) != 2 {
		t.Fatalf("PageLabels = %v %+v", report.HasPageLabels, report.PageLabels)
	}
	riskFlags := map[pdfedit.RiskFlag]bool{}
	for _, flag := range report.RiskFlags {
		riskFlags[flag] = true
	}
	for _, flag := range []pdfedit.RiskFlag{
		pdfedit.RiskFlagInfoMetadata,
		pdfedit.RiskFlagXMPMetadata,
		pdfedit.RiskFlagAnnotations,
		pdfedit.RiskFlagAttachments,
		pdfedit.RiskFlagFormFields,
	} {
		if !riskFlags[flag] {
			t.Fatalf("missing risk flag %q in %v", flag, report.RiskFlags)
		}
	}
	var _ pdfedit.InfoEntry = report.Info[0]
	var _ pdfedit.InspectionWarning = pdfedit.InspectionWarning{Code: pdfedit.InspectionWarningInfo}

	contentBefore, err := doc.PageContent(1)
	if err != nil {
		t.Fatal(err)
	}
	scrubReport, err := doc.ScrubMetadata(pdfedit.ScrubOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if scrubReport.RemovedInfoEntries == 0 || !scrubReport.RemovedXMP ||
		scrubReport.RemovedAnnotations == 0 || scrubReport.RemovedAttachments != 1 ||
		scrubReport.RemovedFormFields != 1 {
		t.Fatalf("scrub report = %+v", scrubReport)
	}
	out, err := doc.Bytes(pdfedit.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sentinel := range []string{
		"PUBLIC_TITLE_SENTINEL",
		"PUBLIC_AUTHOR_SENTINEL",
		"PUBLIC_ANNOTATION_SENTINEL",
		"PUBLIC_FORM_VALUE_SENTINEL",
		"PUBLIC_ATTACHMENT_NAME.txt",
	} {
		if bytes.Contains(out, []byte(sentinel)) {
			t.Fatalf("raw output still contains %q", sentinel)
		}
	}
	reopened, err := pdfedit.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Validate(); err != nil {
		t.Fatal(err)
	}
	contentAfter, err := reopened.PageContent(1)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(contentBefore, contentAfter) {
		t.Fatal("page content changed after scrub")
	}
	metadata, err := reopened.Metadata()
	if err != nil || metadata != (pdfedit.Metadata{}) {
		t.Fatalf("metadata = %+v, %v", metadata, err)
	}
	if attachments, err := reopened.Attachments(); err != nil || len(attachments) != 0 {
		t.Fatalf("attachments = %v, %v", attachments, err)
	}
	if fields, err := reopened.FormFields(); err != nil || len(fields) != 0 {
		t.Fatalf("forms = %v, %v", fields, err)
	}
	if annots, err := reopened.Annotations(0); err != nil || len(annots) != 0 {
		t.Fatalf("annotations = %v, %v", annots, err)
	}
	gotLabels, err := reopened.PageLabels()
	if err != nil || len(gotLabels) != 2 || gotLabels[1].Prefix != "p-" || gotLabels[1].StartNumber != 5 {
		t.Fatalf("labels after scrub = %+v, %v", gotLabels, err)
	}
	inspected, err := reopened.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if len(inspected.Info) != 0 || inspected.HasXMP || inspected.AnnotationCount != 0 ||
		inspected.AttachmentCount != 0 || inspected.FormFieldCount != 0 || len(inspected.RiskFlags) != 0 {
		t.Fatalf("post-scrub inspect = %+v", inspected)
	}
	if err := reopened.ClearPageLabels(); err != nil {
		t.Fatal(err)
	}
	if got, err := reopened.PageLabels(); err != nil || len(got) != 0 {
		t.Fatalf("labels after clear = %+v, %v", got, err)
	}
	if err := reopened.SetPageLabels([]pdfedit.PageLabelRange{{StartPage: 9, Style: "D"}}); !errors.Is(err, pdfedit.ErrInvalidPageLabel) {
		t.Fatalf("invalid labels err = %v", err)
	}
	xmp := pdfedit.ParseXMP([]byte(publicXMP))
	if xmp.Title != "PUBLIC_XMP_TITLE" || len(xmp.Creator) != 1 || xmp.Creator[0] != "PUBLIC_XMP_CREATOR" {
		t.Fatalf("ParseXMP = %+v", xmp)
	}
	bad := pdfedit.ParseXMP([]byte("<bad"))
	if len(bad.Warnings) == 0 || bad.Warnings[0].Code != pdfedit.XMPWarningMalformed {
		t.Fatalf("ParseXMP malformed = %+v", bad)
	}
	_ = pdfedit.ScrubOptions{KeepAnnotations: true}
	_ = labels[0]
	var _ pdfedit.InspectionReport = report
}

func ExampleDocument_Inspect() {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	gen.SetTitle("Quarterly report")
	gen.SetAuthor("Ada Lovelace")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	if err := gen.AddPage(); err != nil {
		panic(err)
	}
	gen.Text(50, 100, "Hello")
	data, err := gen.Bytes()
	if err != nil {
		panic(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		panic(err)
	}
	if err := doc.SetPageLabels([]pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 1},
	}); err != nil {
		panic(err)
	}
	report, err := doc.Inspect()
	if err != nil {
		panic(err)
	}
	fmt.Println(report.PageCount, len(report.Info) > 0, report.HasPageLabels)
	// Output: 1 true true
}

func ExampleDocument_SetPageLabels() {
	gen, err := pdfgen.New(pdfgen.WithDeterministicOutput(true))
	if err != nil {
		panic(err)
	}
	for i := 0; i < 3; i++ {
		if err := gen.AddPage(); err != nil {
			panic(err)
		}
	}
	data, err := gen.Bytes()
	if err != nil {
		panic(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		panic(err)
	}
	if err := doc.SetPageLabels([]pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleRomanLower, Prefix: "front-", StartNumber: 1},
		{StartPage: 2, Style: pdfedit.PageLabelStyleDecimal, StartNumber: 1},
	}); err != nil {
		panic(err)
	}
	labels, err := doc.PageLabels()
	if err != nil {
		panic(err)
	}
	for _, label := range labels {
		fmt.Printf("%d:%s%s:%d\n", label.StartPage, label.Prefix, label.Style, label.StartNumber)
	}
	// Output:
	// 0:front-r:1
	// 2:D:1
}
