package pdfedit_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func makeRepairFixture(t *testing.T, opts ...pdfgen.Option) []byte {
	t.Helper()
	gen, err := pdfgen.New(append([]pdfgen.Option{
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	}, opts...)...)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if err := gen.AddPage(); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
		gen.Text(40, 60, fmt.Sprintf("PUBLIC_REPAIR_PAGE_%d_TEXT", i))
	}
	data, err := gen.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	return data
}

func publicXrefStart(data []byte) int {
	return bytes.LastIndex(data, []byte("\nxref\n")) + 1
}

func publicTrailerStart(data []byte) int {
	return bytes.LastIndex(data, []byte("trailer"))
}

func publicBadStartXref(data []byte) []byte {
	idx := bytes.LastIndex(data, []byte("startxref"))
	if idx < 0 {
		return append([]byte(nil), data...)
	}
	out := append([]byte(nil), data[:idx]...)
	out = append(out, []byte("startxref\n999999999\n%%EOF\n")...)
	return out
}

func publicCorruptXrefStatus(data []byte) []byte {
	start := publicXrefStart(data)
	trailer := publicTrailerStart(data)
	if start <= 0 || trailer <= start {
		return append([]byte(nil), data...)
	}
	out := append([]byte(nil), data...)
	xref := bytes.ReplaceAll(out[start:trailer], []byte(" n \n"), []byte(" f \n"))
	copy(out[start:trailer], xref)
	return out
}

func publicCorruptStreamLength(data []byte) []byte {
	idx := bytes.Index(data, []byte("/Length "))
	if idx < 0 {
		return append([]byte(nil), data...)
	}
	start := idx + len("/Length ")
	end := start
	for end < len(data) && data[end] >= '0' && data[end] <= '9' {
		end++
	}
	if end == start {
		return append([]byte(nil), data...)
	}
	width := end - start
	replacement := []byte(fmt.Sprintf("%0*d", width, 1))
	if string(data[start:end]) == string(replacement) {
		replacement = []byte(fmt.Sprintf("%0*d", width, 2))
	}
	out := append([]byte(nil), data...)
	copy(out[start:end], replacement)
	return out
}

func TestRepairPublicDamagedFixtures(t *testing.T) {
	base := makeRepairFixture(t)
	xrefStart := publicXrefStart(base)
	trailerStart := publicTrailerStart(base)
	lastStream := bytes.LastIndex(base[:xrefStart], []byte("\nstream\n"))
	if xrefStart <= 0 || trailerStart <= xrefStart || lastStream <= 0 {
		t.Fatalf("unexpected fixture layout")
	}
	midLast := lastStream + len("\nstream\n") + 5
	if midLast >= xrefStart {
		midLast = lastStream + (xrefStart-lastStream)/2
	}
	cases := []struct {
		name        string
		data        []byte
		wantText    []string
		wantContent []string
		wantWarning pdfedit.RepairWarningCode
	}{
		{
			name:        "truncated before xref/trailer/eof",
			data:        append([]byte(nil), base[:xrefStart]...),
			wantText:    []string{"PUBLIC_REPAIR_PAGE_1_TEXT", "PUBLIC_REPAIR_PAGE_2_TEXT", "PUBLIC_REPAIR_PAGE_3_TEXT"},
			wantWarning: pdfedit.RepairWarningStartXRef,
		},
		{
			name:        "bad startxref",
			data:        publicBadStartXref(base),
			wantText:    []string{"PUBLIC_REPAIR_PAGE_1_TEXT", "PUBLIC_REPAIR_PAGE_2_TEXT", "PUBLIC_REPAIR_PAGE_3_TEXT"},
			wantWarning: pdfedit.RepairWarningStartXRef,
		},
		{
			name:        "removed xref table keeping trailer",
			data:        append(append([]byte(nil), base[:xrefStart]...), base[trailerStart:]...),
			wantText:    []string{"PUBLIC_REPAIR_PAGE_1_TEXT", "PUBLIC_REPAIR_PAGE_2_TEXT", "PUBLIC_REPAIR_PAGE_3_TEXT"},
			wantWarning: pdfedit.RepairWarningXRef,
		},
		{
			name:        "corrupt xref entries",
			data:        publicCorruptXrefStatus(base),
			wantText:    []string{"PUBLIC_REPAIR_PAGE_1_TEXT", "PUBLIC_REPAIR_PAGE_2_TEXT", "PUBLIC_REPAIR_PAGE_3_TEXT"},
			wantWarning: pdfedit.RepairWarningXRef,
		},
		{
			name: "truncated mid last object",
			data: append([]byte(nil), base[:midLast]...),
			// The font object follows the last content stream in this fixture;
			// page content streams 1 and 2 survive and decode even though the
			// font needed for glyph extraction is truncated away.
			wantContent: []string{"PUBLIC_REPAIR_PAGE_1_TEXT", "PUBLIC_REPAIR_PAGE_2_TEXT"},
			wantWarning: pdfedit.RepairWarningStartXRef,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if doc, err := pdfedit.Open(tc.data); err == nil {
				if _, err := doc.Inspect(); err == nil {
					t.Fatal("expected damaged input to fail without repair")
				}
			}
			doc, err := pdfedit.Open(tc.data, pdfedit.WithRepair(true))
			if err != nil {
				t.Fatalf("Open WithRepair: %v", err)
			}
			report := doc.RepairReport()
			if !report.Repaired || report.PagesRecovered != 3 {
				t.Fatalf("report = %+v", report)
			}
			foundWarning := false
			for _, warning := range report.Warnings {
				if warning.Code == tc.wantWarning {
					foundWarning = true
				}
			}
			if !foundWarning {
				t.Fatalf("missing warning %q in %+v", tc.wantWarning, report.Warnings)
			}
			if doc.PageCount() != 3 {
				t.Fatalf("page count = %d", doc.PageCount())
			}
			if err := doc.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			text := extractAllText(t, doc)
			for _, needle := range tc.wantText {
				if !strings.Contains(text, needle) {
					t.Fatalf("extracted text missing %q: %q", needle, text)
				}
			}
			for i, needle := range tc.wantContent {
				content, err := doc.PageContent(i + 1)
				if err != nil || !bytes.Contains(content, []byte(needle)) {
					t.Fatalf("page %d content missing %q: %q, %v", i+1, needle, content, err)
				}
			}
			rewritten, err := doc.Bytes(pdfedit.SaveOptions{})
			if err != nil {
				t.Fatalf("Bytes: %v", err)
			}
			reopened, err := pdfedit.Open(rewritten)
			if err != nil {
				t.Fatalf("reopen repaired output: %v", err)
			}
			if err := reopened.Validate(); err != nil {
				t.Fatalf("reopened Validate: %v", err)
			}
			if reopened.PageCount() != 3 {
				t.Fatalf("reopened page count = %d", reopened.PageCount())
			}
			reopenedText := extractAllText(t, reopened)
			for _, needle := range tc.wantText {
				if !strings.Contains(reopenedText, needle) {
					t.Fatalf("reopened text missing %q: %q", needle, reopenedText)
				}
			}
			for i, needle := range tc.wantContent {
				content, err := reopened.PageContent(i + 1)
				if err != nil || !bytes.Contains(content, []byte(needle)) {
					t.Fatalf("reopened page %d content missing %q: %q, %v", i+1, needle, content, err)
				}
			}
		})
	}
}

func TestRepairPublicWrongStreamLength(t *testing.T) {
	base := makeRepairFixture(t)
	damaged := publicCorruptStreamLength(base)
	if bytes.Equal(base, damaged) {
		t.Fatal("failed to corrupt stream length")
	}
	doc, err := pdfedit.Open(damaged, pdfedit.WithRepair(true))
	if err != nil {
		t.Fatalf("Open WithRepair: %v", err)
	}
	report := doc.RepairReport()
	if report.StreamLengthsFixed < 1 {
		t.Fatalf("StreamLengthsFixed = %d, report=%+v", report.StreamLengthsFixed, report)
	}
	found := false
	for _, warning := range report.Warnings {
		if warning.Code == pdfedit.RepairWarningStreamLength {
			found = true
		}
	}
	if !found {
		t.Fatalf("stream length warning missing: %+v", report.Warnings)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	text := extractAllText(t, doc)
	for i := 1; i <= 3; i++ {
		needle := fmt.Sprintf("PUBLIC_REPAIR_PAGE_%d_TEXT", i)
		if !strings.Contains(text, needle) {
			t.Fatalf("text missing %q after length repair: %q", needle, text)
		}
	}
	rewritten, err := doc.Bytes(pdfedit.SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	reopened, err := pdfedit.Open(rewritten)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if !strings.Contains(extractAllText(t, reopened), "PUBLIC_REPAIR_PAGE_1_TEXT") {
		t.Fatal("repaired text lost after save")
	}
}

func TestRepairPublicZeroPagesTypedError(t *testing.T) {
	empty := []byte("%PDF-1.7\n" +
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n" +
		"startxref\n999999\n%%EOF\n")
	_, err := pdfedit.Open(empty, pdfedit.WithRepair(true))
	if !errors.Is(err, pdfedit.ErrRepairNoPages) {
		t.Fatalf("err = %v, want ErrRepairNoPages", err)
	}
	var _ pdfedit.RepairReport = pdfedit.RepairReport{}
	var _ pdfedit.RepairWarning = pdfedit.RepairWarning{}
	var _ pdfedit.OperationReport = pdfedit.OperationReport{}
}

func TestRepairPublicEncryptedBehavior(t *testing.T) {
	base := makeRepairFixture(t, pdfgen.WithEncryption(pdfgen.EncryptionOptions{
		UserPassword: "secret", OwnerPassword: "owner", Algorithm: "aes-128",
	}))
	t.Run("bad startxref with trailer ID", func(t *testing.T) {
		damaged := publicBadStartXref(base)
		if _, err := pdfedit.Open(damaged); err == nil {
			t.Fatal("expected damaged startxref to fail without repair")
		}
		if _, err := pdfedit.Open(damaged, pdfedit.WithRepair(true)); !errors.Is(err, pdfedit.ErrEncrypted) {
			t.Fatalf("repair no password err = %v, want ErrEncrypted", err)
		}
		if _, err := pdfedit.Open(damaged, pdfedit.WithRepair(true), pdfedit.WithPassword("wrong")); !errors.Is(err, pdfedit.ErrWrongPassword) {
			t.Fatalf("repair wrong password err = %v, want ErrWrongPassword", err)
		}
		doc, err := pdfedit.Open(damaged, pdfedit.WithRepair(true), pdfedit.WithPassword("secret"))
		if err != nil {
			t.Fatalf("Open encrypted repair: %v", err)
		}
		report := doc.RepairReport()
		if !report.Repaired || report.PagesRecovered != 3 {
			t.Fatalf("report = %+v", report)
		}
		if err := doc.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		text := extractAllText(t, doc)
		if !strings.Contains(text, "PUBLIC_REPAIR_PAGE_1_TEXT") {
			t.Fatalf("encrypted repaired text missing: %q", text)
		}
		rewritten, err := doc.Bytes(pdfedit.SaveOptions{})
		if err != nil {
			t.Fatalf("Bytes encrypted repaired: %v", err)
		}
		if _, err := pdfedit.Open(rewritten); !errors.Is(err, pdfedit.ErrEncrypted) {
			t.Fatalf("repaired output should keep encryption: %v", err)
		}
		reopened, err := pdfedit.Open(rewritten, pdfedit.WithPassword("secret"))
		if err != nil {
			t.Fatalf("reopen encrypted repaired: %v", err)
		}
		if err := reopened.Validate(); err != nil {
			t.Fatalf("reopened encrypted Validate: %v", err)
		}
	})
	t.Run("missing trailer ID refused", func(t *testing.T) {
		trailer := publicTrailerStart(base)
		damaged := append([]byte(nil), base[:trailer]...)
		_, err := pdfedit.Open(damaged, pdfedit.WithRepair(true), pdfedit.WithPassword("secret"))
		if !errors.Is(err, pdfedit.ErrRepairEncrypted) {
			t.Fatalf("err = %v, want ErrRepairEncrypted", err)
		}
	})
}
