package pdfdoc

import (
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func makeTestDoc(t *testing.T, pages int) []byte {
	t.Helper()
	doc, err := pdfgen.New()
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("font: %v", err)
	}
	for i := 1; i <= pages; i++ {
		if err := doc.AddPage(); err != nil {
			t.Fatalf("add page: %v", err)
		}
		doc.Text(20, 30, "page")
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	return data
}

func openTestDoc(t *testing.T, pages int) *Document {
	t.Helper()
	doc, err := Open(makeTestDoc(t, pages), OpenOptions{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return doc
}

func TestOpenPageCountAndDimensions(t *testing.T) {
	doc := openTestDoc(t, 3)
	if doc.PageCount() != 3 {
		t.Fatalf("page count = %d", doc.PageCount())
	}
	w, h, err := doc.PageDimensions(1)
	if err != nil {
		t.Fatalf("dims: %v", err)
	}
	if w != 595.28 || h != 841.89 {
		t.Fatalf("A4 dims = %v x %v", w, h)
	}
}

func TestExtractPagesAndMerge(t *testing.T) {
	doc := openTestDoc(t, 3)
	extracted, err := doc.ExtractPages([]int{3, 1})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if extracted.PageCount() != 2 {
		t.Fatalf("extracted count = %d", extracted.PageCount())
	}
	data, err := extracted.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("extracted bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen extracted: %v", err)
	}
	if reopened.PageCount() != 2 {
		t.Fatalf("reopened count = %d", reopened.PageCount())
	}

	other := openTestDoc(t, 2)
	merged, err := Merge([]*Document{doc, other})
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if merged.PageCount() != 5 {
		t.Fatalf("merged count = %d", merged.PageCount())
	}
	mergedData, err := merged.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("merged bytes: %v", err)
	}
	rm, err := Open(mergedData, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen merged: %v", err)
	}
	if rm.PageCount() != 5 {
		t.Fatalf("reopened merged count = %d", rm.PageCount())
	}
}

func TestMergeWithRanges(t *testing.T) {
	a := openTestDoc(t, 4)
	b := openTestDoc(t, 3)
	merged, err := MergeWithRanges([]*Document{a, b}, []string{"2-3", "1"})
	if err != nil {
		t.Fatalf("merge ranges: %v", err)
	}
	if merged.PageCount() != 3 {
		t.Fatalf("count = %d, want 3", merged.PageCount())
	}
}

func TestRemoveReorderRotateCrop(t *testing.T) {
	doc := openTestDoc(t, 4)
	if err := doc.RemovePages([]int{2}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if doc.PageCount() != 3 {
		t.Fatalf("count after remove = %d", doc.PageCount())
	}
	if err := doc.ReorderPages([]int{3, 1, 2}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	if err := doc.RotatePages([]int{1}, 90); err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if err := doc.CropMargins([]int{2}, 10, 20, 30, 40); err != nil {
		t.Fatalf("crop: %v", err)
	}
	page1, _ := doc.Page(1)
	if page1.Rotation != 90 {
		t.Fatalf("rotation = %d", page1.Rotation)
	}
	if page1.RotatedWidth() != page1.MediaBox.Height() {
		t.Fatalf("rotated width = %v", page1.RotatedWidth())
	}
	page2, _ := doc.Page(2)
	if !page2.HasCropBox || page2.CropBox.X1 != 10 || page2.CropBox.Y1 != 40 {
		t.Fatalf("crop box = %+v", page2.CropBox)
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.PageCount() != 3 {
		t.Fatalf("reopened count = %d", reopened.PageCount())
	}
	rp1, _ := reopened.Page(1)
	if rp1.Rotation != 90 {
		t.Fatalf("reopened rotation = %d", rp1.Rotation)
	}
	rp2, _ := reopened.Page(2)
	if !rp2.HasCropBox || rp2.CropBox.X1 != 10 {
		t.Fatalf("reopened crop box = %+v", rp2.CropBox)
	}
}

func TestRemoveAllPagesFails(t *testing.T) {
	doc := openTestDoc(t, 2)
	if err := doc.RemovePages([]int{1, 2}); err == nil {
		t.Fatal("expected error removing all pages")
	}
}

func TestParsePageSelection(t *testing.T) {
	cases := []struct {
		spec string
		want []int
	}{
		{"", []int{1, 2, 3, 4, 5}},
		{"2", []int{2}},
		{"1-3", []int{1, 2, 3}},
		{"1-3,5", []int{1, 2, 3, 5}},
		{"even", []int{2, 4}},
		{"odd", []int{1, 3, 5}},
		{"!2,1-5", []int{1, 2, 3, 4, 5}},
		{"1-5,!3", []int{1, 2, 4, 5}},
		{"-2", []int{1, 2}},
		{"4-", []int{4, 5}},
		{"l", []int{5}},
		{"1-,!2", []int{1, 3, 4, 5}},
		{"n2", []int{}},
	}
	for _, tc := range cases {
		got, err := ParsePageSelection(tc.spec, 5)
		if err != nil {
			t.Fatalf("%q: %v", tc.spec, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%q = %v, want %v", tc.spec, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%q = %v, want %v", tc.spec, got, tc.want)
			}
		}
	}
	for _, bad := range []string{"1,,2", "3-1", "0", "x"} {
		if _, err := ParsePageSelection(bad, 5); err == nil {
			t.Fatalf("%q: expected error", bad)
		}
	}
	if _, err := ParsePageSelection("6", 5); err == nil {
		t.Fatal("expected out-of-range error")
	}
}

func TestParseReorderOrderAndSplitRanges(t *testing.T) {
	order, err := ParseReorderOrder("3,1,2", 3)
	if err != nil || len(order) != 3 || order[0] != 3 {
		t.Fatalf("order = %v, %v", order, err)
	}
	if _, err := ParseReorderOrder("1,1,2", 3); err == nil {
		t.Fatal("expected duplicate error")
	}
	ranges, err := ParseSplitRanges("1-2,4", 5)
	if err != nil || len(ranges) != 2 || ranges[1] != [2]int{4, 4} {
		t.Fatalf("ranges = %v, %v", ranges, err)
	}
	if _, err := ParseSplitRanges("1-3,2-4", 5); err == nil {
		t.Fatal("expected overlap error")
	}
}
