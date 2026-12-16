package pdfgen

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func benchmarkPNG(b *testing.B) []byte {
	b.Helper()
	canvas := image.NewNRGBA(image.Rect(0, 0, 320, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 320; x++ {
			canvas.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 140, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		b.Fatalf("encode benchmark png: %v", err)
	}
	return buf.Bytes()
}

func BenchmarkGenerateSimpleDocument(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := New(WithPageFormat(PageA4), WithOrientation(Portrait))
		if err != nil {
			b.Fatal(err)
		}
		doc.SetTitle("Benchmark")
		if err := doc.SetFont("Helvetica", "", 12); err != nil {
			b.Fatal(err)
		}
		if err := doc.AddPage(); err != nil {
			b.Fatal(err)
		}
		for row := 0; row < 40; row++ {
			doc.CellFormat(0, 6, "The quick brown fox jumps over the lazy dog", CellOptions{})
			doc.Ln(2)
		}
		doc.SetDrawColor(RGB(20, 40, 80))
		doc.Rect(20, 20, 120, 40, PaintFillStroke)
		if _, err := doc.Bytes(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkEmbeddedTTFDocument(b *testing.B) {
	fontData, err := os.ReadFile("testdata/NotoSans-TestSubset.ttf")
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := New(WithPageFormat(PageA4), WithDeterministicOutput(true))
		if err != nil {
			b.Fatal(err)
		}
		if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
			b.Fatal(err)
		}
		if err := doc.AddPage(); err != nil {
			b.Fatal(err)
		}
		if err := doc.SetFont("Noto", "", 12); err != nil {
			b.Fatal(err)
		}
		doc.MultiCell(0, 6, "Embedded Unicode text: café, ñandú, über, 日本語 — benchmark paragraph that wraps across lines.", MultiCellOptions{Align: AlignLeft})
		if _, err := doc.Bytes(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkImageRegisterAndDraw(b *testing.B) {
	pngData := benchmarkPNG(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := New(WithPageFormat(PageA4))
		if err != nil {
			b.Fatal(err)
		}
		if err := doc.RegisterImageBytes("image", pngData, ImageOptions{ImageType: ImageTypePNG}); err != nil {
			b.Fatal(err)
		}
		if err := doc.AddPage(); err != nil {
			b.Fatal(err)
		}
		if err := doc.ImageOptions("image", 20, 20, 120, 75, false, ImageOptions{}); err != nil {
			b.Fatal(err)
		}
		if _, err := doc.Bytes(); err != nil {
			b.Fatal(err)
		}
	}
}
