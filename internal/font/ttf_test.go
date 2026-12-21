package font

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func makeSingleFontTTC(t *testing.T, source []byte) []byte {
	t.Helper()
	if len(source) < 12 {
		t.Fatal("source font too short")
	}
	numTables := int(binary.BigEndian.Uint16(source[4:6]))
	if len(source) < 12+numTables*16 {
		t.Fatal("source font table directory truncated")
	}
	const headerLen = 16
	ttc := make([]byte, headerLen+len(source))
	copy(ttc[headerLen:], source)
	binary.BigEndian.PutUint32(ttc[0:4], 0x74746366) // ttcf
	binary.BigEndian.PutUint32(ttc[4:8], 0x00010000)
	binary.BigEndian.PutUint32(ttc[8:12], 1)
	binary.BigEndian.PutUint32(ttc[12:16], headerLen)
	for i := 0; i < numTables; i++ {
		rec := ttc[headerLen+12+i*16 : headerLen+12+(i+1)*16]
		off := binary.BigEndian.Uint32(rec[8:12])
		binary.BigEndian.PutUint32(rec[8:12], off+headerLen)
	}
	return ttc
}

func TestParseTrueTypeCollectionUsesFirstFont(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := ParseTrueType(source)
	if err != nil {
		t.Fatalf("ParseTrueType plain: %v", err)
	}
	ttcData := makeSingleFontTTC(t, source)
	collection, err := ParseTrueType(ttcData)
	if err != nil {
		t.Fatalf("ParseTrueType TTC: %v", err)
	}
	if collection.NumGlyphs() != plain.NumGlyphs() {
		t.Fatalf("TTC glyph count = %d, want %d", collection.NumGlyphs(), plain.NumGlyphs())
	}
	if collection.PostScriptName() != plain.PostScriptName() {
		t.Fatalf("TTC PostScript name = %q, want %q", collection.PostScriptName(), plain.PostScriptName())
	}
	if got, want := collection.GlyphIndex('A'), plain.GlyphIndex('A'); got == 0 || got != want {
		t.Fatalf("TTC GlyphIndex('A') = %d, want %d", got, want)
	}
}
