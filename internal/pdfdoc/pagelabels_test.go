package pdfdoc

import (
	"errors"
	"reflect"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

func reopenPDF(t *testing.T, doc *Document) *Document {
	t.Helper()
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	return reopened
}

func TestPageLabelsRoundTrip(t *testing.T) {
	cases := []struct {
		name   string
		ranges []PageLabelRange
		want   []PageLabelRange
	}{
		{
			name:   "simple decimal",
			ranges: []PageLabelRange{{StartPage: 0, Style: PageLabelStyleDecimal, StartNumber: 1}},
			want:   []PageLabelRange{{StartPage: 0, Style: PageLabelStyleDecimal, StartNumber: 1}},
		},
		{
			name: "multi range prefix start",
			ranges: []PageLabelRange{
				{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "front-", StartNumber: 1},
				{StartPage: 2, Style: PageLabelStyleDecimal, Prefix: "", StartNumber: 5},
				{StartPage: 4, Style: "", Prefix: "Appendix", StartNumber: 1},
			},
			want: []PageLabelRange{
				{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "front-", StartNumber: 1},
				{StartPage: 2, Style: PageLabelStyleDecimal, StartNumber: 5},
				{StartPage: 4, Prefix: "Appendix", StartNumber: 1},
			},
		},
		{
			name: "all styles",
			ranges: []PageLabelRange{
				{StartPage: 0, Style: PageLabelStyleDecimal, StartNumber: 1},
				{StartPage: 1, Style: PageLabelStyleRomanUpper, StartNumber: 2},
				{StartPage: 2, Style: PageLabelStyleRomanLower, StartNumber: 3},
				{StartPage: 3, Style: PageLabelStyleAlphaUpper, StartNumber: 4},
				{StartPage: 4, Style: PageLabelStyleAlphaLower, StartNumber: 0},
			},
			want: []PageLabelRange{
				{StartPage: 0, Style: PageLabelStyleDecimal, StartNumber: 1},
				{StartPage: 1, Style: PageLabelStyleRomanUpper, StartNumber: 2},
				{StartPage: 2, Style: PageLabelStyleRomanLower, StartNumber: 3},
				{StartPage: 3, Style: PageLabelStyleAlphaUpper, StartNumber: 4},
				{StartPage: 4, Style: PageLabelStyleAlphaLower, StartNumber: 1},
			},
		},
		{
			name:   "unicode prefix",
			ranges: []PageLabelRange{{StartPage: 1, Style: PageLabelStyleDecimal, Prefix: "Página ", StartNumber: 7}},
			want:   []PageLabelRange{{StartPage: 1, Style: PageLabelStyleDecimal, Prefix: "Página ", StartNumber: 7}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := openTestDoc(t, 5)
			if err := doc.SetPageLabels(tc.ranges); err != nil {
				t.Fatalf("SetPageLabels: %v", err)
			}
			reopened := reopenPDF(t, doc)
			got, err := reopened.PageLabels()
			if err != nil {
				t.Fatalf("PageLabels: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("labels = %#v, want %#v", got, tc.want)
			}
			report, err := reopened.Inspect()
			if err != nil {
				t.Fatalf("Inspect: %v", err)
			}
			if !report.HasPageLabels || !reflect.DeepEqual(report.PageLabels, tc.want) {
				t.Fatalf("inspect labels = %v / %#v", report.HasPageLabels, report.PageLabels)
			}
		})
	}
}

func TestPageLabelsNumberTreeKids(t *testing.T) {
	doc := openTestDoc(t, 5)
	left := doc.file.AddObject(pdfcore.Dict{
		"Nums": pdfcore.Array{
			pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Name("r")},
			pdfcore.Int(2), pdfcore.Dict{"S": pdfcore.Name("D"), "St": pdfcore.Int(3), "P": pdfcore.EncodeTextString("ch-")},
		},
	})
	doc.catalog["PageLabels"] = pdfcore.Dict{
		"Kids": pdfcore.Array{
			left,
			pdfcore.Dict{
				"Kids": pdfcore.Array{
					pdfcore.Dict{"Nums": pdfcore.Array{
						pdfcore.Int(4), pdfcore.Dict{"S": pdfcore.Name("A"), "P": pdfcore.EncodeTextString("app-")},
					}},
				},
			},
		},
	}
	doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
	reopened := reopenPDF(t, doc)
	got, err := reopened.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels: %v", err)
	}
	want := []PageLabelRange{
		{StartPage: 0, Style: "r", StartNumber: 1},
		{StartPage: 2, Style: "D", Prefix: "ch-", StartNumber: 3},
		{StartPage: 4, Style: "A", Prefix: "app-", StartNumber: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("labels = %#v, want %#v", got, want)
	}
}

func TestPageLabelsClear(t *testing.T) {
	doc := openTestDoc(t, 3)
	ranges := []PageLabelRange{{StartPage: 0, Style: PageLabelStyleDecimal, StartNumber: 1}}
	if err := doc.SetPageLabels(ranges); err != nil {
		t.Fatalf("SetPageLabels: %v", err)
	}
	if err := doc.ClearPageLabels(); err != nil {
		t.Fatalf("ClearPageLabels: %v", err)
	}
	reopened := reopenPDF(t, doc)
	got, err := reopened.PageLabels()
	if err != nil || len(got) != 0 {
		t.Fatalf("after clear = %#v, %v", got, err)
	}
	report, _ := reopened.Inspect()
	if report.HasPageLabels || len(report.PageLabels) != 0 {
		t.Fatalf("inspect after clear = %v %#v", report.HasPageLabels, report.PageLabels)
	}
	if err := reopened.SetPageLabels(ranges); err != nil {
		t.Fatalf("SetPageLabels again: %v", err)
	}
	if err := reopened.SetPageLabels(nil); err != nil {
		t.Fatalf("SetPageLabels(nil): %v", err)
	}
	got, err = reopened.PageLabels()
	if err != nil || len(got) != 0 {
		t.Fatalf("after empty set = %#v, %v", got, err)
	}
}

func TestPageLabelsValidation(t *testing.T) {
	cases := []struct {
		name    string
		pages   int
		ranges  []PageLabelRange
		wantErr bool
	}{
		{name: "negative start page", pages: 3, ranges: []PageLabelRange{{StartPage: -1, Style: "D"}}, wantErr: true},
		{name: "start page equals count", pages: 3, ranges: []PageLabelRange{{StartPage: 3, Style: "D"}}, wantErr: true},
		{name: "unsorted", pages: 3, ranges: []PageLabelRange{{StartPage: 1, Style: "D"}, {StartPage: 0, Style: "D"}}, wantErr: true},
		{name: "duplicate", pages: 3, ranges: []PageLabelRange{{StartPage: 1, Style: "D"}, {StartPage: 1, Style: "r"}}, wantErr: true},
		{name: "invalid style", pages: 3, ranges: []PageLabelRange{{StartPage: 0, Style: "Q"}}, wantErr: true},
		{name: "empty label", pages: 3, ranges: []PageLabelRange{{StartPage: 0}}, wantErr: true},
		{name: "negative start number", pages: 3, ranges: []PageLabelRange{{StartPage: 0, Style: "D", StartNumber: -1}}, wantErr: true},
		{name: "zero pages", pages: 0, ranges: []PageLabelRange{{StartPage: 0, Style: "D"}}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc *Document
			if tc.pages == 0 {
				doc = New()
			} else {
				doc = openTestDoc(t, tc.pages)
			}
			err := doc.SetPageLabels(tc.ranges)
			if tc.wantErr && !errors.Is(err, ErrInvalidPageLabel) {
				t.Fatalf("err = %v, want ErrInvalidPageLabel", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
		})
	}
}

func TestPageLabelsReadMalformed(t *testing.T) {
	cases := []struct {
		name  string
		value pdfcore.Object
	}{
		{name: "not a dictionary", value: pdfcore.Int(4)},
		{name: "nums not array", value: pdfcore.Dict{"Nums": pdfcore.Int(1)}},
		{name: "odd nums", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0)}}},
		{name: "invalid key", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Name("zero"), pdfcore.Dict{"S": pdfcore.Name("D")}}}},
		{name: "entry not dict", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Int(1)}}},
		{name: "invalid style", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Name("Q")}}}},
		{name: "style wrong type", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Int(1)}}}},
		{name: "prefix wrong type", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"P": pdfcore.Int(1)}}}},
		{name: "start zero", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Name("D"), "St": pdfcore.Int(0)}}}},
		{name: "out of bounds", value: pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(5), pdfcore.Dict{"S": pdfcore.Name("D")}}}},
		{name: "kids not array", value: pdfcore.Dict{"Kids": pdfcore.Int(1)}},
		{
			name: "duplicate across kids",
			value: pdfcore.Dict{"Kids": pdfcore.Array{
				pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Name("D")}}},
				pdfcore.Dict{"Nums": pdfcore.Array{pdfcore.Int(0), pdfcore.Dict{"S": pdfcore.Name("r")}}},
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := openTestDoc(t, 5)
			doc.catalog["PageLabels"] = tc.value
			if _, err := doc.PageLabels(); !errors.Is(err, ErrInvalidPageLabel) {
				t.Fatalf("err = %v, want ErrInvalidPageLabel", err)
			}
		})
	}
	t.Run("cycle", func(t *testing.T) {
		doc := openTestDoc(t, 5)
		ref := doc.file.Reserve()
		node := pdfcore.Dict{"Kids": pdfcore.Array{ref}}
		doc.file.SetObject(ref.Num, node)
		doc.catalog["PageLabels"] = ref
		if _, err := doc.PageLabels(); !errors.Is(err, ErrInvalidPageLabel) {
			t.Fatalf("err = %v, want ErrInvalidPageLabel", err)
		}
	})
}

func FuzzPageLabels(f *testing.F) {
	f.Add([]byte(`<< /Nums [0 << /S /r /P (front-) >> 2 << /S /D /St 3 >>] >>`))
	f.Add([]byte(`<< /Kids [<< /Nums [0 << /S /D >>] >> << /Nums [4 << /S /A /P (app-) >>] >>] >>`))
	f.Add([]byte(`<< /Nums [0 << /S /Q >>] >>`))
	f.Add([]byte(`<< /Nums [0] >>`))
	f.Add([]byte(`[1 2 3]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 16<<10 {
			return
		}
		obj, err := pdfcore.ParseObject(data)
		if err != nil {
			return
		}
		file := pdfcore.NewFile()
		catalog, err := file.Catalog()
		if err != nil {
			t.Fatal(err)
		}
		catalog["PageLabels"] = obj
		doc := &Document{
			file:       file,
			catalogRef: pdfcore.Ref{Num: 1},
			catalog:    catalog,
			pages:      make([]*Page, 20),
		}
		labels, err := doc.PageLabels()
		if err != nil {
			if !errors.Is(err, ErrInvalidPageLabel) {
				t.Fatalf("unexpected error: %v", err)
			}
			return
		}
		for i, label := range labels {
			if label.StartPage < 0 || label.StartPage >= 20 {
				t.Fatalf("start page out of range: %+v", label)
			}
			if i > 0 && labels[i-1].StartPage >= label.StartPage {
				t.Fatalf("labels not strictly sorted: %+v", labels)
			}
			if !validPageLabelStyle(label.Style) {
				t.Fatalf("invalid style: %q", label.Style)
			}
			if label.StartNumber < 1 {
				t.Fatalf("invalid start number: %+v", label)
			}
		}
	})
}
