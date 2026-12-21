package pdfobj

import (
	"bytes"
	"strings"
	"testing"
)

func TestBuilderSerializesObjectStreamsAndTrailer(t *testing.T) {
	b := NewBuilder(false)
	root := b.Reserve()
	font := b.Reserve()
	stream := b.Reserve()
	b.SetObject(root, "<< /Type /Catalog /Pages 2 0 R >>")
	b.SetObject(font, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	b.SetStream(stream, "/Type /Test", []byte("hello stream"))
	b.SetRoot(root)
	b.SetTrailerExtra("/Custom (value)")
	b.SetVersion("2.0")
	data, err := b.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	text := string(data)
	if !strings.HasPrefix(text, "%PDF-2.0\n") {
		t.Errorf("header = %q", text[:10])
	}
	for _, want := range []string{
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj",
		"3 0 obj\n<< /Length 12 /Type /Test>>\nstream\nhello stream\nendstream\nendobj",
		"trailer\n<< /Size 4 /Root 1 0 R /Custom (value) >>",
		"xref\n0 4\n",
		"%%EOF",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("PDF missing %q:\n%s", want, text)
		}
	}
	var buf bytes.Buffer
	n, err := b.WriteTo(&buf)
	if err != nil || n != int64(len(data)) || !bytes.Equal(buf.Bytes(), data) {
		t.Errorf("WriteTo = %d, %v; bytes equal %v", n, err, bytes.Equal(buf.Bytes(), data))
	}

	// Compressed streams add a FlateDecode filter.
	compressed := NewBuilder(true)
	ref := compressed.Reserve()
	compressed.SetStream(ref, "", []byte("compress me"))
	compressed.SetRoot(ref)
	out, err := compressed.Bytes()
	if err != nil {
		t.Fatalf("compressed Bytes: %v", err)
	}
	if !strings.Contains(string(out), "/Filter /FlateDecode") {
		t.Errorf("compressed stream missing FlateDecode filter:\n%s", out)
	}
	if _, err := NewBuilder(false).Bytes(); err == nil {
		t.Error("builder without root must fail")
	}
}

func TestPDFValueFormatting(t *testing.T) {
	if got := Num(1.234567); got != "1.23457" {
		t.Errorf("Num = %q", got)
	}
	if got := Num(0); got != "0" {
		t.Errorf("Num(0) = %q", got)
	}
	if got := EscapeName("F 1/x"); got != "F#201#2Fx" {
		t.Errorf("EscapeName = %q", got)
	}
	if got := LiteralBytes([]byte("a(b)\\c\n")); got != `(a\(b\)\\c\n)` {
		t.Errorf("LiteralBytes = %q", got)
	}
	if got := LiteralString("hello"); got != "(hello)" {
		t.Errorf("LiteralString = %q", got)
	}
	if got := HexString([]byte{0xAB, 0xCD}); got != "<ABCD>" {
		t.Errorf("HexString = %q", got)
	}
	if got := TextString("café"); !strings.HasPrefix(got, "<FEFF") || !strings.Contains(got, "0063") {
		t.Errorf("TextString unicode = %q", got)
	}
	if got := TextString("plain"); got != "(plain)" {
		t.Errorf("TextString ascii = %q", got)
	}
}
