package pdfgen

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

type barRect struct {
	x, y, w, h float64
}

func parseBarRects(t *testing.T, stream []byte) []barRect {
	t.Helper()
	re := regexp.MustCompile(`(?m)^([0-9.]+) ([0-9.]+) ([0-9.]+) ([0-9.]+) re$`)
	matches := re.FindAllSubmatch(stream, -1)
	rects := make([]barRect, 0, len(matches))
	for _, m := range matches {
		vals := make([]float64, 4)
		for i := 0; i < 4; i++ {
			v, err := strconv.ParseFloat(string(m[i+1]), 64)
			if err != nil {
				t.Fatalf("parse rect coordinate %q: %v", m[i+1], err)
			}
			vals[i] = v
		}
		rects = append(rects, barRect{x: vals[0], y: vals[1], w: vals[2], h: vals[3]})
	}
	return rects
}

func TestCode128Rendering(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithDeterministicOutput(true),
		WithCompression(false),
	)
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	doc.SetXY(25, 40)
	if err := doc.Code128(10, 20, "ABC12345", BarcodeOptions{
		Width: 60, Height: 15, ShowText: true, FontSize: 9,
		Color: RGB(10, 20, 30), TextColor: RGB(200, 0, 0),
	}); err != nil {
		t.Fatalf("Code128: %v", err)
	}
	if x, y := doc.GetXY(); !nearFloat(x, 25, 0.001) || !nearFloat(y, 40, 0.001) {
		t.Errorf("Code128 moved cursor to (%v, %v)", x, y)
	}
	stream := pageStreams(t, mustBytes(t, doc))
	text := string(stream)
	for _, want := range []string{
		"0.039 0.078 0.118 rg",
		"0.784 0.000 0.000 rg",
		"(ABC12345)",
		"\nf\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("barcode content missing %q:\n%s", want, text)
		}
	}
	rects := parseBarRects(t, stream)
	if len(rects) < 20 {
		t.Fatalf("expected many barcode bars, got %d", len(rects))
	}
	k := 72.0 / 25.4
	wantX := 10 * k
	wantBottom := 841.89 - (20+15)*k
	wantWidth := 60 * k
	maxRight := 0.0
	for i, r := range rects {
		left := r.x
		right := r.x + r.w
		if right > maxRight {
			maxRight = right
		}
		if r.w <= 0 {
			t.Errorf("bar %d has invalid width: %+v", i, r)
		}
		if right < wantX-0.02 || left > wantX+wantWidth+0.02 {
			t.Errorf("bar %d outside barcode width: %+v", i, r)
		}
		if !nearFloat(r.y, wantBottom, 0.01) || !nearFloat(r.h, 15*k, 0.01) {
			t.Errorf("bar %d bottom/height = %v,%v want %v,%v", i, r.y, r.h, wantBottom, 15*k)
		}
		if left < wantX-0.02 {
			t.Errorf("bar %d starts before X: %v < %v", i, left, wantX)
		}
	}
	if !nearFloat(rects[0].x, wantX, 0.01) {
		t.Errorf("first bar x = %v, want %v", rects[0].x, wantX)
	}
	if !nearFloat(maxRight, wantX+wantWidth, 0.01) {
		t.Errorf("barcode right edge = %v, want %v", maxRight, wantX+wantWidth)
	}

	// Without ShowText no human-readable string is emitted.
	docNoText := mustDocument(t, WithUnit(UnitMillimeter), WithDeterministicOutput(true), WithCompression(false))
	if err := docNoText.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := docNoText.Code128(10, 20, "ABC12345", BarcodeOptions{Height: 10}); err != nil {
		t.Fatalf("Code128 no text: %v", err)
	}
	noTextStream := string(pageStreams(t, mustBytes(t, docNoText)))
	if strings.Contains(noTextStream, "(ABC12345)") {
		t.Error("ShowText=false still printed human-readable text")
	}
	rects = parseBarRects(t, []byte(noTextStream))
	if len(rects) < 20 {
		t.Fatalf("bars missing without text: %d", len(rects))
	}
	// Default module width is ~0.33 mm: first bar is 2 modules wide.
	if want := pdfobj.Num(2 * 0.33 * k); pdfobj.Num(rects[0].w) != want {
		t.Errorf("default module width first bar = %s points, want %s", pdfobj.Num(rects[0].w), want)
	}

	// Explicit ModuleWidth controls narrow bar width.
	docModule := mustDocument(t, WithUnit(UnitMillimeter), WithDeterministicOutput(true), WithCompression(false))
	if err := docModule.Code128(5, 5, "AB", BarcodeOptions{Height: 10, ModuleWidth: 0.5}); err != nil {
		t.Fatalf("Code128 module: %v", err)
	}
	moduleRects := parseBarRects(t, pageStreams(t, mustBytes(t, docModule)))
	if len(moduleRects) == 0 || !nearFloat(moduleRects[0].w, 1.0*k, 0.01) {
		t.Errorf("first bar width = %v, want %v", moduleRects[0].w, 1.0*k)
	}
}

func TestCode128Validation(t *testing.T) {
	cases := []struct {
		name string
		data string
		opts BarcodeOptions
		want error
	}{
		{"empty data", "", BarcodeOptions{Height: 10}, ErrInvalidOption},
		{"non ascii", "café", BarcodeOptions{Height: 10}, ErrInvalidOption},
		{"empty height", "ABC", BarcodeOptions{Height: 0}, ErrInvalidOption},
		{"negative width", "ABC", BarcodeOptions{Height: 10, Width: -1}, ErrInvalidOption},
		{"negative module", "ABC", BarcodeOptions{Height: 10, ModuleWidth: -1}, ErrInvalidOption},
		{"negative font size", "ABC", BarcodeOptions{Height: 10, FontSize: -1}, ErrInvalidOption},
		{"show text without font", "ABC", BarcodeOptions{Height: 10, ShowText: true}, ErrInvalidFont},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDocument(t)
			err := d.Code128(10, 10, tc.data, tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Code128 error = %v, want %v", err, tc.want)
			}
			if !errors.Is(d.Err(), tc.want) {
				t.Fatalf("sticky error = %v, want %v", d.Err(), tc.want)
			}
		})
	}

	// Explicit font family allows ShowText without a prior SetFont.
	doc := mustDocument(t, WithCompression(false))
	if err := doc.Code128(10, 10, "123456", BarcodeOptions{Height: 10, ShowText: true, FontFamily: "Helvetica", FontSize: 8}); err != nil {
		t.Fatalf("Code128 explicit font: %v", err)
	}
	if !strings.Contains(string(pageStreams(t, mustBytes(t, doc))), "(123456)") {
		t.Error("human-readable text missing with explicit font family")
	}
}
