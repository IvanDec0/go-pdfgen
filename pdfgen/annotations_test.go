package pdfgen

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func findAnnotationBodies(t *testing.T, data []byte) []string {
	t.Helper()
	objects := parsePDFObjects(t, data)
	var bodies []string
	for _, obj := range objects {
		if strings.HasPrefix(obj.body, "<< /Type /Annot ") {
			bodies = append(bodies, obj.body)
		}
	}
	return bodies
}

func findAnnotation(t *testing.T, data []byte, subtype, content string) string {
	t.Helper()
	for _, body := range findAnnotationBodies(t, data) {
		if !strings.Contains(body, "/Subtype "+subtype) {
			continue
		}
		if content == "" || strings.Contains(body, content) {
			return body
		}
	}
	t.Fatalf("annotation %s %s not found", subtype, content)
	return ""
}

func TestAnnotationsRenderAllSubtypes(t *testing.T) {
	doc := mustDocument(t, WithUnit(UnitMillimeter), WithDeterministicOutput(true), WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationText, X: 15, Y: 20, Width: 8, Height: 8,
		Contents: "Please review", Title: "Ivan", Subject: "Feedback",
		Icon: "Note", Open: true, Color: RGB(255, 200, 0), Opacity: 0.5,
		BorderWidth: 0.5,
	}); err != nil {
		t.Fatalf("text annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationHighlight, X: 15, Y: 35, Width: 60, Height: 6,
		Contents: "important", Opacity: 0.6,
	}); err != nil {
		t.Fatalf("highlight annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationUnderline, X: 15, Y: 45, Width: 60, Height: 4,
		Color: RGB(20, 90, 200),
	}); err != nil {
		t.Fatalf("underline annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationFreeText, X: 15, Y: 55, Width: 70, Height: 25,
		Contents: "Free text body wraps onto lines", FontSize: 10, BorderWidth: 0.5,
	}); err != nil {
		t.Fatalf("freetext annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationStamp, X: 15, Y: 90, Width: 45, Height: 18,
		Icon: "Approved", Subject: "QA",
	}); err != nil {
		t.Fatalf("stamp annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationFileAttachment, X: 15, Y: 115, Width: 6, Height: 6,
		FileName: "report.csv", FileData: []byte("a,b\n1,2\n"),
	}); err != nil {
		t.Fatalf("file attachment annotation: %v", err)
	}
	if err := doc.AddAnnotation(Annotation{
		Type: AnnotationSquare, X: 30, Y: 115, Width: 25, Height: 15,
		Color: RGB(10, 20, 30), InteriorColor: RGB(240, 240, 200), BorderWidth: 1,
		Contents: "boxed",
	}); err != nil {
		t.Fatalf("square annotation: %v", err)
	}
	if err := doc.AddNote(70, 115, "sticky"); err != nil {
		t.Fatalf("AddNote: %v", err)
	}
	if err := doc.AddHighlight(80, 130, 40, 5, "highlight"); err != nil {
		t.Fatalf("AddHighlight: %v", err)
	}
	data := mustBytes(t, doc)
	bodies := findAnnotationBodies(t, data)
	if len(bodies) != 9 {
		t.Fatalf("annotation count = %d, want 9", len(bodies))
	}

	textAnnot := findAnnotation(t, data, "/Text", "/Contents (Please review)")
	for _, want := range []string{
		"/Contents (Please review)", "/T (Ivan)", "/Subj (Feedback)",
		"/Name /Note", "/Open true", "/CA 0.5",
		"/C [1.000 0.784 0.000]", "/BS", "/F 4", "/NM (annot-",
	} {
		if !strings.Contains(textAnnot, want) {
			t.Errorf("Text annotation missing %q: %s", want, textAnnot)
		}
	}

	highlight := findAnnotation(t, data, "/Highlight", "/Contents (important)")
	for _, want := range []string{"/QuadPoints [", "/C [1.000 0.831 0.000]", "/CA 0.6", "/Contents (important)"} {
		if !strings.Contains(highlight, want) {
			t.Errorf("Highlight annotation missing %q: %s", want, highlight)
		}
	}
	underline := findAnnotation(t, data, "/Underline", "")
	if !strings.Contains(underline, "/C [0.078 0.353 0.784]") {
		t.Errorf("Underline annotation color missing: %s", underline)
	}

	freeText := findAnnotation(t, data, "/FreeText", "")
	for _, want := range []string{"/DA (", "/helv", "/AP << /N", "/Contents (Free text body wraps onto lines)"} {
		// /DA string keeps exact case; /helv check is case-insensitive below.
		if want == "/helv" {
			continue
		}
		if !strings.Contains(freeText, want) {
			t.Errorf("FreeText annotation missing %q: %s", want, freeText)
		}
	}
	if !strings.Contains(freeText, "/DA (/Helv 10 Tf") {
		t.Errorf("FreeText DA missing default font: %s", freeText)
	}
	stamp := findAnnotation(t, data, "/Stamp", "")
	for _, want := range []string{"/Name /Approved", "/Subj (QA)", "/C [0.784 0.000 0.000]", "/AP << /N"} {
		if !strings.Contains(stamp, want) {
			t.Errorf("Stamp annotation missing %q: %s", want, stamp)
		}
	}
	attach := findAnnotation(t, data, "/FileAttachment", "")
	for _, want := range []string{"/Name /Paperclip", "/Contents (report.csv)", "/FS "} {
		if !strings.Contains(attach, want) {
			t.Errorf("FileAttachment annotation missing %q: %s", want, attach)
		}
	}
	filespecFound := false
	for _, obj := range parsePDFObjects(t, data) {
		if strings.Contains(obj.body, "/Type /Filespec") {
			filespecFound = true
			for _, want := range []string{"/F (report.csv)", "/UF (report.csv)", "/EF << /F "} {
				if !strings.Contains(obj.body, want) {
					t.Errorf("Filespec missing %q: %s", want, obj.body)
				}
			}
		}
	}
	if !filespecFound {
		t.Error("embedded attachment Filespec object not found")
	}
	square := findAnnotation(t, data, "/Square", "")
	for _, want := range []string{"/C [0.039 0.078 0.118]", "/IC [0.941 0.941 0.784]", "/BS << /W 2.83465 >>"} {
		if !strings.Contains(square, want) {
			t.Errorf("Square annotation missing %q: %s", want, square)
		}
	}
	note := findAnnotation(t, data, "/Text", "/Contents (sticky)")
	if !strings.Contains(note, "/Name /Comment") {
		t.Errorf("AddNote default icon missing: %s", note)
	}
	addHighlight := findAnnotation(t, data, "/Highlight", "/Contents (highlight)")
	if !strings.Contains(addHighlight, "/QuadPoints [") {
		t.Errorf("AddHighlight quad points missing: %s", addHighlight)
	}

	// Appearance streams and embedded file payload exist.
	streams := pdfStreams(t, data)
	var foundFreeTextAP, foundStampAP, foundAttachment bool
	for _, stream := range streams {
		payload := string(stream.bytes)
		if strings.Contains(payload, "Free text body") && strings.Contains(payload, "/Helv 10 Tf") {
			foundFreeTextAP = true
		}
		if strings.Contains(payload, "(Approved)") && strings.Contains(payload, "/HelvB") {
			foundStampAP = true
		}
		if payload == "a,b\n1,2\n" && strings.Contains(stream.dict, "/EmbeddedFile") {
			foundAttachment = true
		}
	}
	if !foundFreeTextAP || !foundStampAP || !foundAttachment {
		t.Errorf("missing streams: freetextAP=%v stampAP=%v attachment=%v", foundFreeTextAP, foundStampAP, foundAttachment)
	}

	// Catalog exposes an AcroForm with DR for FreeText default appearance.
	objects := parsePDFObjects(t, data)
	foundCatalog, foundAcroForm := false, false
	for _, obj := range objects {
		if strings.Contains(obj.body, "/Type /Catalog") {
			if !strings.Contains(obj.body, "/AcroForm ") {
				t.Errorf("catalog missing AcroForm reference: %s", obj.body)
			}
			foundCatalog = true
		}
		if strings.Contains(obj.body, "/Fields [] /NeedAppearances false /DA (/Helv 12 Tf 0 g) /DR << /Font << /Helv ") {
			foundAcroForm = true
		}
	}
	if !foundCatalog || !foundAcroForm {
		t.Errorf("catalog=%v acroForm=%v", foundCatalog, foundAcroForm)
	}
}

func TestAnnotationValidationAndTargetPage(t *testing.T) {
	cases := []struct {
		name string
		a    Annotation
	}{
		{"bad type", Annotation{Type: "Bogus", Width: 10, Height: 10}},
		{"zero width", Annotation{Type: AnnotationText, Width: 0, Height: 10}},
		{"zero height", Annotation{Type: AnnotationText, Width: 10, Height: 0}},
		{"non-finite coords", Annotation{Type: AnnotationText, X: math.Inf(1), Width: 10, Height: 10}},
		{"bad opacity", Annotation{Type: AnnotationText, Width: 10, Height: 10, Opacity: 1.5}},
		{"negative border", Annotation{Type: AnnotationText, Width: 10, Height: 10, BorderWidth: -1}},
		{"negative font size", Annotation{Type: AnnotationFreeText, Width: 10, Height: 10, FontSize: -2}},
		{"attachment without name", Annotation{Type: AnnotationFileAttachment, Width: 10, Height: 10}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDocument(t)
			if err := d.AddAnnotation(tc.a); !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("AddAnnotation error = %v, want ErrInvalidOption", err)
			}
			if !errors.Is(d.Err(), ErrInvalidOption) {
				t.Fatalf("sticky error = %v", d.Err())
			}
		})
	}

	// Annotations belong to the page that was current when added.
	doc := mustDocument(t, WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddNote(10, 10, "page one"); err != nil {
		t.Fatalf("AddNote page 1: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	if err := doc.AddNote(10, 10, "page two"); err != nil {
		t.Fatalf("AddNote page 2: %v", err)
	}
	data := mustBytes(t, doc)
	pages := 0
	for _, obj := range parsePDFObjects(t, data) {
		if strings.HasPrefix(obj.body, "<< /Type /Page ") && strings.Contains(obj.body, "/Annots [") {
			pages++
		}
	}
	if pages != 2 {
		t.Fatalf("pages with annotations = %d, want 2", pages)
	}
}
