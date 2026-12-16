package image

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"image"
	stdcolor "image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
)

func inflate(t *testing.T, data []byte) []byte {
	t.Helper()
	reader, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("zlib reader: %v", err)
	}
	out, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil {
		t.Fatalf("inflate: %v", err)
	}
	return out
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func addPNGPhysChunk(t *testing.T, data []byte, pixelsPerMeter uint32) []byte {
	t.Helper()
	if !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A}) {
		t.Fatal("not a PNG")
	}
	// First chunk is IHDR (8 signature + 4 length + 4 type + 13 data + 4 crc).
	ihdrEnd := 8 + 12 + 13
	var out bytes.Buffer
	out.Write(data[:ihdrEnd])
	payload := make([]byte, 9)
	binary.BigEndian.PutUint32(payload[0:4], pixelsPerMeter)
	binary.BigEndian.PutUint32(payload[4:8], pixelsPerMeter)
	payload[8] = 1 // metres
	chunk := make([]byte, 0, 21)
	chunk = binary.BigEndian.AppendUint32(chunk, uint32(len(payload)))
	chunk = append(chunk, "pHYs"...)
	chunk = append(chunk, payload...)
	crc := crc32.NewIEEE()
	crc.Write([]byte("pHYs"))
	crc.Write(payload)
	chunk = binary.BigEndian.AppendUint32(chunk, crc.Sum32())
	out.Write(chunk)
	out.Write(data[ihdrEnd:])
	return out.Bytes()
}

func TestLoadPNGWithAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	src.SetNRGBA(0, 0, stdcolor.NRGBA{R: 10, G: 20, B: 30, A: 255})
	src.SetNRGBA(1, 0, stdcolor.NRGBA{R: 40, G: 50, B: 60, A: 128})
	src.SetNRGBA(0, 1, stdcolor.NRGBA{R: 70, G: 80, B: 90, A: 64})
	src.SetNRGBA(1, 1, stdcolor.NRGBA{R: 100, G: 110, B: 120, A: 0})
	data := encodePNG(t, src)

	loaded, err := LoadBytes(data, "", false)
	if err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}
	if loaded.Width != 2 || loaded.Height != 2 || loaded.ColorSpace != "DeviceRGB" || loaded.Filter != "FlateDecode" {
		t.Fatalf("unexpected image metadata: %+v", loaded)
	}
	if loaded.DPI != 72 {
		t.Fatalf("default DPI = %v, want 72", loaded.DPI)
	}
	rgb := inflate(t, loaded.Data)
	wantRGB := []byte{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}
	if !bytes.Equal(rgb, wantRGB) {
		t.Fatalf("rgb = %v, want %v", rgb, wantRGB)
	}
	if loaded.SMask == nil {
		t.Fatal("expected alpha soft mask")
	}
	if alpha := inflate(t, loaded.SMask.Data); !bytes.Equal(alpha, []byte{255, 128, 64, 0}) {
		t.Fatalf("alpha = %v", alpha)
	}
	if loaded.Key == "" {
		t.Fatal("expected cache key")
	}
}

func TestPNGDPIFromPhysChunk(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	src.SetRGBA(0, 0, stdcolor.RGBA{R: 1, G: 2, B: 3, A: 255})
	data := addPNGPhysChunk(t, encodePNG(t, src), 11811) // 300 dpi
	loaded, err := LoadBytes(data, "png", true)
	if err != nil {
		t.Fatalf("LoadBytes: %v", err)
	}
	if diff := loaded.DPI - 11811*0.0254; diff < -0.01 || diff > 0.01 {
		t.Fatalf("DPI = %v, want ~300", loaded.DPI)
	}
	if loaded.SMask != nil {
		t.Fatal("opaque image should not have an alpha mask")
	}
	withoutDPI, err := LoadBytes(data, "PNG", false)
	if err != nil {
		t.Fatalf("LoadBytes without DPI: %v", err)
	}
	if withoutDPI.DPI != 72 {
		t.Fatalf("DPI without ReadDPI = %v, want 72", withoutDPI.DPI)
	}
}

func TestJPEGPassthroughAndJFIFDPI(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 4, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 4; x++ {
			src.SetRGBA(x, y, stdcolor.RGBA{R: uint8(x * 40), G: uint8(y * 60), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	raw := buf.Bytes()
	// Inject a JFIF APP0 segment with 300 dpi right after SOI.
	app0 := []byte{
		0xFF, 0xE0, 0x00, 0x10,
		'J', 'F', 'I', 'F', 0x00,
		0x01, 0x01, // version 1.1
		0x01,       // dots per inch
		0x01, 0x2C, // x density 300
		0x01, 0x2C, // y density 300
		0x00, 0x00, // no thumbnail
	}
	withAPP0 := append(append(append([]byte{}, raw[:2]...), app0...), raw[2:]...)

	loaded, err := LoadBytes(withAPP0, "", true)
	if err != nil {
		t.Fatalf("LoadBytes JPEG: %v", err)
	}
	if loaded.Filter != "DCTDecode" || loaded.ColorSpace != "DeviceRGB" || loaded.Width != 4 || loaded.Height != 3 {
		t.Fatalf("unexpected JPEG metadata: %+v", loaded)
	}
	if !bytes.Equal(loaded.Data, withAPP0) {
		t.Fatal("JPEG data should pass through unchanged")
	}
	if loaded.DPI != 300 {
		t.Fatalf("JPEG DPI = %v, want 300", loaded.DPI)
	}
	noDPI, err := LoadBytes(withAPP0, "jpeg", false)
	if err != nil {
		t.Fatalf("LoadBytes JPEG no DPI: %v", err)
	}
	if noDPI.DPI != 72 {
		t.Fatalf("JPEG DPI without ReadDPI = %v, want 72", noDPI.DPI)
	}
	// The original Go-encoded JPEG has no APP0 and stays at the default DPI.
	plain, err := LoadBytes(raw, "jpg", true)
	if err != nil {
		t.Fatalf("LoadBytes plain JPEG: %v", err)
	}
	if plain.DPI != 72 {
		t.Fatalf("plain JPEG DPI = %v, want 72", plain.DPI)
	}
}

func TestGIFAndFromImage(t *testing.T) {
	palette := stdcolor.Palette{stdcolor.RGBA{255, 0, 0, 255}, stdcolor.RGBA{0, 255, 0, 255}}
	src := image.NewPaletted(image.Rect(0, 0, 2, 1), palette)
	src.SetColorIndex(0, 0, 0)
	src.SetColorIndex(1, 0, 1)
	var buf bytes.Buffer
	if err := gif.Encode(&buf, src, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	loaded, err := LoadBytes(buf.Bytes(), "gif", false)
	if err != nil {
		t.Fatalf("LoadBytes GIF: %v", err)
	}
	if loaded.Width != 2 || loaded.Height != 1 || loaded.Filter != "FlateDecode" {
		t.Fatalf("unexpected GIF metadata: %+v", loaded)
	}
	rgb := inflate(t, loaded.Data)
	if !bytes.Equal(rgb, []byte{255, 0, 0, 0, 255, 0}) {
		t.Fatalf("gif rgb = %v", rgb)
	}

	gray := image.NewGray(image.Rect(0, 0, 2, 2))
	gray.SetGray(0, 0, stdcolor.Gray{Y: 5})
	gray.SetGray(1, 1, stdcolor.Gray{Y: 200})
	fromGray, err := FromImage(gray, 0)
	if err != nil {
		t.Fatalf("FromImage gray: %v", err)
	}
	if fromGray.ColorSpace != "DeviceGray" || fromGray.DPI != 72 {
		t.Fatalf("unexpected gray metadata: %+v", fromGray)
	}
	if got := inflate(t, fromGray.Data); !bytes.Equal(got, []byte{5, 0, 0, 200}) {
		t.Fatalf("gray pixels = %v", got)
	}

	// Premultiplied RGBA is un-premultiplied for PDF samples.
	rgba := image.NewRGBA(image.Rect(0, 0, 1, 1))
	rgba.SetRGBA(0, 0, stdcolor.RGBA{R: 50, G: 100, B: 25, A: 128})
	fromRGBA, err := FromImage(rgba, 150)
	if err != nil {
		t.Fatalf("FromImage RGBA: %v", err)
	}
	if fromRGBA.DPI != 150 || fromRGBA.SMask == nil {
		t.Fatalf("unexpected RGBA metadata: %+v", fromRGBA)
	}
	rgb = inflate(t, fromRGBA.Data)
	// p[0]*255/128 => 99, 199, 49.
	if !bytes.Equal(rgb, []byte{99, 199, 49}) {
		t.Fatalf("un-premultiplied rgb = %v", rgb)
	}
	if alpha := inflate(t, fromRGBA.SMask.Data); !bytes.Equal(alpha, []byte{128}) {
		t.Fatalf("alpha = %v", alpha)
	}
}

func TestImageErrorsAndReader(t *testing.T) {
	if _, err := LoadBytes(nil, "png", false); err == nil {
		t.Fatal("empty image should fail")
	}
	if _, err := LoadBytes([]byte("nope"), "png", false); err == nil {
		t.Fatal("invalid png should fail")
	}
	if _, err := LoadBytes([]byte("nope"), "webp", false); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("unsupported type error = %v", err)
	}
	if _, err := LoadReader(nil, "png", false); err == nil {
		t.Fatal("nil reader should fail")
	}
	if _, err := FromImage(nil, 72); err == nil {
		t.Fatal("nil image should fail")
	}
	empty := image.NewRGBA(image.Rect(0, 0, 0, 0))
	if _, err := FromImage(empty, 72); err == nil {
		t.Fatal("empty bounds should fail")
	}
	if _, err := LoadReader(bytes.NewReader(nil), "png", false); err == nil {
		t.Fatal("empty reader should fail")
	}
	// Deflate is a valid zlib stream.
	round := inflate(t, Deflate([]byte("pdfgen")))
	if string(round) != "pdfgen" {
		t.Fatalf("Deflate roundtrip = %q", round)
	}
}
