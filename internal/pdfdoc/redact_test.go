package pdfdoc

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

func TestRedactBasicTermRemoval(t *testing.T) {
	base := baseCorePDF(t, 1)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 700 Tm (Hello SECRET World) Tj ET", font)
	})
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if report == nil || !report.Verified || !report.Verification.Passed {
		t.Fatalf("report = %+v", report)
	}
	if report.GlyphsRemoved != len("SECRET") {
		t.Fatalf("glyphs removed = %d", report.GlyphsRemoved)
	}
	if bytes.Contains(out, []byte("SECRET")) {
		t.Fatalf("raw output contains target")
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if strings.Contains(pages[0].Text, "SECRET") || !strings.Contains(pages[0].Text, "Hello") || !strings.Contains(pages[0].Text, "World") {
		t.Fatalf("extracted = %q", pages[0].Text)
	}
}

func TestRedactTJLayoutAndQuotes(t *testing.T) {
	base := baseCorePDF(t, 1)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf(`BT
/%s 12 Tf
1 0 0 1 50 700 Tm
[(A) 250 (V) -100 (SECRET) 50 (Z)] TJ
2 0 0 2 100 600 Tm
(one SECRET two) '
3 4 (three SECRET four) "
ET`, font)
	})
	beforeDoc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	before, err := beforeDoc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified {
		t.Fatalf("verification = %+v", report.Verification)
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(after[0].Text, "SECRET") {
		t.Fatalf("target remains: %q", after[0].Text)
	}
	// Compare surviving glyph positions against the original glyphs by text
	// sequence: A V Z One Two Three Four should keep their positions.
	var beforeKeep, afterKeep []Glyph
	for _, g := range before[0].Glyphs {
		if g.Text != "S" && g.Text != "E" && g.Text != "C" && g.Text != "R" && g.Text != "T" {
			beforeKeep = append(beforeKeep, g)
		}
	}
	for _, g := range after[0].Glyphs {
		afterKeep = append(afterKeep, g)
	}
	if len(beforeKeep) != len(afterKeep) {
		t.Fatalf("glyph counts: before %d after %d text=%q", len(beforeKeep), len(afterKeep), after[0].Text)
	}
	for i := range beforeKeep {
		if beforeKeep[i].Text != afterKeep[i].Text {
			t.Fatalf("glyph %d text %q != %q", i, beforeKeep[i].Text, afterKeep[i].Text)
		}
		for j := 0; j < 4; j++ {
			dx := beforeKeep[i].Quad[j].X - afterKeep[i].Quad[j].X
			dy := beforeKeep[i].Quad[j].Y - afterKeep[i].Quad[j].Y
			if dx < -1e-3 || dx > 1e-3 || dy < -1e-3 || dy > 1e-3 {
				t.Fatalf("glyph %d (%q) moved: before %+v after %+v", i, beforeKeep[i].Text, beforeKeep[i].Quad, afterKeep[i].Quad)
			}
		}
	}
	if report.TextOpsRewritten < 3 {
		t.Fatalf("ops rewritten = %d", report.TextOpsRewritten)
	}
}

func TestRedactRegionAndPaths(t *testing.T) {
	base := baseCorePDF(t, 1)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf(`q
BT /%s 12 Tf 1 0 0 1 50 700 Tm (SECRET) Tj ET
BT /%s 12 Tf 1 0 0 1 300 700 Tm (KEEP) Tj ET
1 0 0 RG 4 w 100 100 m 200 100 l S
400 400 m 500 400 l S
0 0 1 0 k 400 500 50 50 re f
Q`, font, font)
	})
	before, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pages, err := before.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Region covering SECRET text and the path at y=100, but not KEEP or y=400 path.
	sRect := pages[0].Glyphs[0].Bounds()
	rect := Rect{X1: sRect.X1 - 2, Y1: 90, X2: sRect.X2 + 80, Y2: sRect.Y2 + 5}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.GlyphsRemoved != len("SECRET") || report.PathsNeutralized != 1 {
		t.Fatalf("report = %+v", report)
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if after[0].Text != "KEEP" {
		t.Fatalf("text = %q", after[0].Text)
	}
	content, err := doc.pageContent(mustPage(t, doc, 1))
	if err != nil {
		t.Fatal(err)
	}
	// Exactly one painted path was neutralized; the non-intersecting stroke
	// and fill remain.
	if strings.Count(string(content), " S") != 1 {
		t.Fatalf("content = %s", content)
	}
	if strings.Count(string(content), " f") != 1 {
		t.Fatalf("content = %s", content)
	}
}

func TestRedactType0UTF8Text(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	gen := newPointPDF(t)
	if err := gen.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := gen.SetFont("Noto", "", 12); err != nil {
		t.Fatal(err)
	}
	const text = "Café ñandú SECRET fin"
	gen.Text(50, 100, text)
	base, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	out, report, err := Redact(base, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "ñandú SECRET"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.GlyphsRemoved == 0 {
		t.Fatalf("report = %+v", report)
	}
	if bytes.Contains(out, []byte("SECRET")) {
		t.Fatal("raw output contains SECRET")
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pages[0].Text, "ñandú") || strings.Contains(pages[0].Text, "SECRET") {
		t.Fatalf("text = %q", pages[0].Text)
	}
	if !strings.Contains(pages[0].Text, "Café") || !strings.Contains(pages[0].Text, "fin") {
		t.Fatalf("text = %q", pages[0].Text)
	}
}

func TestRedactInvisibleAndRotatedRegion(t *testing.T) {
	base := baseCorePDF(t, 1)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf(`q
BT /%s 12 Tf 3 Tr 1 0 0 1 50 700 Tm (INVISIBLE) Tj ET
Q
q 0 1 -1 0 300 200 cm
BT /%s 12 Tf 1 0 0 1 0 100 Tm (ROTATEDSECRET KEEP) Tj ET
Q`, font, font)
	})
	before, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pages, err := before.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Region around invisible text (Tr 3) and first part of rotated text.
	invGlyphs := pages[0].Glyphs[:len("INVISIBLE")]
	rotGlyphs := pages[0].Glyphs[len("INVISIBLE"):]
	rotSecret := rotGlyphs[:len("ROTATEDSECRET")]
	unionBounds := func(glyphs []Glyph) Rect {
		r := glyphs[0].Bounds()
		for _, g := range glyphs[1:] {
			b := g.Bounds()
			r.X1 = minFloat(r.X1, b.X1)
			r.Y1 = minFloat(r.Y1, b.Y1)
			r.X2 = maxFloat(r.X2, b.X2)
			r.Y2 = maxFloat(r.Y2, b.Y2)
		}
		return r
	}
	invBounds := unionBounds(invGlyphs)
	rotBounds := unionBounds(rotSecret)
	rotRect := Rect{X1: rotBounds.X1 - 0.5, Y1: rotBounds.Y1 - 0.5, X2: rotBounds.X2 + 0.5, Y2: rotBounds.Y2 + 0.5}
	invRect := Rect{X1: invBounds.X1 - 0.5, Y1: invBounds.Y1 - 0.5, X2: invBounds.X2 + 0.5, Y2: invBounds.Y2 + 0.5}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{
		{Page: 1, Rect: &invRect},
		{Page: 1, Rect: &rotRect},
	}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified {
		t.Fatalf("verification = %+v", report.Verification)
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if after[0].Text != "KEEP" {
		t.Fatalf("remaining text = %q", after[0].Text)
	}
}

func TestRedactSanitizationSentinels(t *testing.T) {
	data := makeRichPDF(t)
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "page one"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || !report.Verification.SanitizationVerified {
		t.Fatalf("verification = %+v", report.Verification)
	}
	for _, sentinel := range richSentinels {
		if bytes.Contains(out, []byte(sentinel)) {
			t.Fatalf("raw output still contains %q", sentinel)
		}
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := doc.Inspect()
	if err != nil {
		t.Fatal(err)
	}
	if len(inspection.Info) != 0 || inspection.HasXMP || inspection.AnnotationCount != 0 ||
		inspection.AttachmentCount != 0 || inspection.HasJavaScript || inspection.HasOpenAction ||
		inspection.HasAdditionalActions || inspection.FormFieldCount != 0 ||
		len(inspection.ThumbnailPages) != 0 || inspection.HasStructTreeRoot {
		t.Fatalf("inspection after redact = %+v", inspection)
	}
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pages[0].Text, "page one") || !strings.Contains(pages[0].Text, "KEEP_PAGE_CONTENT_SENTINEL") {
		t.Fatalf("page 1 text = %q", pages[0].Text)
	}
	if pages[1].Text != "KEEP_PAGE_CONTENT_SENTINEL page two" {
		t.Fatalf("page 2 text = %q", pages[1].Text)
	}
	if doc.PageCount() != 2 {
		t.Fatalf("page count = %d", doc.PageCount())
	}
}

func TestRedactOutlineTitleMatchingTarget(t *testing.T) {
	gen := newPointPDF(t)
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Body text")
	gen.AddBookmark(0, "SECRET OUTLINE TITLE", 1, 0)
	gen.AddBookmark(0, "Keep bookmark", 1, 0)
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET OUTLINE"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.OutlinesRemoved != 1 {
		t.Fatalf("report = %+v", report)
	}
	if bytes.Contains(out, []byte("SECRET OUTLINE TITLE")) {
		t.Fatal("outline title sentinel remains in raw output")
	}
	doc, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	bookmarks, err := doc.Bookmarks()
	if err != nil {
		t.Fatal(err)
	}
	if len(bookmarks) != 1 || bookmarks[0].Title != "Keep bookmark" {
		t.Fatalf("bookmarks = %+v", bookmarks)
	}
}

func TestRedactImagePartialFullShared(t *testing.T) {
	t.Run("partial blank", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		doc, err := Open(base, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		width, height := 10, 10
		samples := make([]byte, width*height*3)
		for i := 0; i < width*height; i++ {
			samples[i*3] = 255
			samples[i*3+1] = 0
			samples[i*3+2] = 0
		}
		img := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type":             pdfcore.Name("XObject"),
				"Subtype":          pdfcore.Name("Image"),
				"Width":            pdfcore.Int(width),
				"Height":           pdfcore.Int(height),
				"ColorSpace":       pdfcore.Name("DeviceRGB"),
				"BitsPerComponent": pdfcore.Int(8),
				"Filter":           pdfcore.Name("FlateDecode"),
			},
			Data: deflate(samples),
		}
		imgRef := doc.file.AddObject(img)
		page := mustPage(t, doc, 1)
		xobjects, err := doc.ensureResourceSubdict(page, "XObject")
		if err != nil {
			t.Fatal(err)
		}
		xobjects["Im1"] = imgRef
		if err := doc.appendContent(page, []byte("q 200 0 0 100 50 300 cm /Im1 Do Q"), true); err != nil {
			t.Fatal(err)
		}
		data, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rect := Rect{X1: 50, Y1: 300, X2: 150, Y2: 350}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesBlanked != 1 {
			t.Fatalf("report = %+v", report)
		}
		reopened, err := Open(out, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		images, err := reopened.ExtractImages()
		if err != nil || len(images) != 1 {
			t.Fatalf("images = %+v, %v", images, err)
		}
		decoded, err := png.Decode(bytes.NewReader(images[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		// Covered region: x 0..5 cols, bottom rows (top-left origin rows 5..9).
		r, g, b, _ := decoded.At(1, 8).RGBA()
		if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
			t.Fatalf("covered pixel not blank: %d %d %d", r>>8, g>>8, b>>8)
		}
		// Uncovered corner keeps original red.
		r, g, b, _ = decoded.At(9, 0).RGBA()
		if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
			t.Fatalf("uncovered pixel changed: %d %d %d", r>>8, g>>8, b>>8)
		}
	})
	t.Run("full cover removed", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		doc, err := Open(base, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		samples := bytes.Repeat([]byte{255, 0, 0}, 100)
		img := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
				"Width": pdfcore.Int(10), "Height": pdfcore.Int(10),
				"ColorSpace": pdfcore.Name("DeviceRGB"), "BitsPerComponent": pdfcore.Int(8),
				"Filter": pdfcore.Name("FlateDecode"),
			},
			Data: deflate(samples),
		}
		imgRef := doc.file.AddObject(img)
		page := mustPage(t, doc, 1)
		xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
		xobjects["Im1"] = imgRef
		if err := doc.appendContent(page, []byte("q 200 0 0 100 50 300 cm /Im1 Do Q"), true); err != nil {
			t.Fatal(err)
		}
		data, _ := doc.Bytes(SaveOptions{})
		rect := Rect{X1: 40, Y1: 290, X2: 260, Y2: 410}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesRemoved != 1 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		images, err := reopened.ExtractImages()
		if err != nil || len(images) != 0 {
			t.Fatalf("images remain: %+v, %v", images, err)
		}
		if bytes.Contains(out, []byte("/Im1")) {
			t.Fatal("image resource name remains in output")
		}
	})
	t.Run("shared copy on write", func(t *testing.T) {
		base := baseCorePDF(t, 2)
		doc, err := Open(base, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		samples := bytes.Repeat([]byte{255, 0, 0}, 100)
		img := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
				"Width": pdfcore.Int(10), "Height": pdfcore.Int(10),
				"ColorSpace": pdfcore.Name("DeviceRGB"), "BitsPerComponent": pdfcore.Int(8),
				"Filter": pdfcore.Name("FlateDecode"),
			},
			Data: deflate(samples),
		}
		imgRef := doc.file.AddObject(img)
		for _, n := range []int{1, 2} {
			page := mustPage(t, doc, n)
			xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
			xobjects["Im1"] = imgRef
			if err := doc.appendContent(page, []byte("q 200 0 0 100 50 300 cm /Im1 Do Q"), true); err != nil {
				t.Fatal(err)
			}
		}
		data, _ := doc.Bytes(SaveOptions{})
		rect := Rect{X1: 50, Y1: 300, X2: 150, Y2: 350}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesBlanked != 1 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		images, err := reopened.ExtractImages()
		if err != nil || len(images) != 2 {
			t.Fatalf("images = %d, %v", len(images), err)
		}
		for _, image := range images {
			decoded, err := png.Decode(bytes.NewReader(image.Data))
			if err != nil {
				t.Fatal(err)
			}
			r, g, b, _ := decoded.At(1, 8).RGBA()
			if image.Page == 1 {
				if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
					t.Fatalf("page 1 covered pixel not blank: %d %d %d", r>>8, g>>8, b>>8)
				}
			} else {
				if r>>8 != 255 || g>>8 != 0 || b>>8 != 0 {
					t.Fatalf("page 2 shared image changed: %d %d %d", r>>8, g>>8, b>>8)
				}
			}
		}
	})
}

func TestRedactImageUnsupportedCodec(t *testing.T) {
	base := baseCorePDF(t, 1)
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	img := &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
			"Width": pdfcore.Int(8), "Height": pdfcore.Int(8),
			"ColorSpace": pdfcore.Name("DeviceGray"), "BitsPerComponent": pdfcore.Int(8),
			"Filter": pdfcore.Name("JPXDecode"),
		},
		Data: []byte{0, 1, 2, 3, 4, 5, 6, 7},
	}
	imgRef := doc.file.AddObject(img)
	page := mustPage(t, doc, 1)
	xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
	xobjects["ImJ"] = imgRef
	if err := doc.appendContent(page, []byte("q 100 0 0 100 50 300 cm /ImJ Do Q"), true); err != nil {
		t.Fatal(err)
	}
	data, _ := doc.Bytes(SaveOptions{})
	rect := Rect{X1: 100, Y1: 350, X2: 120, Y2: 370}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
	if !errors.Is(err, ErrRedactUnsupported) {
		t.Fatalf("err = %v, want ErrRedactUnsupported", err)
	}
	if out != nil {
		t.Fatalf("returned bytes on error: %d", len(out))
	}
	_ = report
	out, report, err = Redact(data, RedactOptions{
		Targets:                 []RedactTarget{{Page: 1, Rect: &rect}},
		RemoveUnsupportedImages: true,
	})
	if err != nil {
		t.Fatalf("Redact conservative: %v", err)
	}
	if !report.Verified || report.ImagesRemoved != 1 || report.Warnings == nil {
		t.Fatalf("report = %+v", report)
	}
	reopened, _ := Open(out, OpenOptions{})
	images, err := reopened.ExtractImages()
	if err != nil || len(images) != 0 {
		t.Fatalf("images remain: %+v, %v", images, err)
	}
}

func TestRedactFormXObject(t *testing.T) {
	buildFormDoc := func(t *testing.T, shared bool) []byte {
		t.Helper()
		base := baseCorePDF(t, 1)
		if shared {
			base = baseCorePDF(t, 2)
		}
		doc, err := Open(base, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		page := mustPage(t, doc, 1)
		fontName := firstFontName(t, doc, 1)
		resources, err := doc.ensureResources(page)
		if err != nil {
			t.Fatal(err)
		}
		fontObj, _ := resources.Get("Font")
		fontsObj, _ := doc.file.Resolve(fontObj)
		fontEntry := fontsObj.(pdfcore.Dict)[fontName]
		form := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type":    pdfcore.Name("XObject"),
				"Subtype": pdfcore.Name("Form"),
				"BBox":    pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(300), pdfcore.Int(100)},
				"Matrix":  pdfcore.Array{pdfcore.Real(2), pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(2), pdfcore.Int(50), pdfcore.Int(100)},
				"Resources": pdfcore.Dict{
					"Font": pdfcore.Dict{fontName: fontEntry},
				},
			},
			Data: []byte(fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 10 20 Tm (Form SECRET text) Tj ET", fontName)),
		}
		formRef := doc.file.AddObject(form)
		xobjects, err := doc.ensureResourceSubdict(page, "XObject")
		if err != nil {
			t.Fatal(err)
		}
		xobjects["Fm1"] = formRef
		if err := doc.appendContent(page, []byte("q /Fm1 Do Q"), true); err != nil {
			t.Fatal(err)
		}
		if shared {
			page2 := mustPage(t, doc, 2)
			x2, err := doc.ensureResourceSubdict(page2, "XObject")
			if err != nil {
				t.Fatal(err)
			}
			x2["Fm1"] = formRef
			if err := doc.appendContent(page2, []byte("q /Fm1 Do Q"), true); err != nil {
				t.Fatal(err)
			}
		}
		out, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	t.Run("term inside form", func(t *testing.T) {
		data := buildFormDoc(t, false)
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.FormsRedacted == 0 || report.GlyphsRemoved != len("SECRET") {
			t.Fatalf("report = %+v", report)
		}
		doc, _ := Open(out, OpenOptions{})
		pages, err := doc.ExtractText(TextOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if pages[0].Text != "Form  text" {
			t.Fatalf("text = %q", pages[0].Text)
		}
	})
	t.Run("region inside form matrix", func(t *testing.T) {
		data := buildFormDoc(t, false)
		doc, _ := Open(data, OpenOptions{})
		pages, _ := doc.ExtractText(TextOptions{})
		start := len("Form ")
		end := start + len("SECRET")
		bounds := pages[0].Glyphs[start].Bounds()
		for _, g := range pages[0].Glyphs[start:end] {
			b := g.Bounds()
			bounds.X1 = minFloat(bounds.X1, b.X1)
			bounds.Y1 = minFloat(bounds.Y1, b.Y1)
			bounds.X2 = maxFloat(bounds.X2, b.X2)
			bounds.Y2 = maxFloat(bounds.Y2, b.Y2)
		}
		rect := bounds
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.FormsRedacted == 0 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		pages, _ = reopened.ExtractText(TextOptions{})
		if pages[0].Text != "Form  text" {
			t.Fatalf("text = %q", pages[0].Text)
		}
	})
	t.Run("shared copy on write", func(t *testing.T) {
		data := buildFormDoc(t, true)
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.FormsRedacted == 0 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		pages, err := reopened.ExtractText(TextOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if pages[0].Text != "Form  text" {
			t.Fatalf("page 1 text = %q", pages[0].Text)
		}
		if pages[1].Text != "Form SECRET text" {
			t.Fatalf("page 2 shared form changed: %q", pages[1].Text)
		}
	})
}

func TestRedactOptionalContentPolicy(t *testing.T) {
	build := func(t *testing.T) []byte {
		t.Helper()
		base := baseCorePDF(t, 1)
		doc, err := Open(base, OpenOptions{})
		if err != nil {
			t.Fatal(err)
		}
		hiddenRef := doc.file.AddObject(pdfcore.Dict{"Type": pdfcore.Name("OCG"), "Name": pdfcore.String{Value: []byte("Hidden")}})
		visibleRef := doc.file.AddObject(pdfcore.Dict{"Type": pdfcore.Name("OCG"), "Name": pdfcore.String{Value: []byte("Visible")}})
		page := mustPage(t, doc, 1)
		props, err := doc.ensureResourceSubdict(page, "Properties")
		if err != nil {
			t.Fatal(err)
		}
		props["MC0"] = hiddenRef
		props["MC1"] = visibleRef
		doc.catalog["OCProperties"] = pdfcore.Dict{
			"OCGs": pdfcore.Array{hiddenRef, visibleRef},
			"D": pdfcore.Dict{
				"BaseState": pdfcore.Name("ON"),
				"ON":        pdfcore.Array{visibleRef},
				"OFF":       pdfcore.Array{hiddenRef},
			},
		}
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
		fontName := firstFontName(t, doc, 1)
		content := fmt.Sprintf(`BT /%s 12 Tf 1 0 0 1 50 700 Tm (KEEP) Tj ET
/OC /MC0 BDC BT /%s 12 Tf 1 0 0 1 50 650 Tm (HIDDENSECRET) Tj ET EMC
/OC /MC1 BDC BT /%s 12 Tf 1 0 0 1 50 600 Tm (VISIBLETEXT) Tj ET EMC`, fontName, fontName, fontName)
		if err := doc.appendContent(page, []byte(content), true); err != nil {
			t.Fatal(err)
		}
		out, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	data := build(t)
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "HIDDENSECRET"}}})
	if !errors.Is(err, ErrRedactOptionalContent) {
		t.Fatalf("default policy err = %v, want ErrRedactOptionalContent", err)
	}
	if out != nil {
		t.Fatalf("bytes returned on refusal: %d", len(out))
	}
	out, report, err = Redact(data, RedactOptions{
		Targets:         []RedactTarget{{Page: 1, Term: "HIDDENSECRET"}},
		OptionalContent: OptionalContentStripHidden,
	})
	if err != nil {
		t.Fatalf("StripHidden: %v", err)
	}
	if !report.Verified || report.HiddenLayersStripped == 0 {
		t.Fatalf("report = %+v", report)
	}
	doc, _ := Open(out, OpenOptions{})
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(pages[0].Text, "HIDDENSECRET") || !strings.Contains(pages[0].Text, "KEEP") || !strings.Contains(pages[0].Text, "VISIBLETEXT") {
		t.Fatalf("text = %q", pages[0].Text)
	}
	if bytes.Contains(out, []byte("HIDDENSECRET")) {
		t.Fatal("raw output contains hidden secret")
	}
}

func TestRedactFailClosedStructures(t *testing.T) {
	t.Run("type3 targeted", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		data := appendFontContent(t, base, 1, func(font string) string {
			return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 700 Tm (SECRET) Tj ET", font)
		})
		type3Data := mutateFontDict(t, data, func(font pdfcore.Dict) {
			font["Subtype"] = pdfcore.Name("Type3")
		})
		out, report, err := Redact(type3Data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
		if !errors.Is(err, ErrRedactUnsupported) {
			t.Fatalf("err = %v, want ErrRedactUnsupported", err)
		}
		if out != nil {
			t.Fatalf("bytes returned on refusal: %d", len(out))
		}
		_ = report
	})
	t.Run("type3 non-targeted page passes", func(t *testing.T) {
		base := baseCorePDF(t, 2)
		data := appendFontContent(t, base, 1, func(font string) string {
			return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 700 Tm (VISIBLE) Tj ET", font)
		})
		// Append Type3 text to page 2 only by mutating page 2's font.
		doc, _ := Open(data, OpenOptions{})
		page2 := mustPage(t, doc, 2)
		fontName := firstFontName(t, doc, 2)
		// Add content using a Type3 font on page 2 directly.
		type3FontRef := doc.file.AddObject(pdfcore.Dict{
			"Type": pdfcore.Name("Font"), "Subtype": pdfcore.Name("Type3"),
			"FontBBox":   pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(1000), pdfcore.Int(1000)},
			"FontMatrix": pdfcore.Array{pdfcore.Real(0.001), pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(0.001), pdfcore.Int(0), pdfcore.Int(0)},
			"CharProcs":  pdfcore.Dict{}, "Encoding": pdfcore.Dict{}, "FirstChar": pdfcore.Int(0), "LastChar": pdfcore.Int(0), "Widths": pdfcore.Array{},
		})
		resources, _ := doc.ensureResources(page2)
		fontsObj, _ := resources.Get("Font")
		fonts := fontsObj.(pdfcore.Dict)
		fonts["T3"] = type3FontRef
		_ = fontName
		if err := doc.appendContent(page2, []byte("BT /T3 12 Tf 1 0 0 1 50 700 Tm (TYPE3) Tj ET"), true); err != nil {
			t.Fatal(err)
		}
		doc2Bytes, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		out, report, err := Redact(doc2Bytes, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "VISIBLE"}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified {
			t.Fatalf("verification = %+v", report.Verification)
		}
		// Page 2 Type3 content passed through untouched.
		if !bytes.Contains(out, []byte("/T3")) {
			t.Fatal("Type3 resource was removed from non-targeted page")
		}
	})
	t.Run("vertical targeted", func(t *testing.T) {
		fontData, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
		if err != nil {
			t.Fatal(err)
		}
		gen := newPointPDF(t)
		if err := gen.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
			t.Fatal(err)
		}
		if err := gen.AddPage(); err != nil {
			t.Fatal(err)
		}
		if err := gen.SetFont("Noto", "", 12); err != nil {
			t.Fatal(err)
		}
		gen.Text(50, 100, "Café")
		base, _ := gen.Bytes()
		vertical := mutateFontDict(t, base, func(font pdfcore.Dict) {
			if subtype, _ := font.NameValue("Subtype"); subtype == "Type0" {
				font["Encoding"] = pdfcore.Name("Identity-V")
			}
		})
		out, _, err := Redact(vertical, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "Café"}}})
		if !errors.Is(err, ErrRedactUnsupported) {
			t.Fatalf("err = %v, want ErrRedactUnsupported", err)
		}
		if out != nil {
			t.Fatalf("bytes returned on refusal: %d", len(out))
		}
	})
	t.Run("encrypted refused", func(t *testing.T) {
		doc := openTestDoc(t, 1)
		if err := doc.Encrypt(EncryptionOptions{UserPassword: "u", OwnerPassword: "o", Algorithm: "aes-128"}); err != nil {
			t.Fatal(err)
		}
		data, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		out, _, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "x"}}})
		if !errors.Is(err, ErrRedactEncrypted) || !errors.Is(err, ErrEncrypted) {
			t.Fatalf("err = %v, want ErrRedactEncrypted/ErrEncrypted", err)
		}
		if out != nil {
			t.Fatalf("bytes returned on refusal: %d", len(out))
		}
	})
	t.Run("inline image intersecting", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		content := func(font string) string {
			return fmt.Sprintf("q 100 0 0 100 50 300 cm BI /W 1 /H 1 /CS /G /BPC 8 ID \x00 EI Q\nBT /%s 12 Tf 1 0 0 1 50 700 Tm (KEEP) Tj ET", font)
		}
		data := appendFontContent(t, base, 1, content)
		rect := Rect{X1: 50, Y1: 300, X2: 150, Y2: 400}
		out, _, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if !errors.Is(err, ErrRedactUnsupported) {
			t.Fatalf("err = %v, want ErrRedactUnsupported", err)
		}
		if out != nil {
			t.Fatalf("bytes returned on refusal: %d", len(out))
		}
		out, report, err := Redact(data, RedactOptions{
			Targets:                       []RedactTarget{{Page: 1, Rect: &rect}},
			RemoveUnsupportedInlineImages: true,
		})
		if err != nil {
			t.Fatalf("conservative inline removal: %v", err)
		}
		if !report.Verified || report.InlineImagesRemoved != 1 {
			t.Fatalf("report = %+v", report)
		}
		_ = out
	})
}

func TestRedactDCTAndSMaskImages(t *testing.T) {
	t.Run("DCT partial blank", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		doc, _ := Open(base, OpenOptions{})
		src := image.NewRGBA(image.Rect(0, 0, 16, 16))
		for y := 0; y < 16; y++ {
			for x := 0; x < 16; x++ {
				src.SetRGBA(x, y, color.RGBA{R: 255, A: 255})
			}
		}
		var jpegBuf bytes.Buffer
		if err := jpeg.Encode(&jpegBuf, src, &jpeg.Options{Quality: 90}); err != nil {
			t.Fatal(err)
		}
		img := &pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
				"Width": pdfcore.Int(16), "Height": pdfcore.Int(16),
				"ColorSpace": pdfcore.Name("DeviceRGB"), "BitsPerComponent": pdfcore.Int(8),
				"Filter": pdfcore.Name("DCTDecode"),
			},
			Data: jpegBuf.Bytes(),
		}
		imgRef := doc.file.AddObject(img)
		page := mustPage(t, doc, 1)
		xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
		xobjects["ImJ"] = imgRef
		if err := doc.appendContent(page, []byte("q 160 0 0 160 50 300 cm /ImJ Do Q"), true); err != nil {
			t.Fatal(err)
		}
		data, _ := doc.Bytes(SaveOptions{})
		rect := Rect{X1: 50, Y1: 300, X2: 130, Y2: 380}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesBlanked != 1 || report.ImagesReencoded != 1 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		images, err := reopened.ExtractImages()
		if err != nil || len(images) != 1 || images[0].Format != "jpg" {
			t.Fatalf("images = %+v, %v", images, err)
		}
		decoded, err := jpeg.Decode(bytes.NewReader(images[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		c := color.NRGBAModel.Convert(decoded.At(2, 13)).(color.NRGBA)
		if c.R < 220 || c.G < 220 || c.B < 220 {
			t.Fatalf("covered JPEG pixel not blank: %+v", c)
		}
		c = color.NRGBAModel.Convert(decoded.At(14, 2)).(color.NRGBA)
		if c.R < 200 || c.G > 80 || c.B > 80 {
			t.Fatalf("uncovered JPEG pixel changed: %+v", c)
		}
	})
	t.Run("SMask blanked consistently", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		doc, _ := Open(base, OpenOptions{})
		width, height := 8, 8
		baseSamples := make([]byte, width*height*3)
		maskSamples := make([]byte, width*height)
		for i := 0; i < width*height; i++ {
			baseSamples[i*3] = 255
			maskSamples[i] = 255
		}
		maskRef := doc.file.AddObject(&pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
				"Width": pdfcore.Int(width), "Height": pdfcore.Int(height),
				"ColorSpace": pdfcore.Name("DeviceGray"), "BitsPerComponent": pdfcore.Int(8),
				"Filter": pdfcore.Name("FlateDecode"),
			},
			Data: deflate(maskSamples),
		})
		imgRef := doc.file.AddObject(&pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
				"Width": pdfcore.Int(width), "Height": pdfcore.Int(height),
				"ColorSpace": pdfcore.Name("DeviceRGB"), "BitsPerComponent": pdfcore.Int(8),
				"Filter": pdfcore.Name("FlateDecode"), "SMask": maskRef,
			},
			Data: deflate(baseSamples),
		})
		page := mustPage(t, doc, 1)
		xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
		xobjects["ImA"] = imgRef
		if err := doc.appendContent(page, []byte("q 80 0 0 80 50 300 cm /ImA Do Q"), true); err != nil {
			t.Fatal(err)
		}
		data, _ := doc.Bytes(SaveOptions{})
		rect := Rect{X1: 50, Y1: 300, X2: 90, Y2: 340}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesBlanked != 1 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		images, err := reopened.ExtractImages()
		if err != nil || len(images) != 1 {
			t.Fatalf("images = %+v, %v", images, err)
		}
		decoded, err := png.Decode(bytes.NewReader(images[0].Data))
		if err != nil {
			t.Fatal(err)
		}
		c := color.NRGBAModel.Convert(decoded.At(1, 6)).(color.NRGBA)
		if c.A != 0 {
			t.Fatalf("covered SMask pixel alpha = %d, want 0", c.A)
		}
		c = color.NRGBAModel.Convert(decoded.At(7, 1)).(color.NRGBA)
		if c.A != 255 || c.R != 255 || c.G != 0 || c.B != 0 {
			t.Fatalf("uncovered pixel = %+v", c)
		}
	})
}

func TestRedactPredictorAndCMYKImage(t *testing.T) {
	base := baseCorePDF(t, 1)
	doc, _ := Open(base, OpenOptions{})
	width, height := 4, 3
	samples := make([]byte, width*height*3)
	for i := 0; i < width*height; i++ {
		samples[i*3] = 10
		samples[i*3+1] = 20
		samples[i*3+2] = 30
	}
	// PNG "None" predictor rows: one filter byte per row.
	var predicted bytes.Buffer
	for y := 0; y < height; y++ {
		predicted.WriteByte(0)
		predicted.Write(samples[y*width*3 : (y+1)*width*3])
	}
	imgRef := doc.file.AddObject(&pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
			"Width": pdfcore.Int(width), "Height": pdfcore.Int(height),
			"ColorSpace": pdfcore.Name("DeviceRGB"), "BitsPerComponent": pdfcore.Int(8),
			"Filter": pdfcore.Name("FlateDecode"),
			"DecodeParms": pdfcore.Dict{
				"Predictor": pdfcore.Int(12), "Colors": pdfcore.Int(3),
				"BitsPerComponent": pdfcore.Int(8), "Columns": pdfcore.Int(width),
			},
		},
		Data: deflate(predicted.Bytes()),
	})
	page := mustPage(t, doc, 1)
	xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
	xobjects["ImP"] = imgRef
	if err := doc.appendContent(page, []byte("q 80 0 0 60 50 300 cm /ImP Do Q"), true); err != nil {
		t.Fatal(err)
	}
	data, _ := doc.Bytes(SaveOptions{})
	rect := Rect{X1: 50, Y1: 300, X2: 70, Y2: 330}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.ImagesBlanked != 1 {
		t.Fatalf("report = %+v", report)
	}
	reopened, _ := Open(out, OpenOptions{})
	images, err := reopened.ExtractImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("images = %+v, %v", images, err)
	}
	decoded, err := png.Decode(bytes.NewReader(images[0].Data))
	if err != nil {
		t.Fatal(err)
	}
	c := color.NRGBAModel.Convert(decoded.At(0, 2)).(color.NRGBA)
	if c.R != 255 || c.G != 255 || c.B != 255 {
		t.Fatalf("covered pixel = %+v", c)
	}
	c = color.NRGBAModel.Convert(decoded.At(3, 0)).(color.NRGBA)
	if c.R != 10 || c.G != 20 || c.B != 30 {
		t.Fatalf("uncovered pixel = %+v", c)
	}
}

func TestRedactRegexWholeLineAndPageRotation(t *testing.T) {
	gen := newPointPDF(t)
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Account: ACME-12345")
	gen.Text(50, 130, "Whole line removal")
	gen.SetPageRotation(90)
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Account: OTHER-999")
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Regex: `ACME-\d+`}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.GlyphsRemoved != len("ACME-12345") {
		t.Fatalf("report = %+v", report)
	}
	doc, _ := Open(out, OpenOptions{})
	pages, err := doc.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if pages[0].Text != "Account: Whole line removal" || pages[1].Text != "Account: OTHER-999" {
		t.Fatalf("texts = %q / %q", pages[0].Text, pages[1].Text)
	}
	// Whole-line removal leaves only spacing compensation and no glyphs.
	out2, report2, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "Whole line removal"}}})
	if err != nil {
		t.Fatalf("Redact whole line: %v", err)
	}
	if !report2.Verified || report2.GlyphsRemoved != len("Whole line removal") {
		t.Fatalf("report2 = %+v", report2)
	}
	doc2, _ := Open(out2, OpenOptions{})
	pages2, _ := doc2.ExtractText(TextOptions{})
	if pages2[0].Text != "Account: ACME-12345" || pages2[1].Text != "Account: OTHER-999" {
		t.Fatalf("texts2 = %q / %q", pages2[0].Text, pages2[1].Text)
	}
}

func TestRedactStrokeExpansionAndShading(t *testing.T) {
	base := baseCorePDF(t, 1)
	content := `q
10 w 100 100 m 200 100 l S
0 0 1 0 k 300 300 50 50 re f
q 0 0 100 100 re W n /Sh1 sh Q
Q`
	data := appendFontContent(t, base, 1, func(font string) string { return content })
	// Add a dummy shading resource.
	doc, _ := Open(data, OpenOptions{})
	page := mustPage(t, doc, 1)
	shadings, err := doc.ensureResourceSubdict(page, "Shading")
	if err != nil {
		t.Fatal(err)
	}
	shadings["Sh1"] = doc.file.AddObject(pdfcore.Dict{
		"ShadingType": pdfcore.Int(2),
		"ColorSpace":  pdfcore.Name("DeviceRGB"),
		"Coords":      pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(100), pdfcore.Int(0)},
		"Function": pdfcore.Dict{
			"FunctionType": pdfcore.Int(2), "Domain": pdfcore.Array{pdfcore.Int(0), pdfcore.Int(1)},
			"C0": pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(0)},
			"C1": pdfcore.Array{pdfcore.Int(1), pdfcore.Int(0), pdfcore.Int(0)},
			"N":  pdfcore.Int(1),
		},
	})
	data, _ = doc.Bytes(SaveOptions{})
	// Target rect: inside the stroke's miter-expanded margin but not its raw
	// bbox.
	strokeRect := Rect{X1: 120, Y1: 104, X2: 140, Y2: 108}
	_, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &strokeRect}}})
	if err != nil {
		t.Fatalf("Redact stroke: %v", err)
	}
	if !report.Verified || report.PathsNeutralized != 1 || report.ShadingsNeutralized != 0 {
		t.Fatalf("stroke report = %+v", report)
	}
	// Target rect inside the shading clip but away from strokes/fills.
	shadeRect := Rect{X1: 10, Y1: 10, X2: 30, Y2: 30}
	outShade, shadeReport, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &shadeRect}}})
	if err != nil {
		t.Fatalf("Redact shading: %v", err)
	}
	if !shadeReport.Verified || shadeReport.ShadingsNeutralized != 1 || shadeReport.PathsNeutralized != 0 {
		t.Fatalf("shading report = %+v", shadeReport)
	}
	reopenedShade, _ := Open(outShade, OpenOptions{})
	contentShade, err := reopenedShade.pageContent(mustPage(t, reopenedShade, 1))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(contentShade), " sh") {
		t.Fatalf("shading operator remains: %s", contentShade)
	}
	// Non-intersecting stroke stays.
	rect2 := Rect{X1: 120, Y1: 300, X2: 140, Y2: 310}
	out2, report2, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect2}}})
	if err != nil {
		t.Fatalf("Redact non-intersecting: %v", err)
	}
	if !report2.Verified || report2.PathsNeutralized != 0 {
		t.Fatalf("report2 = %+v", report2)
	}
	reopened2, _ := Open(out2, OpenOptions{})
	contentOut2, _ := reopened2.pageContent(mustPage(t, reopened2, 1))
	if !strings.Contains(string(contentOut2), " l S") {
		t.Fatalf("non-intersecting stroke removed: %s", contentOut2)
	}
}

func TestRedactLimitsAndInvalidTargets(t *testing.T) {
	base := baseCorePDF(t, 2)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 700 Tm (HELLO) Tj ET", font)
	})
	cases := []struct {
		name string
		opts RedactOptions
		want error
	}{
		{"no targets", RedactOptions{}, ErrRedactInvalidTarget},
		{"two fields", RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "A", Regex: "B"}}}, ErrRedactInvalidTarget},
		{"rect page zero", RedactOptions{Targets: []RedactTarget{{Page: 0, Rect: &Rect{X1: 0, Y1: 0, X2: 1, Y2: 1}}}}, ErrRedactInvalidTarget},
		{"bad page", RedactOptions{Targets: []RedactTarget{{Page: 9, Term: "A"}}}, ErrRedactInvalidTarget},
		{"empty rect", RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &Rect{X1: 0, Y1: 0, X2: 0, Y2: 1}}}}, ErrRedactInvalidTarget},
		{"bad regex", RedactOptions{Targets: []RedactTarget{{Page: 1, Regex: "("}}}, ErrRedactInvalidTarget},
		{"empty regex", RedactOptions{Targets: []RedactTarget{{Page: 1, Regex: "a*"}}}, ErrRedactInvalidTarget},
		{"too many targets", RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "A"}, {Page: 1, Term: "B"}}, MaxTargets: 1}, ErrRedactLimit},
		{"too many pages", RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "A"}}, MaxPages: 1}, ErrRedactLimit},
		{"glyph limit", RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "HELLO"}}, MaxGlyphs: 2}, ErrRedactLimit},
		{"content limit", RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "HELLO"}}, MaxContentBytes: 2}, ErrRedactLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, _, err := Redact(data, tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if out != nil {
				t.Fatalf("returned bytes on error")
			}
		})
	}
}

func TestNFKCNormalizationBasics(t *testing.T) {
	if got := normalizeNFKC("e\u0301"); got != "\u00e9" {
		t.Fatalf("NFKC combining = %q", got)
	}
	if got := normalizeNFKC("\uFF21\uFF22\uFF23"); got != "ABC" {
		t.Fatalf("NFKC fullwidth = %q", got)
	}
	if got := normalizeNFKC("\uFB01le"); got != "file" {
		t.Fatalf("NFKC ligature = %q", got)
	}
	if got := normalizeNFKC("a\u00A0b"); got != "a b" {
		t.Fatalf("NFKC nbsp = %q", got)
	}
	if got := normalizeNFKC("x\u00B2"); got != "x2" {
		t.Fatalf("NFKC superscript = %q", got)
	}
	if normalizeNFKC("\u00C5") != normalizeNFKC("A\u030A") {
		t.Fatalf("NFKC ring mismatch")
	}
	if got := normalizeNFKC("\u1100\u1161"); got != "\uAC00" {
		t.Fatalf("NFKC Hangul = %q", got)
	}
	norm, spans := normalizeGlyphTexts([]string{"e", "\u0301"})
	if norm != "\u00e9" {
		t.Fatalf("mapped NFKC = %q", norm)
	}
	start, end, ok := glyphRangeForMatch(spans, 0, len(norm))
	if !ok || start != 0 || end != 2 {
		t.Fatalf("mapped glyph range = %d..%d ok=%v", start, end, ok)
	}
}

func TestRedactStripsStructureTreeAndHiddenXObject(t *testing.T) {
	t.Run("structure tree dropped", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		data := appendFontContent(t, base, 1, func(font string) string {
			return fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 50 700 Tm (Hello SECRET) Tj ET", font)
		})
		doc, _ := Open(data, OpenOptions{})
		treeRef := doc.file.AddObject(pdfcore.Dict{"Type": pdfcore.Name("StructTreeRoot")})
		doc.catalog["StructTreeRoot"] = treeRef
		doc.catalog["MarkInfo"] = pdfcore.Dict{"Marked": pdfcore.Bool(true)}
		page := mustPage(t, doc, 1)
		page.Dict["StructParents"] = pdfcore.Int(0)
		doc.file.SetObject(page.Ref.Num, page.Dict)
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
		data, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "SECRET"}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || !report.StructureTreeDropped {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		inspection, _ := reopened.Inspect()
		if inspection.HasStructTreeRoot || inspection.Tagged {
			t.Fatalf("structure tree remains: %+v", inspection)
		}
		if _, ok := mustPage(t, reopened, 1).Dict.Get("StructParents"); ok {
			t.Fatal("StructParents remains")
		}
	})
	t.Run("hidden XObject under OCG", func(t *testing.T) {
		base := baseCorePDF(t, 1)
		doc, _ := Open(base, OpenOptions{})
		hiddenRef := doc.file.AddObject(pdfcore.Dict{"Type": pdfcore.Name("OCG"), "Name": pdfcore.String{Value: []byte("Hidden")}})
		doc.catalog["OCProperties"] = pdfcore.Dict{
			"OCGs": pdfcore.Array{hiddenRef},
			"D":    pdfcore.Dict{"BaseState": pdfcore.Name("ON"), "OFF": pdfcore.Array{hiddenRef}},
		}
		doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
		page := mustPage(t, doc, 1)
		fontName := firstFontName(t, doc, 1)
		resources, _ := doc.ensureResources(page)
		fontObj, _ := resources.Get("Font")
		fontsObj, _ := doc.file.Resolve(fontObj)
		fontEntry := fontsObj.(pdfcore.Dict)[fontName]
		formRef := doc.file.AddObject(&pdfcore.Stream{
			Dict: pdfcore.Dict{
				"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Form"),
				"BBox":      pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(200), pdfcore.Int(100)},
				"OC":        hiddenRef,
				"Resources": pdfcore.Dict{"Font": pdfcore.Dict{fontName: fontEntry}},
			},
			Data: []byte(fmt.Sprintf("BT /%s 12 Tf 1 0 0 1 10 20 Tm (XOSECRET) Tj ET", fontName)),
		})
		xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
		xobjects["FmH"] = formRef
		if err := doc.appendContent(page, []byte("q /FmH Do Q"), true); err != nil {
			t.Fatal(err)
		}
		data, _ := doc.Bytes(SaveOptions{})
		out, _, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "XOSECRET"}}})
		if !errors.Is(err, ErrRedactOptionalContent) {
			t.Fatalf("default err = %v, want ErrRedactOptionalContent", err)
		}
		if out != nil {
			t.Fatal("bytes returned on refusal")
		}
		out, report, err := Redact(data, RedactOptions{
			Targets:         []RedactTarget{{Page: 1, Term: "XOSECRET"}},
			OptionalContent: OptionalContentStripHidden,
		})
		if err != nil {
			t.Fatalf("StripHidden: %v", err)
		}
		if !report.Verified || report.HiddenLayersStripped == 0 {
			t.Fatalf("report = %+v", report)
		}
		reopened, _ := Open(out, OpenOptions{})
		pages, err := reopened.ExtractText(TextOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if pages[0].Text != "" || bytes.Contains(out, []byte("XOSECRET")) {
			t.Fatalf("hidden XObject remains: %q", pages[0].Text)
		}
	})
}

func TestRedactCMYKIndexedAndStencilImages(t *testing.T) {
	buildAndRedact := func(t *testing.T, dict pdfcore.Dict, data []byte) ([]byte, *RedactReport) {
		t.Helper()
		base := baseCorePDF(t, 1)
		doc, _ := Open(base, OpenOptions{})
		imgRef := doc.file.AddObject(&pdfcore.Stream{Dict: dict, Data: data})
		page := mustPage(t, doc, 1)
		xobjects, _ := doc.ensureResourceSubdict(page, "XObject")
		xobjects["Im"] = imgRef
		if err := doc.appendContent(page, []byte("q 80 0 0 80 50 300 cm /Im Do Q"), true); err != nil {
			t.Fatal(err)
		}
		baseData, err := doc.Bytes(SaveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		rect := Rect{X1: 50, Y1: 300, X2: 90, Y2: 340}
		out, report, err := Redact(baseData, RedactOptions{Targets: []RedactTarget{{Page: 1, Rect: &rect}}})
		if err != nil {
			t.Fatalf("Redact: %v", err)
		}
		if !report.Verified || report.ImagesBlanked != 1 {
			t.Fatalf("report = %+v", report)
		}
		return out, report
	}
	t.Run("CMYK", func(t *testing.T) {
		samples := make([]byte, 4*4*4)
		for i := 0; i < 16; i++ {
			samples[i*4] = 10
			samples[i*4+1] = 20
			samples[i*4+2] = 30
			samples[i*4+3] = 40
		}
		dict := pdfcore.Dict{
			"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
			"Width": pdfcore.Int(4), "Height": pdfcore.Int(4),
			"ColorSpace": pdfcore.Name("DeviceCMYK"), "BitsPerComponent": pdfcore.Int(8),
			"Filter": pdfcore.Name("FlateDecode"),
		}
		out, _ := buildAndRedact(t, dict, deflate(samples))
		reopened, _ := Open(out, OpenOptions{})
		stream := firstImageStream(t, reopened)
		decoded, err := reopened.file.DecodeStream(stream)
		if err != nil {
			t.Fatal(err)
		}
		rowBytes := 4 * 4
		if !bytes.Equal(decoded[3*rowBytes:3*rowBytes+4], []byte{0, 0, 0, 0}) {
			t.Fatalf("covered CMYK pixel not zero: %v", decoded[3*rowBytes:3*rowBytes+4])
		}
		if !bytes.Equal(decoded[0:4], []byte{10, 20, 30, 40}) {
			t.Fatalf("uncovered CMYK pixel changed: %v", decoded[0:4])
		}
	})
	t.Run("Indexed", func(t *testing.T) {
		samples := bytes.Repeat([]byte{2}, 16)
		lookup := pdfcore.String{Value: []byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 1, 2, 3}, Hex: true}
		dict := pdfcore.Dict{
			"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
			"Width": pdfcore.Int(4), "Height": pdfcore.Int(4),
			"ColorSpace":       pdfcore.Array{pdfcore.Name("Indexed"), pdfcore.Name("DeviceRGB"), pdfcore.Int(3), lookup},
			"BitsPerComponent": pdfcore.Int(8),
			"Filter":           pdfcore.Name("FlateDecode"),
		}
		out, _ := buildAndRedact(t, dict, deflate(samples))
		reopened, _ := Open(out, OpenOptions{})
		stream := firstImageStream(t, reopened)
		decoded, err := reopened.file.DecodeStream(stream)
		if err != nil {
			t.Fatal(err)
		}
		if decoded[3*4] != 0 || decoded[0] != 2 {
			t.Fatalf("indexed samples = %v", decoded)
		}
	})
	t.Run("stencil mask", func(t *testing.T) {
		samples := bytes.Repeat([]byte{0xFF}, 8)
		dict := pdfcore.Dict{
			"Type": pdfcore.Name("XObject"), "Subtype": pdfcore.Name("Image"),
			"Width": pdfcore.Int(8), "Height": pdfcore.Int(8),
			"ImageMask": pdfcore.Bool(true), "BitsPerComponent": pdfcore.Int(1),
			"Filter": pdfcore.Name("FlateDecode"),
		}
		out, _ := buildAndRedact(t, dict, deflate(samples))
		reopened, _ := Open(out, OpenOptions{})
		stream := firstImageStream(t, reopened)
		decoded, err := reopened.file.DecodeStream(stream)
		if err != nil {
			t.Fatal(err)
		}
		// Cover left half of 8x8 image: rows 4..7, cols 0..3 blank; top-right
		// remains painted.
		if decoded[4] != 0x0F {
			t.Fatalf("stencil row 4 = %08b, want 00001111", decoded[4])
		}
		if decoded[0] != 0xFF {
			t.Fatalf("stencil row 0 = %08b, want 11111111", decoded[0])
		}
	})
}

func firstImageStream(t *testing.T, doc *Document) *pdfcore.Stream {
	t.Helper()
	for _, num := range doc.file.ObjectNumbers() {
		obj, err := doc.file.GetObject(num)
		if err != nil {
			continue
		}
		if stream, ok := obj.(*pdfcore.Stream); ok {
			if subtype, _ := stream.Dict.NameValue("Subtype"); subtype == "Image" {
				return stream
			}
		}
	}
	t.Fatal("no image stream found")
	return nil
}

func mustPage(t *testing.T, doc *Document, n int) *Page {
	t.Helper()
	page, err := doc.Page(n)
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestRedactNFKCAndFindMatches(t *testing.T) {
	base := baseCorePDF(t, 1)
	data := appendFontContent(t, base, 1, func(font string) string {
		return fmt.Sprintf(`BT /%s 12 Tf 1 0 0 1 50 700 Tm (ABC file) Tj ET`, font)
	})
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	matches, err := doc.FindMatches(RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "\uFF21\uFF22\uFF23"}, {Page: 1, Term: "\uFB01le"}}})
	if err != nil {
		t.Fatalf("FindMatches: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("matches = %+v", matches)
	}
	out, report, err := Redact(data, RedactOptions{Targets: []RedactTarget{{Page: 1, Term: "\uFF21\uFF22\uFF23"}, {Page: 1, Term: "\uFB01le"}}})
	if err != nil {
		t.Fatalf("Redact: %v", err)
	}
	if !report.Verified || report.GlyphsRemoved != len("ABCfile") {
		t.Fatalf("report = %+v", report)
	}
	if bytes.Contains(out, []byte("ABC")) || bytes.Contains(out, []byte("file")) {
		t.Fatalf("raw output still contains target")
	}
	reopened, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pages, err := reopened.ExtractText(TextOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if pages[0].Text != " " {
		t.Fatalf("remaining text = %q", pages[0].Text)
	}
}
