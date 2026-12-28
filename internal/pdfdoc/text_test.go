package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

const (
	testPageWidth  = 595.28
	testPageHeight = 841.89
)

func newPointPDF(t testing.TB) *pdfgen.Document {
	t.Helper()
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	return doc
}

func mustBytes(t testing.TB, doc *pdfgen.Document) []byte {
	t.Helper()
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("pdfgen Bytes: %v", err)
	}
	return data
}

func baseCorePDF(t *testing.T, pages int) []byte {
	t.Helper()
	doc := newPointPDF(t)
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	for i := 0; i < pages; i++ {
		if err := doc.AddPage(); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
	}
	return mustBytes(t, doc)
}

func firstFontName(t *testing.T, doc *Document, pageNumber int) string {
	t.Helper()
	page, err := doc.Page(pageNumber)
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	resources := page.Resources
	if resources == nil {
		if obj, ok := page.Dict.Get("Resources"); ok {
			if resolved, err := doc.file.Resolve(obj); err == nil {
				resources, _ = resolved.(pdfcore.Dict)
			}
		}
	}
	fontObj, ok := resources.Get("Font")
	if !ok {
		t.Fatal("page has no Font resources")
	}
	resolved, err := doc.file.Resolve(fontObj)
	if err != nil {
		t.Fatalf("resolve Font: %v", err)
	}
	fonts, ok := resolved.(pdfcore.Dict)
	if !ok {
		t.Fatal("Font resources are not a dictionary")
	}
	names := make([]string, 0, len(fonts))
	for name := range fonts {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 0 {
		t.Fatal("Font resources are empty")
	}
	return names[0]
}

func appendFontContent(t *testing.T, base []byte, pageNumber int, build func(fontName string) string) []byte {
	t.Helper()
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	fontName := firstFontName(t, doc, pageNumber)
	page, err := doc.Page(pageNumber)
	if err != nil {
		t.Fatalf("Page: %v", err)
	}
	if err := doc.appendContent(page, []byte(build(fontName)), true); err != nil {
		t.Fatalf("appendContent: %v", err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	return out
}

func extractAll(t *testing.T, data []byte) []PageText {
	t.Helper()
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatalf("ExtractText: %v", err)
	}
	return pages
}

func assertNear(t *testing.T, label string, got, want, tolerance float64) {
	t.Helper()
	if math.Abs(got-want) > tolerance {
		t.Errorf("%s = %.6f, want %.6f (tol %.6f)", label, got, want, tolerance)
	}
}

func TestExtractSimpleCoreTextAndGeometry(t *testing.T) {
	doc := newPointPDF(t)
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	const text = "Hello, PDF!"
	doc.Text(50, 100, text)
	pages := extractAll(t, mustBytes(t, doc))
	if len(pages) != 1 {
		t.Fatalf("pages = %d", len(pages))
	}
	pt := pages[0]
	if pt.Page != 1 || pt.Text != text {
		t.Fatalf("page = %d text = %q", pt.Page, pt.Text)
	}
	if len(pt.Glyphs) != len(text) {
		t.Fatalf("glyph count = %d, want %d", len(pt.Glyphs), len(text))
	}
	if len(pt.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", pt.Warnings)
	}
	var joined strings.Builder
	for _, g := range pt.Glyphs {
		joined.WriteString(g.Text)
	}
	if joined.String() != text {
		t.Fatalf("joined glyphs = %q", joined.String())
	}
	first := pt.Glyphs[0]
	if first.Text != "H" {
		t.Fatalf("first glyph = %q", first.Text)
	}
	baseline := testPageHeight - 100
	wantWidth := 0.722 * 12
	wantDescent := -0.207 * 12
	wantAscent := 0.718 * 12
	assertNear(t, "quad[0].X", first.Quad[0].X, 50, 1e-3)
	assertNear(t, "quad[0].Y", first.Quad[0].Y, baseline+wantDescent, 1e-3)
	assertNear(t, "quad[1].X", first.Quad[1].X, 50+wantWidth, 1e-3)
	assertNear(t, "quad[1].Y", first.Quad[1].Y, baseline+wantDescent, 1e-3)
	assertNear(t, "quad[2].X", first.Quad[2].X, 50+wantWidth, 1e-3)
	assertNear(t, "quad[2].Y", first.Quad[2].Y, baseline+wantAscent, 1e-3)
	assertNear(t, "quad[3].X", first.Quad[3].X, 50, 1e-3)
	assertNear(t, "quad[3].Y", first.Quad[3].Y, baseline+wantAscent, 1e-3)
	assertNear(t, "width", first.Width, wantWidth, 1e-3)
	assertNear(t, "size", first.Size, 12, 1e-3)
	bounds := first.Bounds()
	assertNear(t, "bounds.X1", bounds.X1, 50, 1e-3)
	assertNear(t, "bounds.Y1", bounds.Y1, baseline+wantDescent, 1e-3)
	assertNear(t, "bounds.X2", bounds.X2, 50+wantWidth, 1e-3)
	assertNear(t, "bounds.Y2", bounds.Y2, baseline+wantAscent, 1e-3)
	secondBaselineX := pt.Glyphs[1].Quad[0].X
	assertNear(t, "second glyph x", secondBaselineX, 50+wantWidth, 1e-3)
}

func TestExtractTJQuotesLeadingAndTD(t *testing.T) {
	base := baseCorePDF(t, 1)
	content := func(font string) string {
		return fmt.Sprintf(`BT
/%s 10 Tf
15 TL
1 0 0 1 40 700 Tm
(First) Tj
(Second) '
20 3 (Third space) "
20 -25 TD
(Fifth) Tj
(Sixth) '
ET
BT /%s 12 Tf 0 Tc 0 Tw 1 0 0 1 100 500 Tm [(A) 250 (V)] TJ ET`, font, font)
	}
	data := appendFontContent(t, base, 1, content)
	pages := extractAll(t, data)
	pt := pages[0]
	if len(pt.Warnings) != 0 {
		t.Fatalf("warnings = %+v", pt.Warnings)
	}
	const quoteText = "FirstSecondThird spaceFifthSixth"
	if !strings.HasPrefix(pt.Text, quoteText) || !strings.HasSuffix(pt.Text, "AV") {
		t.Fatalf("text = %q", pt.Text)
	}
	prefix := pt.Glyphs[:len(quoteText)]
	var joined strings.Builder
	for _, g := range prefix {
		joined.WriteString(g.Text)
	}
	if joined.String() != quoteText {
		t.Fatalf("quote glyphs = %q", joined.String())
	}
	baselineY := func(g Glyph) float64 { return g.Quad[0].Y - (-0.207 * 10) }
	wantLines := []struct {
		index int
		text  string
		x, y  float64
	}{
		{0, "First", 40, 700},
		{len("First"), "Second", 40, 685},
		{len("FirstSecond"), "Third space", 40, 670},
		{len("FirstSecondThird space"), "Fifth", 60, 645},
		{len("FirstSecondThird spaceFifth"), "Sixth", 60, 620},
	}
	for _, line := range wantLines {
		g := prefix[line.index]
		if g.Text != string(line.text[0]) {
			t.Errorf("line %q first glyph = %q", line.text, g.Text)
		}
		assertNear(t, line.text+" x", g.Quad[0].X, line.x, 1e-3)
		assertNear(t, line.text+" baseline y", baselineY(g), line.y, 1e-3)
	}

	a := pt.Glyphs[len(quoteText)]
	v := pt.Glyphs[len(quoteText)+1]
	if a.Text != "A" || v.Text != "V" {
		t.Fatalf("TJ glyphs = %q %q", a.Text, v.Text)
	}
	assertNear(t, "TJ A x", a.Quad[0].X, 100, 1e-3)
	assertNear(t, "TJ V x", v.Quad[0].X, 100+0.667*12-250.0/1000*12, 1e-3)
}

func TestExtractTextStateOperators(t *testing.T) {
	base := baseCorePDF(t, 1)
	content := func(font string) string {
		return fmt.Sprintf(`BT /%s 10 Tf 1 0 0 1 100 500 Tm 5 Tc 20 Tw 50 Tz 12 Ts (A B) Tj ET`, font)
	}
	pt := extractAll(t, appendFontContent(t, base, 1, content))[0]
	if pt.Text != "A B" || len(pt.Glyphs) != 3 {
		t.Fatalf("text = %q glyphs = %d", pt.Text, len(pt.Glyphs))
	}
	gA, gSpace, gB := pt.Glyphs[0], pt.Glyphs[1], pt.Glyphs[2]
	if gA.Text != "A" || gSpace.Text != " " || gB.Text != "B" {
		t.Fatalf("glyphs = %q %q %q", gA.Text, gSpace.Text, gB.Text)
	}
	const ts = 12.0
	const size = 10.0
	wantABottom := 500 + ts + -0.207*size
	wantATop := 500 + ts + 0.718*size
	assertNear(t, "A left", gA.Quad[0].X, 100, 1e-3)
	assertNear(t, "A bottom", gA.Quad[0].Y, wantABottom, 1e-3)
	assertNear(t, "A top", gA.Quad[2].Y, wantATop, 1e-3)
	assertNear(t, "A width", gA.Width, 0.667*size*0.5, 1e-3)
	assertNear(t, "A size", gA.Size, size, 1e-3)
	advanceA := (0.667*size + 5 + 0) * 0.5
	advanceSpace := (0.278*size + 5 + 20) * 0.5
	assertNear(t, "space x", gSpace.Quad[0].X, 100+advanceA, 1e-3)
	assertNear(t, "space width", gSpace.Width, 0.278*size*0.5, 1e-3)
	assertNear(t, "B x", gB.Quad[0].X, 100+advanceA+advanceSpace, 1e-3)
	assertNear(t, "B bottom", gB.Quad[0].Y, wantABottom, 1e-3)
}

func TestExtractRotatedText(t *testing.T) {
	t.Run("Tm via pdfgen TextRotated", func(t *testing.T) {
		doc := newPointPDF(t)
		if err := doc.SetFont("Helvetica", "", 12); err != nil {
			t.Fatal(err)
		}
		if err := doc.AddPage(); err != nil {
			t.Fatal(err)
		}
		doc.TextRotated(100, 200, 30, "AB")
		pt := extractAll(t, mustBytes(t, doc))[0]
		if pt.Text != "AB" || len(pt.Glyphs) != 2 {
			t.Fatalf("text = %q glyphs = %d", pt.Text, len(pt.Glyphs))
		}
		a := pt.Glyphs[0]
		dx := a.Quad[1].X - a.Quad[0].X
		dy := a.Quad[1].Y - a.Quad[0].Y
		angle := math.Atan2(dy, dx) * 180 / math.Pi
		assertNear(t, "angle", angle, 30, 1e-2)
		assertNear(t, "width", math.Hypot(dx, dy), 0.667*12, 1e-2)
		baselineX, baselineY := 100.0, testPageHeight-200
		rad := 30 * math.Pi / 180
		upX, upY := -math.Sin(rad), math.Cos(rad)
		descent := -0.207 * 12
		assertNear(t, "quad[0].X", a.Quad[0].X, baselineX+descent*upX, 1e-2)
		assertNear(t, "quad[0].Y", a.Quad[0].Y, baselineY+descent*upY, 1e-2)
		assertNear(t, "size", a.Size, 12, 1e-2)
	})

	t.Run("cm rotation", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		content := func(font string) string {
			return fmt.Sprintf(`q 0 1 -1 0 300 200 cm BT /%s 10 Tf 1 0 0 1 0 100 Tm (CD) Tj ET Q`, font)
		}
		pt := extractAll(t, appendFontContent(t, base, 1, content))[0]
		if pt.Text != "CD" || len(pt.Glyphs) != 2 {
			t.Fatalf("text = %q glyphs = %d", pt.Text, len(pt.Glyphs))
		}
		c := pt.Glyphs[0]
		dx := c.Quad[1].X - c.Quad[0].X
		dy := c.Quad[1].Y - c.Quad[0].Y
		angle := math.Atan2(dy, dx) * 180 / math.Pi
		assertNear(t, "angle", angle, 90, 1e-2)
		assertNear(t, "width", math.Hypot(dx, dy), 0.722*10, 1e-2)
		assertNear(t, "C x", c.Quad[0].X, 200+2.07, 1e-2)
		assertNear(t, "C y", c.Quad[0].Y, 200, 1e-2)
		assertNear(t, "C size", c.Size, 10, 1e-2)
	})
}

func TestExtractEmbeddedTTFText(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatalf("read test font: %v", err)
	}
	doc := newPointPDF(t)
	if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		t.Fatalf("AddUTF8FontFromBytes: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetFont("Noto", "", 12); err != nil {
		t.Fatal(err)
	}
	const text = "Café — ñandú"
	doc.Text(50, 100, text)
	pages := extractAll(t, mustBytes(t, doc))
	pt := pages[0]
	if pt.Text != text {
		t.Fatalf("text = %q, want %q", pt.Text, text)
	}
	if len(pt.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", pt.Warnings)
	}
	if len(pt.Glyphs) != utf8.RuneCountInString(text) {
		t.Fatalf("glyph count = %d, want %d", len(pt.Glyphs), utf8.RuneCountInString(text))
	}
	first := pt.Glyphs[0]
	if first.Text != "C" {
		t.Fatalf("first glyph = %q", first.Text)
	}
	assertNear(t, "first x", first.Quad[0].X, 50, 1e-2)
	assertNear(t, "first size", first.Size, 12, 1e-2)
	assertNear(t, "second x", pt.Glyphs[1].Quad[0].X, 50+first.Width, 1e-2)
	for i, g := range pt.Glyphs {
		if g.Width <= 0 {
			t.Errorf("glyph %d (%q) width = %v", i, g.Text, g.Width)
		}
		if g.Size <= 0 {
			t.Errorf("glyph %d (%q) size = %v", i, g.Text, g.Size)
		}
	}
}

func mutateFontDict(t *testing.T, data []byte, mutate func(dict pdfcore.Dict)) []byte {
	t.Helper()
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	page, err := doc.Page(1)
	if err != nil {
		t.Fatal(err)
	}
	resources := page.Resources
	if resources == nil {
		if obj, ok := page.Dict.Get("Resources"); ok {
			if resolved, err := doc.file.Resolve(obj); err == nil {
				resources, _ = resolved.(pdfcore.Dict)
			}
		}
	}
	fontObj, ok := resources.Get("Font")
	if !ok {
		t.Fatal("page has no Font resource")
	}
	resolved, err := doc.file.Resolve(fontObj)
	if err != nil {
		t.Fatal(err)
	}
	fonts, ok := resolved.(pdfcore.Dict)
	if !ok {
		t.Fatal("Font resource is not a dict")
	}
	for name, entry := range fonts {
		fontDict, ok := doc.resolveFontEntry(entry)
		if !ok {
			continue
		}
		mutate(fontDict)
		if ref, ok := entry.(pdfcore.Ref); ok {
			doc.file.SetObject(ref.Num, fontDict)
		} else {
			fonts[name] = fontDict
		}
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	return out
}

func TestExtractMissingToUnicodeFallsBackWithWarning(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	doc := newPointPDF(t)
	if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		t.Fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := doc.SetFont("Noto", "", 12); err != nil {
		t.Fatal(err)
	}
	const text = "Café ñandú"
	doc.Text(50, 100, text)
	data := mutateFontDict(t, mustBytes(t, doc), func(font pdfcore.Dict) {
		if subtype, _ := font.NameValue("Subtype"); subtype == "Type0" {
			delete(font, "ToUnicode")
		}
	})
	pt := extractAll(t, data)[0]
	if pt.Text != text {
		t.Fatalf("fallback text = %q, want %q", pt.Text, text)
	}
	found := false
	for _, warning := range pt.Warnings {
		if warning.Code == TextWarningMissingToUnicode {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing warning %q; got %+v", TextWarningMissingToUnicode, pt.Warnings)
	}
}

func TestExtractType3WarnsAndSkips(t *testing.T) {
	doc := newPointPDF(t)
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	doc.Text(50, 100, "should be skipped")
	data := mutateFontDict(t, mustBytes(t, doc), func(font pdfcore.Dict) {
		font["Subtype"] = pdfcore.Name("Type3")
	})
	pt := extractAll(t, data)[0]
	if pt.Text != "" || len(pt.Glyphs) != 0 {
		t.Fatalf("Type3 produced glyphs: text=%q glyphs=%d", pt.Text, len(pt.Glyphs))
	}
	found := false
	for _, warning := range pt.Warnings {
		if warning.Code == TextWarningType3Font {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing warning %q; got %+v", TextWarningType3Font, pt.Warnings)
	}
}

func TestExtractFormXObjectTextAndMatrix(t *testing.T) {
	base := baseCorePDF(t, 1)
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	page, err := doc.Page(1)
	if err != nil {
		t.Fatal(err)
	}
	fontName := firstFontName(t, doc, 1)
	resources, err := doc.ensureResources(page)
	if err != nil {
		t.Fatal(err)
	}
	fontObj, ok := resources.Get("Font")
	if !ok {
		t.Fatal("missing font resource")
	}
	resolvedFonts, err := doc.file.Resolve(fontObj)
	if err != nil {
		t.Fatal(err)
	}
	fonts, ok := resolvedFonts.(pdfcore.Dict)
	if !ok {
		t.Fatal("font resource is not a dict")
	}
	fontEntry := fonts[fontName]
	formContent := fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 10 20 Tm (Form text) Tj ET", fontName)
	form := &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":     pdfcore.Name("XObject"),
			"Subtype":  pdfcore.Name("Form"),
			"FormType": pdfcore.Int(1),
			"BBox":     pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(200), pdfcore.Int(100)},
			"Matrix":   pdfcore.Array{pdfcore.Real(2), pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(2), pdfcore.Real(50), pdfcore.Real(100)},
			"Resources": pdfcore.Dict{
				"Font": pdfcore.Dict{fontName: fontEntry},
			},
		},
		Data: []byte(formContent),
	}
	formRef := doc.file.AddObject(form)
	xobjects, err := doc.ensureResourceSubdict(page, "XObject")
	if err != nil {
		t.Fatal(err)
	}
	formName := uniqueResourceName(xobjects, "Fm")
	xobjects[formName] = formRef
	if err := doc.appendContent(page, []byte(fmt.Sprintf("q /%s Do Q", formName)), true); err != nil {
		t.Fatal(err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pt := extractAll(t, out)[0]
	if pt.Text != "Form text" {
		t.Fatalf("form text = %q", pt.Text)
	}
	if len(pt.Warnings) != 0 {
		t.Fatalf("form warnings: %+v", pt.Warnings)
	}
	first := pt.Glyphs[0]
	if first.Text != "F" {
		t.Fatalf("first glyph = %q", first.Text)
	}
	assertNear(t, "form F x", first.Quad[0].X, 50+2*10, 1e-2)
	assertNear(t, "form F bottom", first.Quad[0].Y, 100+2*20-0.207*12*2, 1e-2)
	assertNear(t, "form F width", first.Width, 0.611*12*2, 1e-2)
	assertNear(t, "form F size", first.Size, 24, 1e-2)
}

func TestExtractFormXObjectCycleAndDepthWarnings(t *testing.T) {
	base := baseCorePDF(t, 1)
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := doc.Page(1)
	fontName := firstFontName(t, doc, 1)
	resources, err := doc.ensureResources(page)
	if err != nil {
		t.Fatal(err)
	}
	fontObj, _ := resources.Get("Font")
	fontsObj, _ := doc.file.Resolve(fontObj)
	fonts := fontsObj.(pdfcore.Dict)
	fontEntry := fonts[fontName]
	xobjects, err := doc.ensureResourceSubdict(page, "XObject")
	if err != nil {
		t.Fatal(err)
	}
	formName := uniqueResourceName(xobjects, "Fm")
	formResources := pdfcore.Dict{
		"Font":    pdfcore.Dict{fontName: fontEntry},
		"XObject": pdfcore.Dict{formName: pdfcore.Ref{Num: 0}}, // patched below
	}
	form := &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":      pdfcore.Name("XObject"),
			"Subtype":   pdfcore.Name("Form"),
			"BBox":      pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(100), pdfcore.Int(100)},
			"Resources": formResources,
		},
		Data: []byte(fmt.Sprintf("/%s Do", formName)),
	}
	formRef := doc.file.AddObject(form)
	childForms := formResources["XObject"].(pdfcore.Dict)
	childForms[formName] = formRef
	xobjects[formName] = formRef
	if err := doc.appendContent(page, []byte(fmt.Sprintf("q /%s Do Q", formName)), true); err != nil {
		t.Fatal(err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pt := extractAll(t, out)[0]
	foundCycle := false
	for _, warning := range pt.Warnings {
		if warning.Code == TextWarningFormCycle {
			foundCycle = true
		}
	}
	if !foundCycle {
		t.Fatalf("expected form cycle warning, got %+v", pt.Warnings)
	}
}

func TestExtractPageSelectionAndLimits(t *testing.T) {
	doc := newPointPDF(t)
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		if err := doc.AddPage(); err != nil {
			t.Fatal(err)
		}
		doc.Text(50, 100, fmt.Sprintf("Page %d", i))
	}
	data := mustBytes(t, doc)
	opened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	all, err := opened.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("all pages = %d", len(all))
	}
	for i, pageText := range all {
		want := fmt.Sprintf("Page %d", i+1)
		if pageText.Page != i+1 || pageText.Text != want {
			t.Errorf("page %d = %+v", i+1, pageText)
		}
	}
	selected, err := opened.ExtractText(TextOptions{Pages: []int{3, 1}})
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 2 || selected[0].Page != 3 || selected[1].Page != 1 {
		t.Fatalf("selected = %+v", selected)
	}
	if selected[0].Text != "Page 3" || selected[1].Text != "Page 1" {
		t.Fatalf("selected text = %q %q", selected[0].Text, selected[1].Text)
	}
	single, err := opened.ExtractPageText(2, TextOptions{Pages: []int{1}})
	if err != nil || single.Page != 2 || single.Text != "Page 2" {
		t.Fatalf("single = %+v, %v", single, err)
	}
	for _, pages := range [][]int{{0}, {4}, {1, 1}} {
		if _, err := opened.ExtractText(TextOptions{Pages: pages}); !errors.Is(err, ErrInvalidPage) {
			t.Errorf("Pages %v err = %v, want ErrInvalidPage", pages, err)
		}
	}

	if _, err := opened.ExtractText(TextOptions{MaxGlyphs: 3}); !errors.Is(err, ErrTextLimit) {
		t.Errorf("MaxGlyphs err = %v, want ErrTextLimit", err)
	}
	if _, err := opened.ExtractText(TextOptions{MaxContentBytes: 4}); !errors.Is(err, ErrTextLimit) {
		t.Errorf("MaxContentBytes err = %v, want ErrTextLimit", err)
	}
	if _, err := opened.ExtractText(TextOptions{MaxTokens: 2}); !errors.Is(err, ErrTextLimit) {
		t.Errorf("MaxTokens err = %v, want ErrTextLimit", err)
	}
}

func TestParseToUnicodeCMap(t *testing.T) {
	cmapData := []byte(`/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def
/CMapName /Test-UCS def
/CMapType 2 def
2 begincodespacerange
<00> <7F>
<8140> <9FFC>
endcodespacerange
2 beginbfchar
<41> <0041>
<01> <D83DDE00>
endbfchar
2 beginbfrange
<50> <52> <0061>
<0003> <0005> [<0041> <00E9> <D83DDE01>]
endbfrange
endcmap
CMapName currentdict /CMap defineresource pop
end
end`)
	cm, err := parseToUnicodeCMap(cmapData)
	if err != nil {
		t.Fatalf("parseCMap: %v", err)
	}
	checks := []struct {
		length int
		code   uint32
		want   string
	}{
		{1, 0x41, "A"},
		{1, 0x01, "😀"},
		{1, 0x50, "a"},
		{1, 0x51, "b"},
		{1, 0x52, "c"},
		{2, 0x0003, "A"},
		{2, 0x0004, "é"},
		{2, 0x0005, "😁"},
	}
	for _, tc := range checks {
		got, ok := cm.lookup(tc.length, tc.code)
		if !ok || got != tc.want {
			t.Errorf("lookup(%d, %#x) = %q, %v; want %q", tc.length, tc.code, got, ok, tc.want)
		}
	}
	if _, ok := cm.lookup(1, 0x99); ok {
		t.Error("unmapped code should not resolve")
	}
	length, value, matched := cm.splitCode([]byte{0x41}, 0, 2)
	if length != 1 || value != 0x41 || !matched {
		t.Errorf("split 0x41 = %d %#x %v", length, value, matched)
	}
	length, value, matched = cm.splitCode([]byte{0x81, 0x41}, 0, 2)
	if length != 2 || value != 0x8141 || !matched {
		t.Errorf("split 0x8141 = %d %#x %v", length, value, matched)
	}
	length, value, matched = cm.splitCode([]byte{0xA0, 0x41}, 0, 2)
	if length != 2 || value != 0xA041 || matched {
		t.Errorf("split fallback = %d %#x %v", length, value, matched)
	}
}

func FuzzParseToUnicodeCMap(f *testing.F) {
	f.Add([]byte(`1 begincodespacerange <0000> <FFFF> endcodespacerange`))
	f.Add([]byte(`1 beginbfchar <01> <D83DDE00> endbfchar`))
	f.Add([]byte(`1 beginbfrange <0000> <0005> [<0041> <0042>] endbfrange`))
	f.Add([]byte(`1 beginbfrange <0000> <FFFF> <0000> endbfrange`))
	f.Add([]byte(`beginbfchar <`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		cm, err := parseToUnicodeCMap(data)
		if err != nil {
			return
		}
		if cm == nil {
			t.Fatal("nil cmap without error")
		}
		for i, length := range cm.lengths {
			if length <= 0 || length > 4 {
				t.Fatalf("invalid length %d", length)
			}
			if i > 0 && cm.lengths[i-1] >= length {
				t.Fatalf("lengths not sorted: %v", cm.lengths)
			}
		}
	})
}

var benchmarkExtractSink []PageText

func BenchmarkExtractTextMultiPage(b *testing.B) {
	fontData, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		b.Fatal(err)
	}
	doc := newPointPDF(b)
	if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		b.Fatal(err)
	}
	for page := 1; page <= 6; page++ {
		if err := doc.AddPage(); err != nil {
			b.Fatal(err)
		}
		if page%3 == 0 {
			if err := doc.SetFont("Noto", "", 12); err != nil {
				b.Fatal(err)
			}
			doc.Text(50, 80, "Embedded Unicode text: café, ñandú, über — page paragraph")
		} else {
			if err := doc.SetFont("Helvetica", "", 12); err != nil {
				b.Fatal(err)
			}
		}
		for line := 0; line < 12; line++ {
			doc.Text(50, 120+float64(line)*18, "The quick brown fox jumps over the lazy dog 0123456789")
		}
	}
	data, err := doc.Bytes()
	if err != nil {
		b.Fatal(err)
	}
	opened, err := Open(data, OpenOptions{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pages, err := opened.ExtractText(TextOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if len(pages) == 0 {
			b.Fatal("no pages extracted")
		}
		benchmarkExtractSink = pages
	}
}

func TestExtractSimpleEncodingVariants(t *testing.T) {
	t.Run("Differences", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		data := mutateFontDict(t, base, func(font pdfcore.Dict) {
			font["Encoding"] = pdfcore.Dict{
				"BaseEncoding": pdfcore.Name("WinAnsiEncoding"),
				"Differences": pdfcore.Array{
					pdfcore.Int(65), pdfcore.Name("eacute"), pdfcore.Name("Euro"),
				},
			}
		})
		content := func(font string) string {
			return fmt.Sprintf(`BT /%s 12 Tf 1 0 0 1 50 500 Tm (AB) Tj ET`, font)
		}
		pt := extractAll(t, appendFontContent(t, data, 1, content))[0]
		if pt.Text != "é€" {
			t.Fatalf("Differences text = %q", pt.Text)
		}
	})
	t.Run("StandardEncoding", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		data := mutateFontDict(t, base, func(font pdfcore.Dict) {
			delete(font, "Encoding")
		})
		raw := string([]byte{0x27, 0x60})
		content := func(font string) string {
			return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 500 Tm (%s) Tj ET", font, raw)
		}
		pt := extractAll(t, appendFontContent(t, data, 1, content))[0]
		if pt.Text != "\u2019\u2018" {
			t.Fatalf("StandardEncoding text = %q", pt.Text)
		}
	})
	t.Run("MacRomanEncoding", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		data := mutateFontDict(t, base, func(font pdfcore.Dict) {
			font["Encoding"] = pdfcore.Name("MacRomanEncoding")
		})
		raw := string([]byte{0x8E, 0xDB})
		content := func(font string) string {
			return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 500 Tm (%s) Tj ET", font, raw)
		}
		pt := extractAll(t, appendFontContent(t, data, 1, content))[0]
		if pt.Text != "é€" {
			t.Fatalf("MacRoman text = %q", pt.Text)
		}
	})
}

func TestCIDWidthFormsAndDescriptorMetrics(t *testing.T) {
	doc := New()
	lf := &loadedFont{defaultWidth: 1000}
	widths := pdfcore.Array{
		pdfcore.Int(10), pdfcore.Array{pdfcore.Real(600), pdfcore.Real(700)},
		pdfcore.Int(20), pdfcore.Int(25), pdfcore.Real(800),
	}
	doc.parseCIDWidths(widths, lf)
	checks := []struct {
		cid  uint32
		want float64
	}{
		{9, 1000}, {10, 600}, {11, 700}, {12, 1000}, {20, 800}, {25, 800}, {26, 1000},
	}
	for _, tc := range checks {
		if got := lf.widthForCID(tc.cid); got != tc.want {
			t.Errorf("widthForCID(%d) = %v, want %v", tc.cid, got, tc.want)
		}
	}
	desc := pdfcore.Dict{
		"FontBBox":     pdfcore.Array{pdfcore.Int(0), pdfcore.Int(-300), pdfcore.Int(1000), pdfcore.Int(900)},
		"MissingWidth": pdfcore.Real(444),
	}
	lf.ascent, lf.descent = 800, -200
	doc.applyFontDescriptor(desc, lf)
	if lf.ascent != 900 || lf.descent != -300 || lf.missingWidth != 444 {
		t.Fatalf("descriptor metrics = ascent %v descent %v missing %v", lf.ascent, lf.descent, lf.missingWidth)
	}
}

func TestExtractNestedFormDepthLimit(t *testing.T) {
	base := baseCorePDF(t, 1)
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	page, _ := doc.Page(1)
	fontName := firstFontName(t, doc, 1)
	resources, err := doc.ensureResources(page)
	if err != nil {
		t.Fatal(err)
	}
	fontObj, _ := resources.Get("Font")
	fontsObj, _ := doc.file.Resolve(fontObj)
	fontEntry := fontsObj.(pdfcore.Dict)[fontName]
	makeForm := func(content string, extraResources pdfcore.Dict) (pdfcore.Ref, pdfcore.Dict) {
		formRes := pdfcore.Dict{"Font": pdfcore.Dict{fontName: fontEntry}}
		for k, v := range extraResources {
			formRes[k] = v
		}
		stream := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type":      pdfcore.Name("XObject"),
				"Subtype":   pdfcore.Name("Form"),
				"BBox":      pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(100), pdfcore.Int(100)},
				"Resources": formRes,
			},
			Data: []byte(content),
		}
		return doc.file.AddObject(stream), formRes
	}
	formC, _ := makeForm(fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 10 10 Tm (C) Tj ET", fontName), nil)
	formB, _ := makeForm("/FmC Do", pdfcore.Dict{"XObject": pdfcore.Dict{"FmC": formC}})
	formA, _ := makeForm("/FmB Do", pdfcore.Dict{"XObject": pdfcore.Dict{"FmB": formB}})
	xobjects, err := doc.ensureResourceSubdict(page, "XObject")
	if err != nil {
		t.Fatal(err)
	}
	xobjects["FmA"] = formA
	if err := doc.appendContent(page, []byte("/FmA Do"), true); err != nil {
		t.Fatal(err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deep, err := reopened.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if deep[0].Text != "C" {
		t.Fatalf("deep nested form text = %q", deep[0].Text)
	}
	limited, err := reopened.ExtractText(TextOptions{MaxFormDepth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if limited[0].Text != "" {
		t.Fatalf("depth-limited text = %q", limited[0].Text)
	}
	found := false
	for _, warning := range limited[0].Warnings {
		if warning.Code == TextWarningFormDepth {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected form depth warning, got %+v", limited[0].Warnings)
	}
}

func TestExtractTdLinesAndInlineImage(t *testing.T) {
	base := baseCorePDF(t, 1)
	content := func(font string) string {
		return fmt.Sprintf("q BI /W 1 /H 1 /CS /G /BPC 8 ID \x00 EI Q\nBT /%s 12 Tf 1 0 0 1 50 600 Tm (One) Tj 0 -18 Td (Two) Tj 5 -6 Td (Three) Tj ET", font)
	}
	pt := extractAll(t, appendFontContent(t, base, 1, content))[0]
	if pt.Text != "OneTwoThree" {
		t.Fatalf("text = %q", pt.Text)
	}
	if len(pt.Warnings) != 0 {
		t.Fatalf("warnings = %+v", pt.Warnings)
	}
	descent := -0.207 * 12
	checks := []struct {
		index int
		text  string
		x, y  float64
	}{
		{0, "One", 50, 600},
		{3, "Two", 50, 582},
		{6, "Three", 55, 576},
	}
	for _, tc := range checks {
		g := pt.Glyphs[tc.index]
		if g.Text != string(tc.text[0]) {
			t.Errorf("glyph %d = %q, want %q", tc.index, g.Text, tc.text[0])
		}
		assertNear(t, tc.text+" x", g.Quad[0].X, tc.x, 1e-3)
		assertNear(t, tc.text+" bottom", g.Quad[0].Y, tc.y+descent, 1e-3)
	}
}
