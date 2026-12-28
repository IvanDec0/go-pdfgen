package pdfcore

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func generateRepairPDF(t testing.TB) []byte {
	t.Helper()
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	for i := 1; i <= 3; i++ {
		if err := doc.AddPage(); err != nil {
			t.Fatalf("AddPage: %v", err)
		}
		doc.Text(40, 60, fmt.Sprintf("REPAIR_PAGE_%d_TEXT", i))
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	return data
}

func findClassicXrefStart(data []byte) int {
	if idx := bytes.LastIndex(data, []byte("\nxref\n")); idx >= 0 {
		return idx + 1
	}
	return bytes.LastIndex(data, []byte("xref"))
}

func findTrailerStart(data []byte) int {
	return bytes.LastIndex(data, []byte("trailer"))
}

func truncateBytes(data []byte, n int) []byte {
	if n < 0 {
		n = 0
	}
	if n > len(data) {
		n = len(data)
	}
	return append([]byte(nil), data[:n]...)
}

func corruptStartXrefValue(data []byte, value string) []byte {
	idx := bytes.LastIndex(data, []byte("startxref"))
	if idx < 0 {
		return append([]byte(nil), data...)
	}
	p := idx + len("startxref")
	for p < len(data) && !isDigit(data[p]) {
		p++
	}
	q := p
	for q < len(data) && isDigit(data[q]) {
		q++
	}
	out := make([]byte, 0, len(data)+len(value)+4)
	out = append(out, data[:p]...)
	out = append(out, value...)
	out = append(out, data[q:]...)
	return out
}

func corruptXrefStatus(data []byte) []byte {
	start := findClassicXrefStart(data)
	trailer := findTrailerStart(data)
	if start < 0 || trailer < 0 || trailer <= start {
		return append([]byte(nil), data...)
	}
	out := append([]byte(nil), data...)
	xref := out[start:trailer]
	xref = bytes.ReplaceAll(xref, []byte(" n \n"), []byte(" f \n"))
	copy(out[start:trailer], xref)
	return out
}

func corruptFirstStreamLength(data []byte) ([]byte, []byte) {
	idx := bytes.Index(data, []byte("/Length "))
	if idx < 0 {
		return append([]byte(nil), data...), nil
	}
	start := idx + len("/Length ")
	end := start
	for end < len(data) && isDigit(data[end]) {
		end++
	}
	if end == start {
		return append([]byte(nil), data...), nil
	}
	original := append([]byte(nil), data[start:end]...)
	width := end - start
	value := 1
	if string(original) == strings.Repeat("0", width-1)+"1" {
		value = 2
	}
	replacement := []byte(fmt.Sprintf("%0*d", width, value))
	out := append([]byte(nil), data...)
	copy(out[start:end], replacement)
	return out, original
}

func expectUnusableWithoutRepair(t testing.TB, data []byte) {
	t.Helper()
	f, err := Open(data, OpenOptions{})
	if err != nil {
		return
	}
	if _, err := f.Catalog(); err != nil {
		return
	}
	if err := f.MaterializeAll(); err != nil {
		return
	}
	t.Fatal("expected damaged input to be unusable without repair")
}

func assertRepairOutputReopens(t testing.TB, f *File, wantPages int) {
	t.Helper()
	rewritten, err := f.Bytes(WriteOptions{})
	if err != nil {
		t.Fatalf("Bytes after repair: %v", err)
	}
	reopened, err := Open(rewritten, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen repaired output: %v", err)
	}
	if _, err := reopened.Catalog(); err != nil {
		t.Fatalf("catalog after reopen: %v", err)
	}
	pages, err := reopened.pageTreeLeafCount()
	if err != nil {
		t.Fatalf("page count after reopen: %v", err)
	}
	if wantPages >= 0 && pages != wantPages {
		t.Fatalf("reopened pages = %d, want %d", pages, wantPages)
	}
}

func hasRepairWarning(report RepairReport, code RepairWarningCode) bool {
	for _, warning := range report.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

func TestRepairDamagedClassicPDF(t *testing.T) {
	base := generateRepairPDF(t)
	xrefStart := findClassicXrefStart(base)
	trailerStart := findTrailerStart(base)
	lastObj := bytes.LastIndex(base[:xrefStart], []byte(" 0 obj"))
	if xrefStart <= 0 || trailerStart <= xrefStart || lastObj <= 0 {
		t.Fatalf("unexpected fixture layout: xref=%d trailer=%d lastObj=%d", xrefStart, trailerStart, lastObj)
	}
	midLastObj := lastObj + len(" 0 obj") + 12
	if midLastObj >= xrefStart {
		midLastObj = (lastObj + xrefStart) / 2
	}
	midTrailer := trailerStart + 12
	if midTrailer >= len(base) {
		midTrailer = trailerStart + 2
	}
	badStart := corruptStartXrefValue(base, "999999999")
	cases := []struct {
		name         string
		data         []byte
		wantCode     RepairWarningCode
		wantPages    int
		wantSkipped  bool
		wantNoRepair bool
	}{
		{
			name:      "truncated before xref trailer and eof",
			data:      truncateBytes(base, xrefStart),
			wantCode:  RepairWarningStartXRef,
			wantPages: 3,
		},
		{
			name:      "truncated before trailer",
			data:      truncateBytes(base, trailerStart),
			wantCode:  RepairWarningStartXRef,
			wantPages: 3,
		},
		{
			name:      "truncated mid trailer",
			data:      truncateBytes(base, midTrailer),
			wantCode:  RepairWarningStartXRef,
			wantPages: 3,
		},
		{
			name:        "truncated mid last object",
			data:        truncateBytes(base, midLastObj),
			wantCode:    RepairWarningStartXRef,
			wantPages:   3,
			wantSkipped: true,
		},
		{
			name:      "bad startxref",
			data:      badStart,
			wantCode:  RepairWarningStartXRef,
			wantPages: 3,
		},
		{
			name:      "removed xref table keeping trailer",
			data:      append(append([]byte(nil), base[:xrefStart]...), base[trailerStart:]...),
			wantCode:  RepairWarningXRef,
			wantPages: 3,
		},
		{
			name:      "corrupt xref entries",
			data:      corruptXrefStatus(base),
			wantCode:  RepairWarningXRef,
			wantPages: 3,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectUnusableWithoutRepair(t, tc.data)
			f, err := Open(tc.data, OpenOptions{Repair: true})
			if err != nil {
				t.Fatalf("Open Repair: %v", err)
			}
			report := f.RepairReport()
			if !report.Repaired {
				t.Fatalf("report.Repaired = false: %+v", report)
			}
			if report.PagesRecovered != tc.wantPages {
				t.Fatalf("PagesRecovered = %d, want %d (%+v)", report.PagesRecovered, tc.wantPages, report)
			}
			if report.ObjectsRecovered == 0 {
				t.Fatalf("ObjectsRecovered = 0: %+v", report)
			}
			if !hasRepairWarning(report, tc.wantCode) {
				t.Fatalf("missing warning %q in %+v", tc.wantCode, report.Warnings)
			}
			if tc.wantSkipped && report.ObjectsSkipped == 0 {
				t.Fatalf("expected skipped objects: %+v", report)
			}
			if len(report.Warnings) > maxRepairWarnings {
				t.Fatalf("too many warnings: %d", len(report.Warnings))
			}
			pages, err := f.pageTreeLeafCount()
			if err != nil || pages != tc.wantPages {
				t.Fatalf("pageTreeLeafCount = %d, %v", pages, err)
			}
			assertRepairOutputReopens(t, f, tc.wantPages)
			// Report is copied on access.
			report.Warnings = append(report.Warnings, RepairWarning{Code: "mutated"})
			if len(f.RepairReport().Warnings) > maxRepairWarnings {
				t.Fatal("RepairReport aliases internal warnings")
			}
		})
	}
}

func TestRepairWrongStreamLength(t *testing.T) {
	base := generateRepairPDF(t)
	corrupt, original := corruptFirstStreamLength(base)
	if original == nil || bytes.Equal(base, corrupt) {
		t.Fatal("failed to corrupt stream length fixture")
	}
	t.Run("reported during repair-mode open", func(t *testing.T) {
		f, err := Open(corrupt, OpenOptions{Repair: true})
		if err != nil {
			t.Fatalf("Open Repair: %v", err)
		}
		report := f.RepairReport()
		if report.StreamLengthsFixed < 1 {
			t.Fatalf("StreamLengthsFixed = %d, report=%+v", report.StreamLengthsFixed, report)
		}
		if !hasRepairWarning(report, RepairWarningStreamLength) {
			t.Fatalf("missing stream length warning: %+v", report.Warnings)
		}
		if pages, err := f.pageTreeLeafCount(); err != nil || pages != 3 {
			t.Fatalf("pages = %d, %v", pages, err)
		}
		assertRepairOutputReopens(t, f, 3)
	})
	t.Run("reported during full repair", func(t *testing.T) {
		damaged := corruptStartXrefValue(corrupt, "999999999")
		f, err := Open(damaged, OpenOptions{Repair: true})
		if err != nil {
			t.Fatalf("Open Repair: %v", err)
		}
		report := f.RepairReport()
		if !report.Repaired || report.StreamLengthsFixed < 1 || report.PagesRecovered != 3 {
			t.Fatalf("report = %+v", report)
		}
		assertRepairOutputReopens(t, f, 3)
	})
}

func makeXRefStreamPDF(t testing.TB) []byte {
	t.Helper()
	var file bytes.Buffer
	file.WriteString("%PDF-1.5\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, 6)
	writeObj := func(num int, body string) {
		offsets[num] = file.Len()
		fmt.Fprintf(&file, "%d 0 obj\n%s\nendobj\n", num, body)
	}
	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	writeObj(3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>")
	writeObj(4, "<< /Length 4 >>\nstream\nq Q\n\nendstream")
	offsets[5] = file.Len()
	var xrefData bytes.Buffer
	rows := [][3]int{
		{0, 0, 0},          // 0 free
		{1, offsets[1], 0}, // 1 catalog
		{1, offsets[2], 0}, // 2 pages
		{1, offsets[3], 0}, // 3 page
		{1, offsets[4], 0}, // 4 content
		{1, offsets[5], 0}, // 5 xref stream
	}
	for _, row := range rows {
		xrefData.WriteByte(byte(row[0]))
		xrefData.WriteByte(byte(row[1] >> 8))
		xrefData.WriteByte(byte(row[1]))
		xrefData.WriteByte(byte(row[2]))
	}
	header := fmt.Sprintf("5 0 obj\n<< /Type /XRef /Size 6 /W [1 2 1] /Root 1 0 R /Length %d >>\nstream\n", xrefData.Len())
	if file.Len() != offsets[5] {
		t.Fatalf("offset mismatch: %d vs %d", file.Len(), offsets[5])
	}
	file.WriteString(header)
	file.Write(xrefData.Bytes())
	file.WriteString("\nendstream\nendobj\nstartxref\n")
	fmt.Fprintf(&file, "%d\n%%%%EOF\n", offsets[5])
	return file.Bytes()
}

func TestRepairXRefStreamDamaged(t *testing.T) {
	base := makeXRefStreamPDF(t)
	if _, err := Open(base, OpenOptions{}); err != nil {
		t.Fatalf("valid xref stream fixture: %v", err)
	}
	t.Run("missing startxref and xref stream", func(t *testing.T) {
		startxref := bytes.LastIndex(base, []byte("startxref"))
		if startxref < 0 {
			t.Fatal("startxref not found")
		}
		damaged := append([]byte(nil), base[:startxref]...)
		f, err := Open(damaged, OpenOptions{Repair: true})
		if err != nil {
			t.Fatalf("Open Repair: %v", err)
		}
		report := f.RepairReport()
		if !report.Repaired || report.PagesRecovered != 1 || !hasRepairWarning(report, RepairWarningStartXRef) {
			t.Fatalf("report = %+v", report)
		}
		assertRepairOutputReopens(t, f, 1)
	})
	t.Run("corrupt xref stream entries", func(t *testing.T) {
		// Zero the raw xref stream payload while keeping the file layout valid;
		// the loaded xref entries become free and the catalog cannot resolve.
		marker := []byte("\nstream\n")
		streamStart := bytes.LastIndex(base, marker) + len(marker)
		streamEnd := bytes.Index(base[streamStart:], []byte("\nendstream")) + streamStart
		if streamStart <= 0 || streamEnd <= streamStart {
			t.Fatal("xref stream payload not found")
		}
		damaged := append([]byte(nil), base...)
		for i := streamStart; i < streamEnd; i++ {
			damaged[i] = 0
		}
		expectUnusableWithoutRepair(t, damaged)
		f, err := Open(damaged, OpenOptions{Repair: true})
		if err != nil {
			t.Fatalf("Open Repair: %v", err)
		}
		report := f.RepairReport()
		if !report.Repaired || report.PagesRecovered != 1 || !hasRepairWarning(report, RepairWarningXRef) {
			t.Fatalf("report = %+v", report)
		}
		assertRepairOutputReopens(t, f, 1)
	})
}

func makeObjectStreamPDF(t testing.TB) []byte {
	t.Helper()
	obj1 := "<< /Type /Catalog /Pages 2 0 R >>"
	obj2 := "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"
	obj3 := "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>"
	off1 := 0
	off2 := len(obj1) + 1
	off3 := off2 + len(obj2) + 1
	header := fmt.Sprintf("1 %d 2 %d 3 %d ", off1, off2, off3)
	streamData := header + obj1 + " " + obj2 + " " + obj3
	var file bytes.Buffer
	file.WriteString("%PDF-1.5\n%\xE2\xE3\xCF\xD3\n")
	file.WriteString("4 0 obj\n<< /Length 4 >>\nstream\nq Q\n\nendstream\nendobj\n")
	fmt.Fprintf(&file, "5 0 obj\n<< /Type /ObjStm /N 3 /First %d /Length %d >>\nstream\n", len(header), len(streamData))
	file.WriteString(streamData)
	file.WriteString("\nendstream\nendobj\nstartxref\n999\n%%EOF\n")
	return file.Bytes()
}

func TestRepairRecoversObjectsInsideObjectStream(t *testing.T) {
	damaged := makeObjectStreamPDF(t)
	if _, err := Open(damaged, OpenOptions{}); err == nil {
		t.Fatal("expected fixture without valid xref to fail without repair")
	}
	f, err := Open(damaged, OpenOptions{Repair: true})
	if err != nil {
		t.Fatalf("Open Repair: %v", err)
	}
	report := f.RepairReport()
	if !report.Repaired || report.PagesRecovered != 1 || report.CompressedObjects < 3 {
		t.Fatalf("report = %+v", report)
	}
	if pages, err := f.pageTreeLeafCount(); err != nil || pages != 1 {
		t.Fatalf("pages = %d, %v", pages, err)
	}
	assertRepairOutputReopens(t, f, 1)
}

func TestRepairZeroPagesReturnsTypedError(t *testing.T) {
	body := "%PDF-1.7\n" +
		"1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n" +
		"2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n" +
		"startxref\n999999\n%%EOF\n"
	if _, err := Open([]byte(body), OpenOptions{}); err == nil {
		t.Fatal("expected unrepairable startxref to fail without repair")
	}
	_, err := Open([]byte(body), OpenOptions{Repair: true})
	if !errors.Is(err, ErrRepairNoPages) {
		t.Fatalf("err = %v, want ErrRepairNoPages", err)
	}
	// A structurally valid zero-page PDF also returns the typed error when
	// repair mode is requested.
	valid := pdfcoreMinimumEmptyPDF(t)
	if _, err := Open(valid, OpenOptions{}); err != nil {
		t.Fatalf("clean empty fixture should open without repair: %v", err)
	}
	if _, err := Open(valid, OpenOptions{Repair: true}); !errors.Is(err, ErrRepairNoPages) {
		t.Fatalf("empty PDF with repair err = %v, want ErrRepairNoPages", err)
	}
}

func pdfcoreMinimumEmptyPDF(t testing.TB) []byte {
	t.Helper()
	var file bytes.Buffer
	file.WriteString("%PDF-1.7\n")
	offset1 := file.Len()
	file.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")
	offset2 := file.Len()
	file.WriteString("2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\n")
	xref := file.Len()
	file.WriteString("xref\n0 3\n0000000000 65535 f \n")
	fmt.Fprintf(&file, "%010d 00000 n \n%010d 00000 n \n", offset1, offset2)
	file.WriteString("trailer\n<< /Size 3 /Root 1 0 R >>\nstartxref\n")
	fmt.Fprintf(&file, "%d\n%%%%EOF\n", xref)
	return file.Bytes()
}

func TestRepairEncryptedBehavior(t *testing.T) {
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
		pdfgen.WithEncryption(pdfgen.EncryptionOptions{
			UserPassword: "secret", OwnerPassword: "owner", Algorithm: "aes-128",
		}),
	)
	if err != nil {
		t.Fatalf("pdfgen.New encrypted: %v", err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	doc.Text(40, 60, "ENCRYPTED_REPAIR_TEXT")
	base, err := doc.Bytes()
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	t.Run("bad startxref retains trailer ID", func(t *testing.T) {
		damaged := corruptStartXrefValue(base, "999999999")
		if _, err := Open(damaged, OpenOptions{Password: "secret"}); err == nil {
			t.Fatal("expected damaged encrypted file to fail without repair")
		}
		if _, err := Open(damaged, OpenOptions{Repair: true}); !errors.Is(err, ErrEncrypted) {
			t.Fatalf("no password err = %v, want ErrEncrypted", err)
		}
		if _, err := Open(damaged, OpenOptions{Repair: true, Password: "wrong"}); !errors.Is(err, ErrWrongPassword) {
			t.Fatalf("wrong password err = %v, want ErrWrongPassword", err)
		}
		f, err := Open(damaged, OpenOptions{Repair: true, Password: "secret"})
		if err != nil {
			t.Fatalf("Open Repair encrypted: %v", err)
		}
		report := f.RepairReport()
		if !report.Repaired || report.PagesRecovered != 1 || !hasRepairWarning(report, RepairWarningStartXRef) {
			t.Fatalf("report = %+v", report)
		}
		if !f.Encrypted() {
			t.Fatal("repaired encrypted file lost encryption flag")
		}
		assertRepairOutputReopensEncrypted(t, f)
	})
	t.Run("missing trailer ID refuses repair", func(t *testing.T) {
		trailer := findTrailerStart(base)
		if trailer < 0 {
			t.Fatal("trailer not found")
		}
		damaged := append([]byte(nil), base[:trailer]...)
		_, err := Open(damaged, OpenOptions{Repair: true, Password: "secret"})
		if !errors.Is(err, ErrRepairEncrypted) {
			t.Fatalf("err = %v, want ErrRepairEncrypted", err)
		}
	})
	t.Run("clean encrypted open has no repair report", func(t *testing.T) {
		f, err := Open(base, OpenOptions{Password: "secret", Repair: true})
		if err != nil {
			t.Fatalf("Open clean encrypted: %v", err)
		}
		if report := f.RepairReport(); report.Repaired {
			t.Fatalf("clean open unexpectedly repaired: %+v", report)
		}
	})
}

func assertRepairOutputReopensEncrypted(t testing.TB, f *File) {
	t.Helper()
	rewritten, err := f.Bytes(WriteOptions{})
	if err != nil {
		t.Fatalf("Bytes encrypted repair: %v", err)
	}
	reopened, err := Open(rewritten, OpenOptions{Password: "secret"})
	if err != nil {
		t.Fatalf("reopen encrypted repair: %v", err)
	}
	if pages, err := reopened.pageTreeLeafCount(); err != nil || pages != 1 {
		t.Fatalf("encrypted reopened pages = %d, %v", pages, err)
	}
}

func FuzzRepair(f *testing.F) {
	seed := fuzzSeedPDF()
	f.Add(seed)
	if len(seed) > 10 {
		f.Add(seed[:len(seed)/2])
		f.Add(seed[:len(seed)-10])
	}
	xref := findClassicXrefStart(seed)
	if xref > 0 {
		f.Add(seed[:xref])
	}
	trailer := findTrailerStart(seed)
	if trailer > 0 && trailer < len(seed) {
		f.Add(seed[:trailer])
		f.Add(seed[:trailer+8])
	}
	f.Add(corruptStartXrefValue(seed, "999999999"))
	if corrupted, _ := corruptFirstStreamLength(seed); len(corrupted) > 0 {
		f.Add(corrupted)
	}
	f.Add([]byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n"))
	f.Add([]byte("%PDF-1.7\ntrailer\n<< /Root 9 0 R >>\nstartxref\n0\n%%EOF\n"))
	f.Add([]byte("%PDF-1.5\n5 0 obj\n<< /Type /ObjStm /N 2 /First 4 /Length 8 >>\nstream\n1 0 2 0 \nendstream\nendobj\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 || len(data) > 1<<20 {
			return
		}
		file, err := Open(data, OpenOptions{Repair: true})
		if err != nil {
			return
		}
		report := file.RepairReport()
		if len(report.Warnings) > maxRepairWarnings {
			t.Fatalf("warnings exceed cap: %d", len(report.Warnings))
		}
		if report.Repaired && report.PagesRecovered < 1 {
			t.Fatalf("repaired file has zero pages: %+v", report)
		}
		if _, err := file.Catalog(); err != nil {
			return
		}
		if report.Repaired {
			if _, err := file.pageTreeLeafCount(); err != nil {
				t.Fatalf("repaired file page tree invalid: %v", err)
			}
		}
	})
}

func fuzzSeedPDF() []byte {
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		return []byte("%PDF-1.7\n")
	}
	_ = doc.SetFont("Helvetica", "", 12)
	for i := 0; i < 2; i++ {
		if err := doc.AddPage(); err != nil {
			return []byte("%PDF-1.7\n")
		}
		doc.Text(40, 60, fmt.Sprintf("FUZZ_SEED_PAGE_%d", i+1))
	}
	data, err := doc.Bytes()
	if err != nil {
		return []byte("%PDF-1.7\n")
	}
	return data
}
