package pdfedit_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func extractAllText(t *testing.T, doc *pdfedit.Document) string {
	t.Helper()
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		t.Fatalf("ExtractText: %v", err)
	}
	var b strings.Builder
	for _, page := range pages {
		b.WriteString(page.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

func makeCatalogPublicFixture(t *testing.T) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	gen.SetTitle("PUBLIC_CATALOG_TITLE")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if err := gen.AddPage(); err != nil {
			t.Fatal(err)
		}
		gen.Text(40, 60, "PUBLIC_CATALOG_PAGE_")
		if i == 1 {
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "name", Type: pdfgen.FormFieldText,
				X: 40, Y: 100, Width: 120, Height: 20, Value: "PUBLIC_VALUE",
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	gen.AddBookmark(0, "First", 1, 0)
	gen.AddBookmark(0, "Third", 3, 0)
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "data.txt", Description: "public data", MIMEType: "text/plain", Data: []byte("PUBLIC_DATA"),
	}); err != nil {
		t.Fatal(err)
	}
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func hasPublicString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestCatalogPreservationPublicAPI(t *testing.T) {
	doc, err := pdfedit.Open(makeCatalogPublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.SetPageLabels([]pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 1},
		{StartPage: 2, Style: pdfedit.PageLabelStyleAlphaUpper, Prefix: "app-", StartNumber: 1},
	}); err != nil {
		t.Fatal(err)
	}

	extracted, report, err := doc.ExtractPagesWithReport([]int{3, 1})
	if err != nil {
		t.Fatalf("ExtractPagesWithReport: %v", err)
	}
	if report.Operation != "extract-pages" || extracted.OperationReport().Operation != "extract-pages" {
		t.Fatalf("report = %+v / %+v", report, extracted.OperationReport())
	}
	for _, name := range []string{"outlines", "attachments", "forms", "page-labels"} {
		if !hasPublicString(report.Preserved, name) {
			t.Fatalf("missing preserved %q in %+v", name, report)
		}
	}
	labels, err := extracted.PageLabels()
	if err != nil || !reflect.DeepEqual(labels, []pdfedit.PageLabelRange{
		{StartPage: 0, Style: pdfedit.PageLabelStyleAlphaUpper, Prefix: "app-", StartNumber: 1},
		{StartPage: 1, Style: pdfedit.PageLabelStyleDecimal, Prefix: "p-", StartNumber: 1},
	}) {
		t.Fatalf("labels = %+v, %v", labels, err)
	}
	bookmarks, err := extracted.Bookmarks()
	if err != nil || len(bookmarks) != 2 || bookmarks[0].Title != "First" || bookmarks[0].Page != 2 ||
		bookmarks[1].Title != "Third" || bookmarks[1].Page != 1 {
		t.Fatalf("bookmarks = %+v, %v", bookmarks, err)
	}
	attachments, err := extracted.Attachments()
	if err != nil || len(attachments) != 1 || string(attachments[0].Data) != "PUBLIC_DATA" {
		t.Fatalf("attachments = %+v, %v", attachments, err)
	}
	fields, err := extracted.FormFields()
	if err != nil || len(fields) != 1 || fields[0].Name != "name" || fields[0].Page != 2 || fields[0].Value != "PUBLIC_VALUE" {
		t.Fatalf("fields = %+v, %v", fields, err)
	}
	if err := extracted.FillForm(map[string]any{"name": "UPDATED"}); err != nil {
		t.Fatalf("FillForm: %v", err)
	}
	extractedBytes, err := extracted.Bytes(pdfedit.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := pdfedit.Open(extractedBytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if text := extractAllText(t, reopened); !bytes.Contains([]byte(text), []byte("PUBLIC_CATALOG_PAGE_")) {
		t.Fatalf("content lost: %q", text)
	}

	// Merge report and collision handling.
	docA, err := pdfedit.Open(makeCatalogPublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	docB, err := pdfedit.Open(makeCatalogPublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	merged, mergeReport, err := pdfedit.MergeWithReport([]*pdfedit.Document{docA, docB})
	if err != nil {
		t.Fatalf("MergeWithReport: %v", err)
	}
	if mergeReport.Operation != "merge" || merged.PageCount() != 6 {
		t.Fatalf("merged pages = %d report=%+v", merged.PageCount(), mergeReport)
	}
	for _, name := range []string{"outlines", "attachments", "forms"} {
		if !hasPublicString(mergeReport.Preserved, name) {
			t.Fatalf("merge missing preserved %q: %+v", name, mergeReport)
		}
	}
	mergedFields, err := merged.FormFields()
	if err != nil || len(mergedFields) != 2 {
		t.Fatalf("merged fields = %+v, %v", mergedFields, err)
	}
	names := map[string]bool{}
	for _, field := range mergedFields {
		names[field.Name] = true
	}
	if !names["name"] || !names["name_2"] {
		t.Fatalf("merged field names = %v", names)
	}
	mergedAttachments, err := merged.Attachments()
	if err != nil || len(mergedAttachments) != 2 ||
		mergedAttachments[0].Name != "data (2).txt" || mergedAttachments[1].Name != "data.txt" {
		t.Fatalf("merged attachments = %+v, %v", mergedAttachments, err)
	}

	// NUp report and dropped form warning.
	src, err := pdfedit.Open(makeCatalogPublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	nup, nupReport, err := src.NUpWithReport(pdfedit.NUpOptions{PerSheet: 2, Paper: "A4", Orientation: "portrait"})
	if err != nil {
		t.Fatalf("NUpWithReport: %v", err)
	}
	if nup.PageCount() != 2 || !hasPublicString(nupReport.Preserved, "outlines") {
		t.Fatalf("nup pages=%d report=%+v", nup.PageCount(), nupReport)
	}
	warnedForms := false
	for _, warning := range nupReport.Warnings {
		if warning.Code == pdfedit.OperationWarningForms {
			warnedForms = true
		}
	}
	if !warnedForms {
		t.Fatalf("expected dropped forms warning: %+v", nupReport.Warnings)
	}
	if nupFields, err := nup.FormFields(); err != nil || len(nupFields) != 0 {
		t.Fatalf("nup fields = %+v, %v", nupFields, err)
	}

	// In-place operation report.
	inPlace, err := pdfedit.Open(makeCatalogPublicFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := inPlace.RemovePages([]int{2}); err != nil {
		t.Fatal(err)
	}
	if report := inPlace.OperationReport(); report.Operation != "remove-pages" {
		t.Fatalf("in-place report = %+v", report)
	}
	if err := inPlace.Validate(); err != nil {
		t.Fatalf("in-place Validate: %v", err)
	}
}
