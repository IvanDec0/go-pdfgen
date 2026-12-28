package pdfcontent

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

func makeSampleStream() []byte {
	content := []byte(`% content stream test
1 0 0 1 10 20 cm
BT
/F1 12 Tf
[(Hi) -120 <4A6F>] TJ
(a\101\n\(b\)) Tj
(nest(ed)) Tj
<414> Tj
<4 1 4 2> Tj
<< /A 1 /B [true null] >> BDC
EMC
ET
(single) '
2 3 (double) "
q BI /W 2 /H 1 /CS /G /BPC 8 ID `)
	content = append(content, 0x00, 0xff, ' ')
	content = append(content, []byte("EI /Im1 Do Q\n")...)
	return content
}

func findOp(t *testing.T, stream *Stream, operator string) Operation {
	t.Helper()
	for _, op := range stream.Ops {
		if op.Operator == operator {
			return op
		}
	}
	t.Fatalf("operator %q not found; ops=%v", operator, opNames(stream))
	return Operation{}
}

func opNames(stream *Stream) []string {
	out := make([]string, len(stream.Ops))
	for i, op := range stream.Ops {
		out[i] = op.Operator
	}
	return out
}

func TestParseOperatorsOperandsSpansAndInlineImage(t *testing.T) {
	data := makeSampleStream()
	stream, err := Parse(data, Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	wantOps := []string{"cm", "BT", "Tf", "TJ", "Tj", "Tj", "Tj", "Tj", "BDC", "EMC", "ET", "'", "\"", "q", "BI", "Do", "Q"}
	gotOps := opNames(stream)
	if len(gotOps) != len(wantOps) {
		t.Fatalf("ops = %v, want %v", gotOps, wantOps)
	}
	for i := range wantOps {
		if gotOps[i] != wantOps[i] {
			t.Fatalf("ops = %v, want %v", gotOps, wantOps)
		}
	}

	cm := findOp(t, stream, "cm")
	if raw := string(cm.Raw(data)); raw != "1 0 0 1 10 20 cm" {
		t.Errorf("cm raw = %q", raw)
	}
	if cm.Span.Start != bytes.Index(data, []byte("1 0 0 1 10 20 cm")) {
		t.Errorf("cm start = %d", cm.Span.Start)
	}
	if raw := cm.Operands[0].Raw(data); string(raw) != "1" {
		t.Errorf("cm first operand raw = %q", string(raw))
	}

	tf := findOp(t, stream, "Tf")
	if len(tf.Operands) != 2 {
		t.Fatalf("Tf operands = %d", len(tf.Operands))
	}
	if name, ok := tf.Operands[0].Value.(pdfcore.Name); !ok || name != "F1" {
		t.Errorf("Tf font = %#v", tf.Operands[0].Value)
	}
	if raw := tf.Operands[0].Raw(data); string(raw) != "/F1" {
		t.Errorf("Tf first operand raw = %q", raw)
	}
	if size, ok := tf.Operands[1].Value.(pdfcore.Int); !ok || size != 12 {
		t.Errorf("Tf size = %#v", tf.Operands[1].Value)
	}

	tjArray := findOp(t, stream, "TJ")
	if raw := string(tjArray.Raw(data)); raw != "[(Hi) -120 <4A6F>] TJ" {
		t.Errorf("TJ raw = %q", raw)
	}
	arr, ok := tjArray.Operands[0].Value.(pdfcore.Array)
	if !ok || len(arr) != 3 {
		t.Fatalf("TJ operand = %#v", tjArray.Operands[0].Value)
	}
	if s, ok := arr[0].(pdfcore.String); !ok || string(s.Value) != "Hi" || s.Hex {
		t.Errorf("TJ[0] = %#v", arr[0])
	}
	if n, ok := arr[1].(pdfcore.Int); !ok || n != -120 {
		t.Errorf("TJ[1] = %#v", arr[1])
	}
	if s, ok := arr[2].(pdfcore.String); !ok || string(s.Value) != "Jo" || !s.Hex {
		t.Errorf("TJ[2] = %#v", arr[2])
	}

	tjs := make([]Operation, 0) // Tj operations in order
	for _, op := range stream.Ops {
		if op.Operator == "Tj" {
			tjs = append(tjs, op)
		}
	}
	if len(tjs) != 4 {
		t.Fatalf("Tj count = %d", len(tjs))
	}
	stringValues := make([]string, len(tjs))
	for i, op := range tjs {
		s, ok := op.Operands[0].Value.(pdfcore.String)
		if !ok {
			t.Fatalf("Tj[%d] operand = %#v", i, op.Operands[0].Value)
		}
		stringValues[i] = string(s.Value)
	}
	wantStrings := []string{"aA\n(b)", "nest(ed)", "A@", "AB"}
	for i := range wantStrings {
		if stringValues[i] != wantStrings[i] {
			t.Errorf("Tj[%d] = %q, want %q", i, stringValues[i], wantStrings[i])
		}
	}

	bdc := findOp(t, stream, "BDC")
	dict, ok := bdc.Operands[0].Value.(pdfcore.Dict)
	if !ok {
		t.Fatalf("BDC operand = %#v", bdc.Operands[0].Value)
	}
	if value, ok := dict["A"].(pdfcore.Int); !ok || value != 1 {
		t.Errorf("BDC dict A = %#v", dict["A"])
	}
	if nested, ok := dict["B"].(pdfcore.Array); !ok || len(nested) != 2 {
		t.Errorf("BDC dict B = %#v", dict["B"])
	}
	if b, ok := bdc.Operands[0].Value.(pdfcore.Dict)["B"].(pdfcore.Array)[0].(pdfcore.Bool); !ok || !bool(b) {
		t.Errorf("BDC dict B[0] = %#v", bdc.Operands[0].Value.(pdfcore.Dict)["B"])
	}
	if _, ok := bdc.Operands[0].Value.(pdfcore.Dict)["B"].(pdfcore.Array)[1].(pdfcore.Null); !ok {
		t.Errorf("BDC dict B[1] should be null")
	}

	quote := findOp(t, stream, "'")
	if len(quote.Operands) != 1 {
		t.Fatalf("single quote operands = %d", len(quote.Operands))
	}
	if s := quote.Operands[0].Value.(pdfcore.String); string(s.Value) != "single" {
		t.Errorf("single quote string = %q", s.Value)
	}
	dquote := findOp(t, stream, "\"")
	if len(dquote.Operands) != 3 {
		t.Fatalf("double quote operands = %d", len(dquote.Operands))
	}
	if s := dquote.Operands[2].Value.(pdfcore.String); string(s.Value) != "double" {
		t.Errorf("double quote string = %q", s.Value)
	}

	bi := findOp(t, stream, "BI")
	if bi.Inline == nil || !bi.Inline.Complete {
		t.Fatalf("inline image = %#v", bi.Inline)
	}
	if raw := string(bi.Inline.Dict["CS"].(pdfcore.Name)); raw != "G" {
		t.Errorf("inline CS = %q", raw)
	}
	if w, ok := bi.Inline.Dict["W"].(pdfcore.Int); !ok || w != 2 {
		t.Errorf("inline W = %#v", bi.Inline.Dict["W"])
	}
	if got := bi.Inline.DataSpan.Slice(data); !bytes.Equal(got, []byte{0x00, 0xff}) {
		t.Errorf("inline data = %x", got)
	}
	if !bytes.Contains(bi.Raw(data), []byte("BI /W 2")) {
		t.Errorf("inline raw = %q", bi.Raw(data))
	}
	do := findOp(t, stream, "Do")
	if len(do.Operands) != 1 {
		t.Fatalf("Do operands = %d", len(do.Operands))
	}
	if name, ok := do.Operands[0].Value.(pdfcore.Name); !ok || name != "Im1" {
		t.Errorf("Do operand = %#v", do.Operands[0].Value)
	}
}

func TestParseMalformedAndLimits(t *testing.T) {
	cases := []struct {
		name string
		data string
		opts Options
		want error
	}{
		{"unterminated literal", "(abc", Options{}, ErrMalformed},
		{"unterminated hex", "<41 4", Options{}, ErrMalformed},
		{"unterminated array", "[1 2", Options{}, ErrMalformed},
		{"unterminated dict", "<< /A 1", Options{}, ErrMalformed},
		{"invalid number", "1.2.3 cm", Options{}, ErrMalformed},
		{"unexpected delimiter", "]", Options{}, ErrMalformed},
		{"dangling operands", "1 2", Options{}, ErrMalformed},
		{"missing EI", "BI /W 1 ID \x00", Options{}, ErrMalformed},
		{"token limit", "q q q", Options{MaxTokens: 2}, ErrLimit},
		{"depth limit", "[[[]]] pop", Options{MaxDepth: 2}, ErrLimit},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stream, err := Parse([]byte(tc.data), tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if stream == nil {
				t.Fatal("Parse returned nil stream")
			}
			for _, op := range stream.Ops {
				if op.Span.Start < 0 || op.Span.End < op.Span.Start || op.Span.End > len(tc.data) {
					t.Errorf("invalid op span %+v for %q", op.Span, tc.data)
				}
			}
		})
	}

	stream, err := Parse(nil, Options{})
	if err != nil || len(stream.Ops) != 0 {
		t.Fatalf("empty parse = %v, %v", stream, err)
	}
}

func TestApplyEditsPreservesUntouchedBytes(t *testing.T) {
	data := makeSampleStream()
	stream, err := Parse(data, Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	tj := findOp(t, stream, "TJ")
	cm := findOp(t, stream, "cm")
	edited, err := ApplyEdits(data, []Edit{
		{Span: tj.Span, Replacement: []byte(" ")},
		{Span: cm.Span, Replacement: []byte("2 0 0 2 5 5 cm")},
	})
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	want := append([]byte(nil), data[:cm.Span.Start]...)
	want = append(want, []byte("2 0 0 2 5 5 cm")...)
	want = append(want, data[cm.Span.End:tj.Span.Start]...)
	want = append(want, ' ')
	want = append(want, data[tj.Span.End:]...)
	if !bytes.Equal(edited, want) {
		t.Fatalf("edited stream differs:\n got %q\nwant %q", edited, want)
	}

	if _, err := ApplyEdits(data, []Edit{
		{Span: Span{Start: 0, End: 10}, Replacement: nil},
		{Span: Span{Start: 5, End: 12}, Replacement: nil},
	}); err == nil {
		t.Fatal("expected overlapping edits error")
	}
	if _, err := ApplyEdits(data, []Edit{{Span: Span{Start: 0, End: len(data) + 1}}}); err == nil {
		t.Fatal("expected out-of-range edit error")
	}
}

func TestOperandEdgeCases(t *testing.T) {
	data := []byte(`(a\0b\12c\101d) Tj <4> Tj <4 1 4 1> Tj`)
	stream, err := Parse(data, Options{})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(stream.Ops) != 3 {
		t.Fatalf("ops = %v", opNames(stream))
	}
	if got := string(stream.Ops[0].Operands[0].Value.(pdfcore.String).Value); got != "a\x00b\ncAd" {
		t.Errorf("octal string = %q", got)
	}
	if got := string(stream.Ops[1].Operands[0].Value.(pdfcore.String).Value); got != "\x40" {
		t.Errorf("odd hex = %x", got)
	}
	if got := string(stream.Ops[2].Operands[0].Value.(pdfcore.String).Value); got != "AA" {
		t.Errorf("odd hex with spaces = %x", got)
	}
	if !strings.Contains(string(data), "a\\0") {
		t.Fatal("test data should contain source escapes")
	}
}

func FuzzParseContentStream(f *testing.F) {
	f.Add([]byte("BT /F1 12 Tf 1 0 0 1 10 20 Tm (Hi) Tj ET"))
	f.Add(makeSampleStream())
	f.Add([]byte("% comment\n[1 2 <4>] TJ"))
	f.Add([]byte("BI /W 1 ID \x00 EI q Q"))
	f.Add([]byte("("))
	f.Fuzz(func(t *testing.T, data []byte) {
		stream, err := Parse(data, Options{MaxTokens: 5000, MaxDepth: 16})
		if stream == nil {
			t.Fatal("Parse returned nil stream")
		}
		for _, op := range stream.Ops {
			if op.Span.Start < 0 || op.Span.End < op.Span.Start || op.Span.End > len(data) {
				t.Fatalf("invalid op span %+v (len %d)", op.Span, len(data))
			}
			if op.Span.Start < 0 || op.Span.Start > len(data) {
				t.Fatalf("invalid op start %+v", op.Span)
			}
			for _, operand := range op.Operands {
				if operand.Span.Start < 0 || operand.Span.End < operand.Span.Start || operand.Span.End > len(data) {
					t.Fatalf("invalid operand span %+v (len %d)", operand.Span, len(data))
				}
			}
			if op.Inline != nil {
				if op.Inline.Span.Start < 0 || op.Inline.Span.End < op.Inline.Span.Start || op.Inline.Span.End > len(data) {
					t.Fatalf("invalid inline span %+v", op.Inline.Span)
				}
				if op.Inline.DataSpan.Start < 0 || op.Inline.DataSpan.End < op.Inline.DataSpan.Start || op.Inline.DataSpan.End > len(data) {
					t.Fatalf("invalid inline data span %+v", op.Inline.DataSpan)
				}
			}
		}
		if err == nil && stream.TokenCount > 5000 {
			t.Fatalf("token count %d exceeds limit", stream.TokenCount)
		}
	})
}

func BenchmarkParseContentStream(b *testing.B) {
	unit := []byte("BT /F1 12 Tf 1 0 0 1 50 700 Tm [(Hello) -120 (World)] TJ 0 -15 Td (second line) Tj ET\n")
	data := bytes.Repeat(unit, 200)
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Parse(data, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
