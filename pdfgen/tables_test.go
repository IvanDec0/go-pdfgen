package pdfgen

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestTableRendersHeadersRowsAndPagination(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithDeterministicOutput(true),
		WithCompression(false),
	)
	if err := doc.SetFont("Helvetica", "", 10); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	headers := []string{"Item", "Description", "Amount"}
	rows := make([][]string, 0, 45)
	for i := 0; i < 45; i++ {
		rows = append(rows, []string{"Row", "Wrapped description text that should fit inside the column width without trouble", "12.50"})
	}
	opts := TableOptions{
		Columns: []TableColumn{
			{Width: 30, Align: AlignLeft},
			{Align: AlignJustify},
			{Width: 30, Align: AlignRight},
		},
		RepeatHeader: true,
	}
	if err := doc.Table(headers, rows, opts); err != nil {
		t.Fatalf("Table: %v", err)
	}
	if x, _ := doc.GetXY(); !nearFloat(x, 10, 0.001) {
		t.Fatalf("x after table = %v, want left margin 10", x)
	}
	if doc.PageCount() < 2 {
		t.Fatalf("expected paginated table, got %d page(s)", doc.PageCount())
	}
	data := mustBytes(t, doc)
	stream := pageStreams(t, data)
	headerCount := bytes.Count(stream, []byte("(Item)"))
	if headerCount != doc.PageCount() {
		t.Errorf("repeated header drawn %d times across %d pages", headerCount, doc.PageCount())
	}
	rowCount := bytes.Count(stream, []byte("(Row)"))
	if rowCount != len(rows) {
		t.Errorf("row cells drawn %d times, want %d", rowCount, len(rows))
	}
	for _, want := range []string{" re S", " re f", "(Description)", "(Amount)"} {
		if !strings.Contains(string(stream), want) {
			t.Errorf("table content missing %q", want)
		}
	}
	objects := parsePDFObjects(t, data)
	foundBold := false
	for _, obj := range objects {
		if strings.Contains(obj.body, "/BaseFont /Helvetica-Bold") {
			foundBold = true
		}
	}
	if !foundBold {
		t.Error("default table header should use a bold font resource")
	}

	// Deterministic output stays byte-identical.
	doc2 := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithDeterministicOutput(true),
		WithCompression(false),
	)
	if err := doc2.SetFont("Helvetica", "", 10); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc2.Table(headers, rows, opts); err != nil {
		t.Fatalf("Table: %v", err)
	}
	if !bytes.Equal(data, mustBytes(t, doc2)) {
		t.Error("deterministic table output differs between identical documents")
	}
}

func TestTableCustomStyleAndValidation(t *testing.T) {
	doc := mustDocument(t, WithUnit(UnitMillimeter), WithCompression(false))
	if err := doc.SetFont("Times", "", 11); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	style := DefaultTableStyle()
	style.Zebra = false
	style.HeaderFill = White
	style.RowFill = RGB(250, 250, 250)
	style.Border = "LTRB"
	style.MinRowHeight = 8
	style.Padding = 1
	style.LineHeight = 1.1
	if err := doc.Table([]string{"A", "B"}, [][]string{{"1", "2"}, {"3", "4"}}, TableOptions{
		Columns: []TableColumn{{Width: 40}, {Width: 40}},
		Style:   &style,
	}); err != nil {
		t.Fatalf("Table: %v", err)
	}
	stream := string(pageStreams(t, mustBytes(t, doc)))
	if !strings.Contains(stream, " re S") || !strings.Contains(stream, " re f") {
		t.Errorf("styled table missing borders or fill:\n%s", stream)
	}

	noBorder := DefaultTableStyle()
	noBorder.HideBorders = true
	noBorder.NoHeaderFill = true
	noBorder.Zebra = false
	noBorder.RowFill = Color{}
	docNoBorder := mustDocument(t, WithCompression(false))
	if err := docNoBorder.SetFont("Helvetica", "", 10); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := docNoBorder.Table([]string{"H"}, [][]string{{"v"}}, TableOptions{Style: &noBorder}); err != nil {
		t.Fatalf("Table without borders: %v", err)
	}
	noBorderStream := string(pageStreams(t, mustBytes(t, docNoBorder)))
	if strings.Contains(noBorderStream, " re S") || strings.Contains(noBorderStream, " re f") {
		t.Errorf("no-border/no-fill table should not paint rects:\n%s", noBorderStream)
	}

	// Validation failures record typed sticky errors.
	cases := []struct {
		name  string
		heads []string
		rows  [][]string
		opts  TableOptions
	}{
		{"no columns", nil, nil, TableOptions{}},
		{"fixed widths exceed width", []string{"a", "b"}, [][]string{{"1", "2"}}, TableOptions{
			Columns: []TableColumn{{Width: 60}, {Width: 60}}, Width: 100,
		}},
		{"auto columns without room", []string{"a"}, [][]string{{"1"}}, TableOptions{
			Columns: []TableColumn{{Width: 100}, {Width: 10}}, Width: 100,
		}},
		{"negative column width", []string{"a"}, [][]string{{"1"}}, TableOptions{
			Columns: []TableColumn{{Width: -1}},
		}},
		{"column too narrow for padding", []string{"a"}, [][]string{{"1"}}, TableOptions{
			Columns: []TableColumn{{Width: 1}},
			Style:   &TableStyle{Padding: 2},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDocument(t)
			if err := d.SetFont("Helvetica", "", 10); err != nil {
				t.Fatalf("SetFont: %v", err)
			}
			err := d.Table(tc.heads, tc.rows, tc.opts)
			if !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("Table error = %v, want ErrInvalidOption", err)
			}
			if !errors.Is(d.Err(), ErrInvalidOption) {
				t.Fatalf("sticky Err() = %v", d.Err())
			}
		})
	}
}

func TestTableSplitsTallRowsAcrossPages(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithCustomSize(80, 60),
		WithMargins(5, 5, 5),
		WithAutoPageBreak(true, 8),
		WithCompression(false),
	)
	if err := doc.SetFont("Helvetica", "", 9); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	longText := strings.Repeat("alpha beta gamma delta ", 40)
	if err := doc.Table([]string{"Header"}, [][]string{{longText}}, TableOptions{
		Columns:      []TableColumn{{Width: 50}},
		RepeatHeader: true,
	}); err != nil {
		t.Fatalf("Table: %v", err)
	}
	if doc.PageCount() < 2 {
		t.Fatalf("expected a tall row to split across pages, got %d page(s)", doc.PageCount())
	}
	stream := pageStreams(t, mustBytes(t, doc))
	if n := bytes.Count(stream, []byte("(Header)")); n != doc.PageCount() {
		t.Errorf("header repeated %d times on %d pages", n, doc.PageCount())
	}
	if n := bytes.Count(stream, []byte("alpha")); n < 10 {
		t.Errorf("expected wrapped words across pages, found %d occurrences of alpha", n)
	}
}
