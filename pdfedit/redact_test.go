package pdfedit_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func makeRedactPublicFixture(t *testing.T) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	gen.SetTitle("PUBLIC_TITLE_SECRET")
	gen.SetAuthor("PUBLIC_AUTHOR_SENTINEL")
	gen.SetSubject("PUBLIC_SUBJECT_SENTINEL")
	gen.SetKeywords("PUBLIC_KEYWORDS_SENTINEL")
	gen.SetCreator("PUBLIC_CREATOR_SENTINEL")
	gen.SetProducer("PUBLIC_PRODUCER_SENTINEL")
	gen.SetCustomMetadata("Department", "PUBLIC_CUSTOM_SENTINEL")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Public SECRET value")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText, X: 40, Y: 140, Width: 20, Height: 20,
		Contents: "PUBLIC_ANNOT_SECRET", Title: "PUBLIC_ANNOT_AUTHOR",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "PUBLIC_FIELD_SECRET", Type: pdfgen.FormFieldText,
		X: 50, Y: 200, Width: 120, Height: 20, Value: "PUBLIC_FIELD_VALUE_SECRET",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "PUBLIC_ATTACH_SECRET.txt", Description: "PUBLIC_ATTACH_DESC",
		MIMEType: "text/plain", Data: []byte("PUBLIC_ATTACH_CONTENT_SECRET"),
	}); err != nil {
		t.Fatal(err)
	}
	gen.AddBookmark(0, "SECRET public bookmark", 1, 0)
	gen.AddBookmark(0, "Public keep bookmark", 1, 0)
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "KEEP page two")
	base, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfedit.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	xmp := `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:dc="http://purl.org/dc/elements/1.1/"><rdf:Description><dc:title>PUBLIC_XMP_SECRET</dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`
	if err := doc.SetXMP([]byte(xmp)); err != nil {
		t.Fatal(err)
	}
	data, err := doc.Bytes(pdfedit.SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRedactPublicAPI(t *testing.T) {
	data := makeRedactPublicFixture(t)
	opts := pdfedit.RedactOptions{
		Targets: []pdfedit.RedactTarget{{Page: 1, Term: "SECRET"}},
	}
	// Preview first: the document must not be mutated by FindMatches.
	doc, err := pdfedit.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	matches, err := doc.FindMatches(opts)
	if err != nil {
		t.Fatalf("FindMatches: %v", err)
	}
	if len(matches) != 1 || matches[0].Page != 1 || matches[0].Target != 0 ||
		matches[0].EndGlyph-matches[0].StartGlyph != len("SECRET") ||
		matches[0].Bounds.Width() <= 0 || matches[0].Text != "SECRET" {
		t.Fatalf("matches = %+v", matches)
	}
	pagesBefore, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil || pagesBefore[0].Text != "Public SECRET value" {
		t.Fatalf("preview mutated or wrong text: %+v, %v", pagesBefore, err)
	}
	matches, err = pdfedit.FindMatches(data, opts)
	if err != nil || len(matches) != 1 {
		t.Fatalf("package FindMatches = %+v, %v", matches, err)
	}

	out, report, err := pdfedit.Redact(data, opts)
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	outAgain, _, err := pdfedit.Redact(data, opts)
	if err != nil || !bytes.Equal(out, outAgain) {
		t.Fatalf("redaction output is not deterministic: %v", err)
	}
	if report == nil || !report.Verified || !report.Verification.Passed {
		t.Fatalf("report = %+v", report)
	}
	if report.Pages != 2 || report.Targets != 1 || report.GlyphsRemoved != len("SECRET") {
		t.Fatalf("report counts = %+v", report)
	}
	if report.RemovedInfoEntries == 0 || !report.RemovedXMP || report.RemovedAnnotations == 0 ||
		report.RemovedAttachments != 1 || report.RemovedFormFields != 1 || report.OutlinesRemoved != 1 {
		t.Fatalf("sanitization counts = %+v", report)
	}
	for _, sentinel := range []string{
		"SECRET", "PUBLIC_TITLE_SECRET", "PUBLIC_XMP_SECRET", "PUBLIC_ANNOT_SECRET",
		"PUBLIC_FIELD_VALUE_SECRET", "PUBLIC_ATTACH_SECRET.txt", "PUBLIC_ATTACH_CONTENT_SECRET",
		"SECRET public bookmark",
	} {
		if bytes.Contains(out, []byte(sentinel)) {
			t.Fatalf("raw output still contains %q", sentinel)
		}
	}
	reopened, err := pdfedit.Open(out)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.PageCount() != 2 {
		t.Fatalf("page count = %d", reopened.PageCount())
	}
	pages, err := reopened.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if pages[0].Text != "Public  value" || pages[1].Text != "KEEP page two" {
		t.Fatalf("texts = %q / %q", pages[0].Text, pages[1].Text)
	}
	inspection, err := reopened.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Info) != 0 || inspection.HasXMP || inspection.AnnotationCount != 0 ||
		inspection.AttachmentCount != 0 || inspection.HasJavaScript || inspection.FormFieldCount != 0 ||
		inspection.HasStructTreeRoot {
		t.Fatalf("inspection = %+v", inspection)
	}
	bookmarks, err := reopened.Bookmarks()
	if err != nil || len(bookmarks) != 1 || bookmarks[0].Title != "Public keep bookmark" {
		t.Fatalf("bookmarks = %+v, %v", bookmarks, err)
	}
}

func TestRedactPublicRegionAndErrors(t *testing.T) {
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
	gen.Text(50, 100, "REGIONTARGET KEEP")
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := pdfedit.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	start := len("REGIONTARGET")
	bounds := pages[0].Glyphs[0].Bounds()
	for _, g := range pages[0].Glyphs[:start] {
		b := g.Bounds()
		bounds.X1 = min(bounds.X1, b.X1)
		bounds.Y1 = min(bounds.Y1, b.Y1)
		bounds.X2 = max(bounds.X2, b.X2)
		bounds.Y2 = max(bounds.Y2, b.Y2)
	}
	out, report, err := pdfedit.Redact(data, pdfedit.RedactOptions{
		Targets: []pdfedit.RedactTarget{{Page: 1, Rect: &bounds}},
	})
	if err != nil {
		t.Fatalf("Redact region: %v", err)
	}
	if !report.Verified || report.GlyphsRemoved != len("REGIONTARGET") {
		t.Fatalf("report = %+v", report)
	}
	reopened, err := pdfedit.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	pages, _ = reopened.ExtractText(pdfedit.TextOptions{})
	if strings.Contains(pages[0].Text, "REGIONTARGET") || !strings.Contains(pages[0].Text, "KEEP") {
		t.Fatalf("text = %q", pages[0].Text)
	}

	if out, _, err := pdfedit.Redact(data, pdfedit.RedactOptions{}); !errors.Is(err, pdfedit.ErrRedactInvalidTarget) || out != nil {
		t.Fatalf("empty targets = %q, %v", out, err)
	}
	if out, _, err := pdfedit.Redact(data, pdfedit.RedactOptions{
		Targets: []pdfedit.RedactTarget{{Page: 1, Term: "KEEP", Regex: "KEEP"}},
	}); !errors.Is(err, pdfedit.ErrRedactInvalidTarget) || out != nil {
		t.Fatalf("multi-field target = %q, %v", out, err)
	}
}

func ExampleRedact() {
	gen, err := pdfgen.New(pdfgen.WithUnit(pdfgen.UnitPoint), pdfgen.WithDeterministicOutput(true))
	if err != nil {
		panic(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	if err := gen.AddPage(); err != nil {
		panic(err)
	}
	gen.Text(50, 100, "Hello SECRET world")
	data, err := gen.Bytes()
	if err != nil {
		panic(err)
	}
	redacted, report, err := pdfedit.Redact(data, pdfedit.RedactOptions{
		Targets: []pdfedit.RedactTarget{{Page: 1, Term: "SECRET"}},
	})
	if err != nil {
		panic(err)
	}
	doc, err := pdfedit.Open(redacted)
	if err != nil {
		panic(err)
	}
	pages, err := doc.ExtractText(pdfedit.TextOptions{})
	if err != nil {
		panic(err)
	}
	fmt.Println(report.Verified, pages[0].Text)
	// Output: true Hello  world
}

func FuzzRedact(f *testing.F) {
	gen, err := pdfgen.New(pdfgen.WithUnit(pdfgen.UnitPoint), pdfgen.WithDeterministicOutput(true))
	if err == nil {
		_ = gen.SetFont("Helvetica", "", 12)
		_ = gen.AddPage()
		gen.Text(50, 100, "Hello SECRET")
		gen.Text(50, 130, "Second line")
		if data, err := gen.Bytes(); err == nil {
			f.Add(data)
		}
	}
	f.Add([]byte("%PDF-1.4\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 32<<10 {
			return
		}
		out, report, err := pdfedit.Redact(data, pdfedit.RedactOptions{
			Targets:  []pdfedit.RedactTarget{{Page: 1, Term: "SECRET"}},
			MaxPages: 16, MaxTargets: 16, MaxGlyphs: 20000,
			MaxContentBytes: 1 << 20, MaxTokens: 100000, MaxFormDepth: 8,
			MaxImagePixels: 1 << 20, MaxImageBytes: 1 << 20,
		})
		if err != nil {
			if out != nil {
				t.Fatalf("non-nil output with error: %v", err)
			}
			return
		}
		if report == nil || !report.Verified || len(out) == 0 {
			t.Fatalf("success without verified report: %+v", report)
		}
	})
}

func BenchmarkRedactMultiPage(b *testing.B) {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		b.Fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		b.Fatal(err)
	}
	for page := 1; page <= 6; page++ {
		if err := gen.AddPage(); err != nil {
			b.Fatal(err)
		}
		for line := 0; line < 12; line++ {
			gen.Text(50, 100+float64(line)*18, "The quick brown fox jumps over the lazy dog SECRET 0123456789")
		}
	}
	data, err := gen.Bytes()
	if err != nil {
		b.Fatal(err)
	}
	opts := pdfedit.RedactOptions{Targets: []pdfedit.RedactTarget{{Page: 0, Term: "SECRET"}}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, report, err := pdfedit.Redact(data, opts)
		if err != nil || report == nil || !report.Verified || len(out) == 0 {
			b.Fatalf("redact: %v", err)
		}
	}
}
