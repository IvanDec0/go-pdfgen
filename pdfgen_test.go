package pdfgen

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func mustDocument(t *testing.T, opts ...Option) *Document {
	t.Helper()
	doc, err := New(opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return doc
}

func mustBytes(t *testing.T, doc *Document) []byte {
	t.Helper()
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	return data
}

func requireContains(t *testing.T, data []byte, needles ...string) {
	t.Helper()
	text := string(data)
	for _, needle := range needles {
		if !strings.Contains(text, needle) {
			t.Errorf("PDF is missing %q", needle)
		}
	}
}

type pdfStream struct {
	id    int
	dict  string
	bytes []byte
}

type pdfObject struct {
	body      string
	stream    []byte
	hasStream bool
}

func parsePDFObjects(t *testing.T, data []byte) map[int]pdfObject {
	t.Helper()
	startMatch := regexp.MustCompile(`startxref\n(\d+)\n%%EOF`).FindSubmatch(data)
	if startMatch == nil {
		t.Fatal("missing startxref")
	}
	xrefOffset, err := strconv.Atoi(string(startMatch[1]))
	if err != nil || xrefOffset < 0 || xrefOffset >= len(data) {
		t.Fatalf("invalid startxref %q", startMatch[1])
	}
	lines := strings.Split(string(data[xrefOffset:]), "\n")
	if len(lines) < 2 || lines[0] != "xref" {
		t.Fatalf("invalid xref section: %q", lines[:min(len(lines), 2)])
	}
	header := strings.Fields(lines[1])
	if len(header) != 2 || header[0] != "0" {
		t.Fatalf("invalid xref header %q", lines[1])
	}
	size, err := strconv.Atoi(header[1])
	if err != nil || size < 1 || len(lines) < 2+size {
		t.Fatalf("invalid xref size %q", lines[1])
	}
	offsets := make([]int, size)
	for id := 0; id < size; id++ {
		fields := strings.Fields(lines[2+id])
		if len(fields) < 3 {
			t.Fatalf("invalid xref entry %d: %q", id, lines[2+id])
		}
		offset, err := strconv.Atoi(fields[0])
		if err != nil {
			t.Fatalf("invalid xref offset for %d: %v", id, err)
		}
		offsets[id] = offset
		if fields[2] == "n" {
			prefix := strconv.Itoa(id) + " 0 obj\n"
			if offset < 0 || offset+len(prefix) > len(data) || string(data[offset:offset+len(prefix)]) != prefix {
				t.Fatalf("xref offset %d does not point at %q", id, prefix)
			}
		}
	}
	objects := make(map[int]pdfObject)
	for id := 1; id < size; id++ {
		offset := offsets[id]
		if offset <= 0 {
			continue
		}
		end := len(data)
		for other := 1; other < size; other++ {
			if offsets[other] > offset && offsets[other] < end {
				end = offsets[other]
			}
		}
		if xrefOffset < end {
			end = xrefOffset
		}
		raw := string(data[offset:end])
		if !strings.HasPrefix(raw, strconv.Itoa(id)+" 0 obj\n") {
			t.Fatalf("object %d header mismatch", id)
		}
		content := strings.TrimPrefix(raw, strconv.Itoa(id)+" 0 obj\n")
		if idx := strings.Index(content, "\nendobj\n"); idx >= 0 && !strings.Contains(content[:idx], "\nstream\n") {
			objects[id] = pdfObject{body: strings.TrimSuffix(content[:idx], "\n")}
			continue
		}
		streamStart := strings.Index(content, "\nstream\n")
		if streamStart < 0 {
			t.Fatalf("object %d has neither body nor stream", id)
		}
		streamEnd := strings.Index(content[streamStart+8:], "\nendstream\n")
		if streamEnd < 0 {
			t.Fatalf("object %d stream has no endstream", id)
		}
		objects[id] = pdfObject{
			body:      content[:streamStart],
			stream:    append([]byte(nil), content[streamStart+8:streamStart+8+streamEnd]...),
			hasStream: true,
		}
	}
	return objects
}

func pdfStreams(t *testing.T, data []byte) []pdfStream {
	t.Helper()
	objects := parsePDFObjects(t, data)
	ids := make([]int, 0, len(objects))
	for id := range objects {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	streams := make([]pdfStream, 0)
	for _, id := range ids {
		obj := objects[id]
		if !obj.hasStream {
			continue
		}
		payload := obj.stream
		if strings.Contains(obj.body, "/FlateDecode") {
			reader, err := zlib.NewReader(bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("open stream %d: %v", id, err)
			}
			decoded, err := io.ReadAll(reader)
			_ = reader.Close()
			if err != nil {
				t.Fatalf("inflate stream %d: %v", id, err)
			}
			payload = decoded
		}
		streams = append(streams, pdfStream{id: id, dict: obj.body, bytes: payload})
	}
	return streams
}

// pageStreams returns the decoded content streams referenced by /Type /Page
// objects, in page order.
func pageStreams(t *testing.T, data []byte) []byte {
	t.Helper()
	objects := parsePDFObjects(t, data)
	streams := make(map[int][]byte)
	for _, stream := range pdfStreams(t, data) {
		streams[stream.id] = stream.bytes
	}
	pageRe := regexp.MustCompile(`/Type /Page\b.*?/Contents (\d+) 0 R`)
	refs := make([]int, 0)
	for _, obj := range objects {
		if !strings.HasPrefix(obj.body, "<< /Type /Page ") {
			continue
		}
		match := pageRe.FindStringSubmatch(obj.body)
		if match == nil {
			t.Fatalf("page object has no contents: %s", obj.body)
		}
		ref, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatalf("parse content ref: %v", err)
		}
		refs = append(refs, ref)
	}
	sort.Ints(refs)
	var buf bytes.Buffer
	for _, ref := range refs {
		stream, ok := streams[ref]
		if !ok {
			t.Fatalf("missing content stream %d", ref)
		}
		buf.Write(stream)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func TestNewDefaultsAndValidation(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Unit != UnitMillimeter || cfg.Orientation != Portrait || cfg.PageFormat != PageA4 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.AutoPageBreak == nil || !*cfg.AutoPageBreak || !cfg.Compression {
		t.Fatalf("auto page break and compression should default to enabled: %+v", cfg)
	}

	doc := mustDocument(t)
	if doc.Err() != nil {
		t.Fatalf("Err() = %v", doc.Err())
	}
	doc.SetFont("Helvetica", "", 12)
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	doc.Text(20, 30, "Hello, PDF")
	data := mustBytes(t, doc)
	if !bytes.HasPrefix(data, []byte("%PDF-1.7\n")) {
		t.Fatalf("missing PDF 1.7 header: %q", data[:min(len(data), 16)])
	}
	if !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		t.Fatal("missing EOF marker")
	}

	cases := []struct {
		name string
		opts []Option
		want error
	}{
		{"bad unit", []Option{WithUnit(Unit("px"))}, ErrInvalidOption},
		{"bad orientation", []Option{WithOrientation(Orientation("diagonal"))}, ErrInvalidOption},
		{"bad page format", []Option{WithPageFormat(PageFormat("B7"))}, ErrInvalidOption},
		{"bad custom size", []Option{WithCustomSize(0, 10)}, ErrInvalidOption},
		{"NaN custom size", []Option{WithCustomSize(10, -1)}, ErrInvalidOption},
		{"bad margin", []Option{WithMargins(-1, 0, 0)}, ErrInvalidOption},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(tc.opts...); !errors.Is(err, tc.want) {
				t.Fatalf("New error = %v, want %v", err, tc.want)
			}
		})
	}

	// First error is sticky and typed.
	doc = mustDocument(t)
	err := doc.SetFont("NoSuchFont", "", 12)
	if !errors.Is(err, ErrFontNotFound) {
		t.Fatalf("SetFont error = %v, want ErrFontNotFound", err)
	}
	if addErr := doc.AddPage(); addErr == nil || !errors.Is(addErr, ErrFontNotFound) {
		t.Fatalf("AddPage after error = %v, want sticky ErrFontNotFound", addErr)
	}
	if _, err := doc.Bytes(); !errors.Is(err, ErrFontNotFound) {
		t.Fatalf("Bytes after error = %v, want sticky ErrFontNotFound", err)
	}
	var typed *Error
	if !errors.As(doc.Err(), &typed) || typed.Op != "set font" || typed.Cause == nil {
		t.Fatalf("Err() = %#v, want *Error with op and cause", doc.Err())
	}
}

func TestStandardPageSizesAndUnits(t *testing.T) {
	cases := []struct {
		format PageFormat
		w, h   float64
	}{
		{PageA4, 595.28, 841.89},
		{PageA3, 841.89, 1190.55},
		{PageLetter, 612, 792},
		{PageLegal, 612, 1008},
		{PageTabloid, 792, 1224},
		{PageA5, 420.94, 595.28},
	}
	for _, tc := range cases {
		size, ok := StandardSize(tc.format)
		if !ok || !nearFloat(size.Width, tc.w, 0.001) || !nearFloat(size.Height, tc.h, 0.001) {
			t.Errorf("StandardSize(%s) = %+v, %v; want %.2fx%.2f", tc.format, size, ok, tc.w, tc.h)
		}
		if parsed, ok := ParsePageFormat(strings.ToLower(string(tc.format))); !ok || parsed != tc.format {
			t.Errorf("ParsePageFormat(%q) = %q, %v", tc.format, parsed, ok)
		}
	}
	if _, ok := StandardSize(PageFormat("NOPE")); ok {
		t.Fatal("unknown format should not resolve")
	}

	doc := mustDocument(t,
		WithUnit(UnitPoint),
		WithPageFormat(PageLetter),
		WithOrientation(Landscape),
		WithMargins(0, 0, 0),
	)
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	size, unit := doc.PageSize(1)
	if unit != UnitPoint || !nearFloat(size.Width, 792, 0.001) || !nearFloat(size.Height, 612, 0.001) {
		t.Fatalf("PageSize = %+v %s", size, unit)
	}
	if err := doc.AddPageFormat(Portrait, Size{Width: 200, Height: 100}); err != nil {
		t.Fatalf("AddPageFormat: %v", err)
	}
	size, _ = doc.PageSize(2)
	if !nearFloat(size.Width, 200, 0.001) || !nearFloat(size.Height, 100, 0.001) {
		t.Fatalf("AddPageFormat portrait = %+v", size)
	}
	if err := doc.AddPageFormat(Landscape, Size{Width: 200, Height: 100}); err != nil {
		t.Fatalf("AddPageFormat landscape: %v", err)
	}
	size, _ = doc.PageSize(3)
	if !nearFloat(size.Width, 100, 0.001) || !nearFloat(size.Height, 200, 0.001) {
		t.Fatalf("AddPageFormat landscape = %+v", size)
	}
	data := mustBytes(t, doc)
	requireContains(t, data, "/MediaBox [0 0 792 612]", "/MediaBox [0 0 200 100]", "/MediaBox [0 0 100 200]")

	mmDoc := mustDocument(t, WithUnit(UnitMillimeter), WithCustomSize(100, 50))
	if err := mmDoc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	if err := mmDoc.AddPageFormat(Portrait, Size{Width: 100, Height: 50}); err != nil {
		t.Fatalf("AddPageFormat: %v", err)
	}
	size, unit = mmDoc.PageSize(1)
	if unit != UnitMillimeter || !nearFloat(size.Width, 100, 0.001) || !nearFloat(size.Height, 50, 0.001) {
		t.Fatalf("PageSize mm = %+v %s", size, unit)
	}
	mmData := mustBytes(t, mmDoc)
	// 100 mm = 283.46457 pt, 50 mm = 141.73228 pt.
	requireContains(t, mmData, "/MediaBox [0 0 283.46457 141.73228]")
}

func TestOutputContractAndClosedBehavior(t *testing.T) {
	doc := mustDocument(t)
	doc.SetFont("Helvetica", "", 12)
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	doc.Text(10, 20, "cached")
	first := mustBytes(t, doc)
	second := mustBytes(t, doc)
	if !bytes.Equal(first, second) {
		t.Fatal("Bytes should return cached identical output")
	}
	path := filepath.Join(t.TempDir(), "out.pdf")
	if err := doc.OutputFileAndClose(path); err != nil {
		t.Fatalf("OutputFileAndClose: %v", err)
	}
	written, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(written, first) {
		t.Fatalf("file output mismatch: %v", err)
	}

	// Mutating calls after finalization report ErrClosed.
	closed := mustDocument(t)
	closed.SetFont("Helvetica", "", 12)
	closed.AddPage()
	closed.Text(10, 20, "closed")
	_ = mustBytes(t, closed)
	if err := closed.SetFont("Helvetica", "B", 12); !errors.Is(err, ErrClosed) {
		t.Fatalf("SetFont after close = %v, want ErrClosed", err)
	}
	if err := closed.AddPage(); !errors.Is(err, ErrClosed) {
		t.Fatalf("AddPage after close = %v, want ErrClosed", err)
	}

	doc2 := mustDocument(t)
	doc2.SetFont("Helvetica", "", 12)
	doc2.AddPage()
	doc2.Text(10, 20, "writer")
	var buf bytes.Buffer
	if err := doc2.Output(&buf); err != nil || !bytes.Equal(buf.Bytes(), mustBytes(t, doc2)) {
		t.Fatalf("Output: %v", err)
	}

	doc3 := mustDocument(t)
	doc3.SetFont("Helvetica", "", 12)
	doc3.AddPage()
	if err := doc3.SaveFile(filepath.Join(t.TempDir(), "save.pdf")); err != nil {
		t.Fatalf("SaveFile: %v", err)
	}

	doc4 := mustDocument(t)
	if err := doc4.OutputFileAndClose(""); !errors.Is(err, ErrOutput) {
		t.Fatalf("empty output path = %v, want ErrOutput", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestOutputWriterError(t *testing.T) {
	doc := mustDocument(t)
	doc.SetFont("Helvetica", "", 12)
	doc.AddPage()
	doc.Text(10, 20, "x")
	if err := doc.Output(failingWriter{}); !errors.Is(err, ErrOutput) {
		t.Fatalf("Output to failing writer = %v, want ErrOutput", err)
	}
}

func TestMetadataDatesAndDeterministicOutput(t *testing.T) {
	build := func() []byte {
		doc := mustDocument(t,
			WithMetadata(Metadata{
				Title:    "Café — Report",
				Author:   "Ada Lovelace",
				Subject:  "Quarterly (final)",
				Keywords: "pdf, test",
				Creator:  "pdfgen tests",
				Producer: "Custom Producer",
			}),
			WithDeterministicOutput(true),
		)
		doc.SetLanguage("es-AR")
		doc.SetFont("Helvetica", "", 12)
		if err := doc.AddPage(); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
		doc.Text(10, 20, "metadata")
		return mustBytes(t, doc)
	}
	first := build()
	second := build()
	if !bytes.Equal(first, second) {
		t.Fatal("deterministic output should produce identical bytes")
	}
	requireContains(t, first,
		"/Title <FEFF", // non-ASCII metadata is UTF-16BE with BOM
		"/Author (Ada Lovelace)",
		"/Subject (Quarterly \\(final\\))",
		"/Keywords (pdf, test)",
		"/Creator (pdfgen tests)",
		"/Producer (Custom Producer)",
		"/CreationDate (D:20000101000000)",
		"/ModDate (D:20000101000000)",
		"/Lang (es-AR)",
	)

	doc := mustDocument(t)
	doc.SetCreationDate(time.Date(2024, 2, 3, 4, 5, 6, 0, time.UTC))
	doc.SetModificationDate(time.Date(2024, 2, 3, 4, 5, 7, 0, time.UTC))
	doc.SetTitle("Explicit")
	doc.SetFont("Helvetica", "", 12)
	doc.AddPage()
	doc.Text(10, 20, "dates")
	data := mustBytes(t, doc)
	requireContains(t, data, "/CreationDate (D:20240203040506)", "/ModDate (D:20240203040507)", "/Title (Explicit)")
}

func TestCoreFontsTextAndCells(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithMargins(15, 15, 15),
		WithAutoPageBreak(false, 0),
	)
	doc.AddPage()
	for _, tc := range []struct {
		family, style string
		size          float64
	}{
		{"Helvetica", "", 12},
		{"Helvetica", "B", 12},
		{"Helvetica", "I", 10},
		{"Helvetica", "BI", 9},
		{"Times", "", 11},
		{"Courier", "B", 10},
	} {
		if err := doc.SetFont(tc.family, tc.style, tc.size); err != nil {
			t.Fatalf("SetFont(%s, %s): %v", tc.family, tc.style, err)
		}
		if width := doc.GetStringWidth("Hello world"); width <= 0 {
			t.Fatalf("width for %s %s = %v", tc.family, tc.style, width)
		}
		desc := doc.GetFontDesc(tc.family, tc.style)
		if desc.Ascent <= 0 || desc.Descent >= 0 {
			t.Errorf("font descriptor %s %s = %+v", tc.family, tc.style, desc)
		}
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	widthRegular := doc.GetStringWidth("Bold")
	if err := doc.SetFont("Helvetica", "B", 12); err != nil {
		t.Fatal(err)
	}
	if doc.GetStringWidth("Bold") <= 0 || widthRegular <= 0 {
		t.Fatal("expected positive Helvetica widths")
	}
	if err := doc.SetFont("Helvetica", "", 0); err != nil {
		t.Fatalf("SetFont with size 0 should keep current size: %v", err)
	}
	if pt, _ := doc.GetFontSize(); !nearFloat(pt, 12, 0.001) {
		t.Fatalf("font size = %v, want 12", pt)
	}

	doc.SetFillColor(RGB(230, 240, 250))
	doc.SetDrawColor(RGB(10, 20, 30))
	doc.SetTextColor(RGB(40, 50, 60))
	doc.SetFont("Helvetica", "", 12)
	doc.SetXY(15, 25)
	doc.Text(15, 20, "café €")
	doc.CellFormat(40, 8, "Left", CellOptions{Border: BorderFull, Fill: true, LineBreak: LineBreakNext})
	if _, y := doc.GetXY(); !nearFloat(y, 33, 0.001) {
		t.Fatalf("y after cell = %v, want 33", y)
	}
	doc.CellFormat(40, 8, "Centered", CellOptions{Align: AlignCenter})
	if x, _ := doc.GetXY(); !nearFloat(x, 55, 0.001) {
		t.Fatalf("x after cell = %v, want 55", x)
	}
	doc.Ln(2)
	doc.MultiCell(40, 5, "This sentence wraps over several lines inside a narrow cell", MultiCellOptions{
		Border: BorderFull,
		Align:  AlignJustify,
	})
	if _, y := doc.GetXY(); y <= 40 {
		t.Fatalf("MultiCell did not advance y: %v", y)
	}

	doc.SetFont("Courier", "", 10)
	data := mustBytes(t, doc)
	stream := pageStreams(t, data)
	if n := bytes.Count(stream, []byte("BT /")); n < 5 {
		t.Fatalf("expected multiple text objects, got %d:\n%s", n, stream)
	}
	if bytes.Count(stream, []byte(" re S")) == 0 || bytes.Count(stream, []byte(" re f")) == 0 {
		t.Fatalf("expected bordered and filled rectangles in stream:\n%s", stream)
	}
	if !bytes.Contains(stream, []byte("(caf\xe9 \x80)")) {
		// WinAnsi encoding maps é to 0xE9 and € to 0x80.
		t.Fatalf("expected WinAnsi encoded core-font text in stream:\n%q", stream)
	}
	requireContains(t, data, "/BaseFont /Helvetica", "/BaseFont /Helvetica-Bold", "/BaseFont /Times-Roman", "/BaseFont /Courier", "/Encoding /WinAnsiEncoding")
}

func TestAutoPageBreakHeaderFooterAndAliases(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithMargins(15, 15, 15),
		WithAutoPageBreak(true, 20),
	)
	doc.AliasNbPages("{nb}")
	doc.SetFont("Times", "I", 11)
	doc.SetTextColor(RGB(1, 2, 3))

	headers, footers := 0, 0
	doc.SetHeaderFuncMode(func() {
		headers++
		doc.SetFont("Helvetica", "B", 9)
		doc.SetTextColor(RGB(0, 0, 255))
		doc.SetXY(15, 5)
		doc.CellFormat(0, 6, "Header", CellOptions{Align: AlignCenter})
	}, true)
	doc.SetFooterFunc(func() {
		footers++
		doc.SetFont("Helvetica", "", 9)
		doc.SetXY(15, -10)
		doc.Cell(0, 6, "Footer")
	})

	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	if headers != 1 {
		t.Fatalf("header calls = %d, want 1", headers)
	}
	if x, y := doc.GetXY(); !nearFloat(x, 15, 0.001) || !nearFloat(y, 15, 0.001) {
		t.Fatalf("header home mode cursor = (%v, %v), want (15, 15)", x, y)
	}
	if doc.GetTextColor() != (Color{R: 1, G: 2, B: 3}) {
		t.Fatalf("text color after header = %+v, want restored", doc.GetTextColor())
	}
	if pt, _ := doc.GetFontSize(); !nearFloat(pt, 11, 0.001) {
		t.Fatalf("font size after header = %v, want 11", pt)
	}

	doc.Text(15, 30, "Page {nb}")
	doc.SetXY(15, 290)
	doc.CellFormat(40, 20, "After break", CellOptions{LineBreak: LineBreakNext})
	if doc.PageCount() != 2 {
		t.Fatalf("page count = %d, want 2 after auto break", doc.PageCount())
	}
	if headers != 2 || footers != 1 {
		t.Fatalf("callbacks before output: headers=%d footers=%d, want 2 and 1", headers, footers)
	}
	data := mustBytes(t, doc)
	if footers != 2 {
		t.Fatalf("footer calls after output = %d, want 2", footers)
	}
	stream := pageStreams(t, data)
	if bytes.Contains(stream, []byte("{nb}")) {
		t.Fatalf("page count alias was not replaced:\n%s", stream)
	}
	if bytes.Count(stream, []byte("(Header)")) != 2 || bytes.Count(stream, []byte("(Footer)")) != 2 {
		t.Fatalf("expected header/footer on both pages:\n%s", stream)
	}
	if !bytes.Contains(stream, []byte("Page 2")) {
		t.Fatalf("expected replaced page count text:\n%s", stream)
	}
}

func expectedUTF16Hex(text string) string {
	units := utf16.Encode([]rune(text))
	raw := make([]byte, len(units)*2)
	for i, u := range units {
		raw[i*2] = byte(u >> 8)
		raw[i*2+1] = byte(u)
	}
	return "<" + strings.ToUpper(hex.EncodeToString(raw)) + ">"
}

func TestEmbeddedTTFSubsetAndUnicode(t *testing.T) {
	fontPath := filepath.Join("testdata", "NotoSans-TestSubset.ttf")
	fontData, err := os.ReadFile(fontPath)
	if err != nil {
		t.Fatalf("read test font: %v", err)
	}

	build := func() []byte {
		doc := mustDocument(t, WithPageFormat(PageA4), WithDeterministicOutput(true))
		if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
			t.Fatalf("AddUTF8FontFromBytes: %v", err)
		}
		if err := doc.AddUTF8FontReader("Noto", "B", bytes.NewReader(fontData)); err != nil {
			t.Fatalf("AddUTF8FontReader: %v", err)
		}
		if err := doc.AddUTF8FontFile("NotoFile", "", fontPath); err != nil {
			t.Fatalf("AddUTF8FontFile: %v", err)
		}
		doc.AliasNbPages("{nb}")
		if err := doc.AddPage(); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
		if err := doc.SetFont("Noto", "", 14); err != nil {
			t.Fatalf("SetFont TTF: %v", err)
		}
		desc := doc.GetFontDesc("Noto", "")
		if desc.Ascent <= 0 || desc.Descent >= 0 || desc.BBox[0] >= desc.BBox[2] {
			t.Fatalf("TTF descriptor = %+v", desc)
		}
		if width := doc.GetStringWidth("Café — €"); width <= 0 {
			t.Fatalf("TTF width = %v", width)
		}
		doc.Text(20, 30, "Café — PDF")
		doc.CellFormat(0, 8, "Page {page} of {nb}", CellOptions{LineBreak: LineBreakNext})
		if err := doc.SetFont("Noto", "B", 12); err != nil {
			t.Fatalf("SetFont TTF bold: %v", err)
		}
		doc.Text(20, 50, "Bold ñ")
		if err := doc.SetFont("NotoFile", "", 10); err != nil {
			t.Fatalf("SetFont file TTF: %v", err)
		}
		doc.Text(20, 62, "File font")
		return mustBytes(t, doc)
	}
	first := build()
	second := build()
	if !bytes.Equal(first, second) {
		t.Fatal("embedded TTF determinism failed")
	}
	requireContains(t, first,
		"/Subtype /Type0",
		"/Subtype /CIDFontType2",
		"/Encoding /Identity-H",
		"/FontFile2",
		"/CIDToGIDMap",
		"/ToUnicode",
	)
	stream := pageStreams(t, first)
	if !bytes.Contains(stream, []byte(expectedUTF16Hex("Café — PDF"))) {
		t.Fatalf("page stream missing encoded Unicode text:\n%s", stream)
	}
	if bytes.Contains(stream, []byte("{nb}")) {
		t.Fatal("alias was not replaced in embedded-font text")
	}
	if !bytes.Contains(stream, []byte(expectedUTF16Hex("Page {page} of 1"))) {
		t.Fatalf("page count alias replacement in UTF-16 text not found:\n%s", stream)
	}

	// Invalid font registrations fail with typed errors.
	bad := mustDocument(t)
	if err := bad.AddUTF8FontFromBytes("", "", fontData); !errors.Is(err, ErrInvalidFont) {
		t.Fatalf("empty family = %v", err)
	}
	bad2 := mustDocument(t)
	if err := bad2.AddUTF8FontFromBytes("X", "", []byte("not a font")); !errors.Is(err, ErrInvalidFont) {
		t.Fatalf("garbage font = %v", err)
	}
	bad3 := mustDocument(t)
	if err := bad3.AddUTF8FontReader("X", "", nil); !errors.Is(err, ErrInvalidFont) {
		t.Fatalf("nil font reader = %v", err)
	}
}

func encodeTestPNG(t *testing.T, width, height int, withAlpha bool) []byte {
	t.Helper()
	var img image.Image
	if withAlpha {
		canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				canvas.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 20), G: uint8(y * 30), B: 90, A: uint8(100 + (x+y)*10)})
			}
		}
		img = canvas
	} else {
		canvas := image.NewRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				canvas.SetRGBA(x, y, color.RGBA{R: uint8(x * 20), G: uint8(y * 30), B: 90, A: 255})
			}
		}
		img = canvas
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func encodeTestJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.SetRGBA(x, y, color.RGBA{R: uint8(x * 10), G: uint8(y * 20), B: 140, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func encodeTestGIF(t *testing.T, width, height int) []byte {
	t.Helper()
	palette := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}}
	canvas := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.SetColorIndex(x, y, uint8((x+y)%3))
		}
	}
	var buf bytes.Buffer
	if err := gif.Encode(&buf, canvas, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	return buf.Bytes()
}

func TestImagesPNGJPEGGIFAlphaAndDedupe(t *testing.T) {
	pngData := encodeTestPNG(t, 8, 6, true)
	jpegData := encodeTestJPEG(t, 12, 9)
	gifData := encodeTestGIF(t, 5, 4)

	doc := mustDocument(t, WithUnit(UnitMillimeter), WithPageFormat(PageA4))
	if err := doc.RegisterImageBytes("png", pngData, ImageOptions{ImageType: ImageTypePNG}); err != nil {
		t.Fatalf("register png: %v", err)
	}
	if err := doc.RegisterImageOptionsReader("png-copy", ImageOptions{ImageType: ImageTypePNG}, bytes.NewReader(pngData)); err != nil {
		t.Fatalf("register png copy: %v", err)
	}
	if err := doc.RegisterImageBytes("jpeg", jpegData, ImageOptions{ImageType: ImageTypeJPEG}); err != nil {
		t.Fatalf("register jpeg: %v", err)
	}
	if err := doc.RegisterImageOptionsReader("gif", ImageOptions{ImageType: ImageTypeGIF}, bytes.NewReader(gifData)); err != nil {
		t.Fatalf("register gif: %v", err)
	}
	if w, h, _, ok := doc.ImageInfo("png"); !ok || w != 8 || h != 6 {
		t.Fatalf("ImageInfo png = %d x %d, %v", w, h, ok)
	}
	if _, _, _, ok := doc.ImageInfo("missing"); ok {
		t.Fatal("missing image should not resolve")
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := doc.ImageOptions("png", 10, 10, 40, 30, false, ImageOptions{}); err != nil {
		t.Fatalf("draw png: %v", err)
	}
	if err := doc.ImageOptions("png-copy", 60, 10, 0, 20, false, ImageOptions{}); err != nil {
		t.Fatalf("draw png copy: %v", err)
	}
	if err := doc.ImageOptions("jpeg", 10, 60, 0, 0, false, ImageOptions{}); err != nil {
		t.Fatalf("draw jpeg: %v", err)
	}
	if err := doc.ImageOptions("gif", 60, 60, 20, 0, false, ImageOptions{}); err != nil {
		t.Fatalf("draw gif: %v", err)
	}
	data := mustBytes(t, doc)
	if got := strings.Count(string(data), "/Subtype /Image"); got != 4 {
		// Three unique images plus one alpha soft mask for the PNG.
		t.Fatalf("image XObject count = %d, want 4", got)
	}
	requireContains(t, data,
		"/ColorSpace /DeviceRGB",
		"/ColorSpace /DeviceGray",
		"/Filter /DCTDecode",
		"/SMask",
		"/XObject << /I1", "/I2", "/I3",
	)
	stream := pageStreams(t, data)
	if n := bytes.Count(stream, []byte(" Do Q")); n != 4 {
		t.Fatalf("image draw count = %d, want 4:\n%s", n, stream)
	}

	// File registration and lazy path loading in ImageOptions.
	jpegPath := filepath.Join(t.TempDir(), "photo.jpg")
	if err := os.WriteFile(jpegPath, jpegData, 0o644); err != nil {
		t.Fatal(err)
	}
	fileDoc := mustDocument(t)
	if err := fileDoc.RegisterImageFile(jpegPath, ImageOptions{ReadDPI: true}); err != nil {
		t.Fatalf("RegisterImageFile: %v", err)
	}
	if err := fileDoc.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := fileDoc.ImageOptions(jpegPath, 5, 5, 2, 0, false, ImageOptions{}); err != nil {
		t.Fatalf("lazy file image: %v", err)
	}
	if err := fileDoc.ImageOptions("absent", 0, 0, 10, 10, false, ImageOptions{}); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("missing image error = %v, want ErrInvalidImage", err)
	}

	badDoc := mustDocument(t)
	if err := badDoc.RegisterImageBytes("bad", []byte("nope"), ImageOptions{ImageType: ImageTypePNG}); !errors.Is(err, ErrInvalidImage) {
		t.Fatalf("bad png error = %v", err)
	}
	unsupported := mustDocument(t)
	if err := unsupported.RegisterImageBytes("bad", []byte("nope"), ImageOptions{ImageType: ImageType("webp")}); !errors.Is(err, ErrUnsupportedImage) {
		t.Fatalf("unsupported image type error = %v", err)
	}
}

func TestImagesFlowAspectAndNegativePosition(t *testing.T) {
	pngData := encodeTestPNG(t, 20, 10, false)
	doc := mustDocument(t,
		WithUnit(UnitPoint),
		WithCustomSize(200, 200),
		WithMargins(0, 0, 0),
		WithAutoPageBreak(true, 20),
	)
	if err := doc.RegisterImageBytes("wide", pngData, ImageOptions{ImageType: ImageTypePNG}); err != nil {
		t.Fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	// aspect-preserving placement from height
	if err := doc.ImageOptions("wide", -1, -1, 0, 50, false, ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	// negative x without AllowNegativePosition uses current cursor x
	if err := doc.ImageOptions("wide", -10, 80, 40, 20, false, ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	// flow placement near bottom triggers a page break
	doc.SetXY(0, 170)
	if err := doc.ImageOptions("wide", 0, 0, 100, 50, true, ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	if doc.PageCount() != 2 {
		t.Fatalf("page count = %d, want 2 after flowing image", doc.PageCount())
	}
	// negative x allowed when requested
	if err := doc.ImageOptions("wide", -20, 20, 60, 30, false, ImageOptions{AllowNegativePosition: true}); err != nil {
		t.Fatal(err)
	}
	data := mustBytes(t, doc)
	stream := pageStreams(t, data)
	// 20x10 aspect: height 50 -> width 100pt. Flow image 100x50 and final 60x30.
	if !bytes.Contains(stream, []byte("100 0 0 50 0 150 cm")) {
		t.Fatalf("expected aspect-preserving flow image transform:\n%s", stream)
	}
	if !bytes.Contains(stream, []byte("60 0 0 30 -20 150 cm")) {
		t.Fatalf("expected negative x placement transform:\n%s", stream)
	}
}

func TestDrawingShapesPathsClipAlphaAndLinks(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithMargins(15, 15, 15),
		WithAutoPageBreak(false, 0),
	)
	doc.SetFont("Helvetica", "", 10)
	if err := doc.AddPage(); err != nil {
		t.Fatal(err)
	}
	doc.SetDrawColor(RGB(10, 20, 30))
	doc.SetFillColor(RGB(200, 100, 50))
	doc.SetLineWidth(0.5)
	doc.SetLineCap(LineCapRound)
	doc.SetLineJoin(LineJoinBevel)
	doc.SetDashPattern([]float64{2, 1}, 0)
	doc.Line(10, 10, 50, 10)
	doc.Rect(10, 20, 30, 15, PaintFillStroke)
	doc.RoundedRect(50, 20, 30, 20, 3, "12", PaintFill)
	doc.Circle(20, 60, 10, PaintStroke)
	doc.Ellipse(60, 60, 15, 8, 30, PaintFill)
	doc.Polygon([]Point{{X: 10, Y: 80}, {X: 30, Y: 90}, {X: 20, Y: 100}}, PaintFillStroke)
	doc.MoveTo(10, 110)
	doc.LineTo(30, 120)
	doc.CurveTo(40, 125, 50, 110)
	doc.CurveBezierTo(60, 100, 70, 120, 80, 110)
	doc.ClosePath()
	doc.DrawPath(PaintStroke)

	doc.SetAlpha(0.5, 0.25, BlendMultiply)
	doc.Rect(10, 130, 20, 10, PaintFill)
	doc.ClipRect(50, 130, 20, 10, false)
	doc.Text(52, 136, "clipped")
	doc.ClipEnd()
	doc.SetPageBox("crop", 10, 10, 100, 150)
	doc.SetCropBox(12, 12, 96, 146)
	doc.SetPageRotation(90)
	doc.LinkString(10, 10, 30, 10, "https://example.com/docs")
	doc.LinkPage(50, 10, 30, 10, 1, 0)
	doc.AddBookmark(0, "Chapter", 1, 0)
	doc.AddBookmark(1, "Section", 1, 5)

	data := mustBytes(t, doc)
	stream := pageStreams(t, data)
	for _, op := range []string{" m\n", " l\n", " c\n", " v\n", " re ", "S\n", "B\n", "f\n", "h\n", "W n", "Q", "/GS1 gs"} {
		if !bytes.Contains(stream, []byte(op)) {
			t.Errorf("content stream missing operator %q:\n%s", op, stream)
		}
	}
	if !bytes.Contains(stream, []byte("q\n")) {
		t.Fatalf("clipping should open a q graphics state:\n%s", stream)
	}
	requireContains(t, data,
		"/ExtGState << /GS1",
		"/ca 0.5",
		"/CA 0.25",
		"/BM /Multiply",
		"/CropBox [34.01575 34.01575 306.14173 447.87402]",
		"/Rotate 90",
		"/Subtype /Link",
		"/URI (https://example.com/docs)",
		"/Dest [",
		"/Outlines",
		"/Title (Chapter)",
		"/Title (Section)",
		"/Count 2",
	)

	// Clipping must be closed before adding pages or finalizing.
	openDoc := mustDocument(t)
	openDoc.AddPage()
	openDoc.ClipRect(0, 0, 10, 10, false)
	if err := openDoc.AddPage(); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("AddPage with open clip = %v, want ErrInvalidState", err)
	}
	unbalanced := mustDocument(t)
	unbalanced.AddPage()
	unbalanced.ClipEnd()
	if !errors.Is(unbalanced.Err(), ErrInvalidState) {
		t.Fatalf("ClipEnd without clip = %v, want ErrInvalidState", unbalanced.Err())
	}
	unclosed := mustDocument(t)
	unclosed.AddPage()
	unclosed.ClipRect(0, 0, 10, 10, false)
	if _, err := unclosed.Bytes(); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("Bytes with open clip = %v, want ErrInvalidState", err)
	}
}

func TestHasGlyphReportsFontCoverage(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	doc := mustDocument(t)
	if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		t.Fatalf("AddUTF8FontFromBytes: %v", err)
	}
	if !doc.HasGlyph("Noto", "", 'A') {
		t.Error("embedded font should cover A")
	}
	if doc.HasGlyph("Noto", "", '\u4e2d') {
		t.Error("Latin subset should not cover CJK U+4E2D")
	}
	if !doc.HasGlyph("Helvetica", "", 'A') {
		t.Error("core font should cover A")
	}
	if doc.HasGlyph("Helvetica", "", '\u4e2d') {
		t.Error("core font should not cover CJK U+4E2D")
	}
	if doc.HasGlyph("Missing", "", 'A') {
		t.Error("unregistered font should not report glyph coverage")
	}
}

func TestConcurrentIndependentDocuments(t *testing.T) {
	fontData, err := os.ReadFile(filepath.Join("testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	const workers = 8
	results := make([][]byte, workers)
	errs := make([]error, workers)
	done := make(chan int, workers)
	for i := 0; i < workers; i++ {
		go func(index int) {
			doc, err := New(WithPageFormat(PageA4), WithDeterministicOutput(true))
			if err != nil {
				errs[index] = err
				done <- index
				return
			}
			if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
				errs[index] = err
				done <- index
				return
			}
			if err := doc.AddPage(); err != nil {
				errs[index] = err
				done <- index
				return
			}
			doc.SetFont("Noto", "", 12)
			doc.Text(20, 30, "Concurrent PDF document")
			doc.Rect(20, 40, 100, 20, PaintFillStroke)
			results[index], errs[index] = doc.Bytes()
			done <- index
		}(i)
	}
	for i := 0; i < workers; i++ {
		<-done
	}
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if !bytes.Equal(results[i], results[0]) {
			t.Fatalf("worker %d produced different deterministic output", i)
		}
	}
}

func nearFloat(a, b, tolerance float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff <= tolerance
}
