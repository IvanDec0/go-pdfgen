package pdfgen

import (
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func TestTextStateHelpersAndRotatedText(t *testing.T) {
	doc := mustDocument(t, WithDeterministicOutput(true), WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	doc.SetCharSpacing(1.5)
	doc.SetWordSpacing(2)
	doc.SetTextRise(1)
	doc.SetHorzScaling(150)
	doc.SetTextRenderMode(TextRenderFillStroke)
	if doc.GetCharSpacing() != 1.5 || doc.GetWordSpacing() != 2 || doc.GetTextRise() != 1 ||
		doc.GetHorzScaling() != 150 || doc.GetTextRenderMode() != TextRenderFillStroke {
		t.Errorf("text state getters: %v %v %v %v %v",
			doc.GetCharSpacing(), doc.GetWordSpacing(), doc.GetTextRise(), doc.GetHorzScaling(), doc.GetTextRenderMode())
	}
	doc.Text(10, 20, "Hello world")
	doc.TextRotated(10, 40, 45, "Rotated")
	data := mustBytes(t, doc)
	content := string(pageStreams(t, data))
	for _, want := range []string{
		pdfobj.Num(1.5*72/25.4) + " Tc",
		pdfobj.Num(2*72/25.4) + " Tw",
		pdfobj.Num(1*72/25.4) + " Ts",
		"150 Tz",
		"2 Tr",
		" Tm",
		"Rotated",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("page content missing %q:\n%s", want, content)
		}
	}

	// Validation and sticky errors.
	doc2 := mustDocument(t)
	doc2.SetHorzScaling(0)
	if doc2.Err() == nil {
		t.Error("SetHorzScaling(0) must record an error")
	}
	doc3 := mustDocument(t)
	doc3.SetTextRenderMode(TextRenderMode(99))
	if doc3.Err() == nil {
		t.Error("unknown text render mode must record an error")
	}
	doc4 := mustDocument(t)
	if err := doc4.SetPageLayout("Bad"); err == nil || doc4.Err() == nil {
		t.Error("unknown page layout must fail")
	}
	doc5 := mustDocument(t)
	if err := doc5.SetPageMode("Bad"); err == nil || doc5.Err() == nil {
		t.Error("unknown page mode must fail")
	}
	doc6 := mustDocument(t)
	doc6.SetCustomMetadata("", "value")
	if doc6.Err() == nil {
		t.Error("empty custom metadata key must record an error")
	}
}

func TestCustomMetadataViewerPreferencesAndCatalog(t *testing.T) {
	doc := mustDocument(t, WithDeterministicOutput(true), WithCompression(false))
	doc.SetTitle("Catalog test")
	doc.SetCustomMetadata("Department", "Engineering")
	doc.SetCustomMetadata("Campaign", "café")
	doc.SetCustomMetadata("EmptyValue", "")
	if value, ok := doc.GetCustomMetadata("Department"); !ok || value != "Engineering" {
		t.Errorf("GetCustomMetadata = %q, %v", value, ok)
	}
	if err := doc.SetPageLayout(PageLayoutTwoColumnLeft); err != nil {
		t.Fatalf("SetPageLayout: %v", err)
	}
	if err := doc.SetPageMode(PageModeFullScreen); err != nil {
		t.Fatalf("SetPageMode: %v", err)
	}
	doc.SetViewerPreferences(ViewerPreferences{
		HideToolbar: true, FitWindow: true, DisplayDocTitle: true,
		NonFullScreenPageMode: PageModeUseOutlines,
	})
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	doc.Text(10, 20, "Body")
	data := mustBytes(t, doc)
	objects := parsePDFObjects(t, data)
	foundInfo, foundCatalog := false, false
	for _, obj := range objects {
		if strings.Contains(obj.body, "/Producer") {
			foundInfo = true
			for _, want := range []string{
				`/Department (Engineering)`,
				`/EmptyValue ()`,
				`/Campaign <FEFF`,
			} {
				if !strings.Contains(obj.body, want) {
					t.Errorf("info dictionary missing %q: %s", want, obj.body)
				}
			}
		}
		if strings.Contains(obj.body, "/Type /Catalog") {
			foundCatalog = true
			for _, want := range []string{
				"/PageLayout /TwoColumnLeft",
				"/PageMode /FullScreen",
				"/ViewerPreferences << /HideToolbar true /FitWindow true /DisplayDocTitle true /NonFullScreenPageMode /UseOutlines >>",
			} {
				if !strings.Contains(obj.body, want) {
					t.Errorf("catalog missing %q: %s", want, obj.body)
				}
			}
		}
	}
	if !foundInfo || !foundCatalog {
		t.Errorf("PDF missing info=%v catalog=%v", foundInfo, foundCatalog)
	}
}
