package pdfcore

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"fmt"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func generatePDF(t *testing.T, opts ...pdfgen.Option) []byte {
	t.Helper()
	doc, err := pdfgen.New(opts...)
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("font: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("page: %v", err)
	}
	doc.Text(20, 30, "Hello PDF")
	doc.SetTitle("Test Document")
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	return data
}

func TestParseObjects(t *testing.T) {
	p := newParser([]byte(`% comment
	<< /Type /Catalog /Nested << /A [1 2.5 -3 true false null (hi \(there\)) <4869>] /Ref 12 0 R /Name /A#20B >> >>`), 0)
	obj, err := p.parseObject()
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	dict, ok := obj.(Dict)
	if !ok {
		t.Fatalf("got %T, want Dict", obj)
	}
	if v, _ := dict.NameValue("Type"); v != "Catalog" {
		t.Fatalf("Type = %q", v)
	}
	nested, _ := dict.DictValue("Nested")
	if v, _ := nested.NameValue("Name"); v != "A B" {
		t.Fatalf("decoded name = %q", v)
	}
	ref, ok := nested.RefValue("Ref")
	if !ok || ref.Num != 12 || ref.Gen != 0 {
		t.Fatalf("ref = %+v ok=%v", ref, ok)
	}
	arr, _ := nested.ArrayValue("A")
	if len(arr) != 8 {
		t.Fatalf("array len = %d", len(arr))
	}
	if s, _ := arr[6].(String); string(s.Value) != "hi (there)" {
		t.Fatalf("string = %q", s.Value)
	}
	if s, _ := arr[7].(String); !s.Hex || string(s.Value) != "Hi" {
		t.Fatalf("hex = %+v", s)
	}
}

func TestDecodeFiltersLimit(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write(bytes.Repeat([]byte("a"), 100))
	_ = w.Close()
	if _, err := DecodeFiltersLimit(z.Bytes(), []string{"FlateDecode"}, nil, 50); !errors.Is(err, ErrStreamLimit) {
		t.Fatalf("flate limit err = %v, want ErrStreamLimit", err)
	}
	out, err := DecodeFiltersLimit(z.Bytes(), []string{"FlateDecode"}, nil, 100)
	if err != nil || len(out) != 100 {
		t.Fatalf("flate exact limit = %d bytes, %v", len(out), err)
	}
	if _, err := DecodeFiltersLimit(bytes.Repeat([]byte("x"), 11), nil, nil, 10); !errors.Is(err, ErrStreamLimit) {
		t.Fatalf("raw limit err = %v, want ErrStreamLimit", err)
	}
	if _, err := DecodeFiltersLimit([]byte{10, 'a', 'b', 'c', 'd'}, []string{"RunLengthDecode"}, nil, 3); !errors.Is(err, ErrStreamLimit) {
		t.Fatalf("runlength limit err = %v, want ErrStreamLimit", err)
	}
}

func TestDecodeFilters(t *testing.T) {
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_, _ = w.Write([]byte("hello flate"))
	_ = w.Close()
	got, err := DecodeFilters(z.Bytes(), []string{"FlateDecode"}, nil)
	if err != nil || string(got) != "hello flate" {
		t.Fatalf("flate = %q, %v", got, err)
	}

	hexGot, err := DecodeFilters([]byte("48 65 6C 6C 6F>"), []string{"ASCIIHexDecode"}, nil)
	if err != nil || string(hexGot) != "Hello" {
		t.Fatalf("hex = %q, %v", hexGot, err)
	}

	var a85 bytes.Buffer
	enc := ascii85.NewEncoder(&a85)
	_, _ = enc.Write([]byte("hello ascii85"))
	_ = enc.Close()
	a85.WriteString("~>")
	a85Got, err := DecodeFilters(a85.Bytes(), []string{"ASCII85Decode"}, nil)
	if err != nil || string(a85Got) != "hello ascii85" {
		t.Fatalf("a85 = %q, %v", a85Got, err)
	}

	rl := []byte{4, 'h', 'e', 'l', 'l', 'o', 128}
	rlGot, err := DecodeFilters(rl, []string{"RunLengthDecode"}, nil)
	if err != nil || string(rlGot) != "hello" {
		t.Fatalf("rl = %q, %v", rlGot, err)
	}

	// PNG Up predictor: two rows of 3 bytes, each row filtered with Up (2).
	// Row 1 original [1,2,3], encoded [2,1,2,3]; row 2 original [4,5,6],
	// encoded [2,3,3,3].
	predicted := []byte{2, 1, 2, 3, 2, 3, 3, 3}
	parms := Dict{"Predictor": Int(12), "Columns": Int(3)}
	gotPred, err := applyPredictor(predicted, parms)
	if err != nil {
		t.Fatalf("predictor: %v", err)
	}
	want := []byte{1, 2, 3, 4, 5, 6}
	if !bytes.Equal(gotPred, want) {
		t.Fatalf("predictor = %v, want %v", gotPred, want)
	}
}

func TestOpenAndRewriteGeneratedPDF(t *testing.T) {
	data := generatePDF(t)
	f, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if f.Version() == "" || f.Encrypted() {
		t.Fatalf("unexpected metadata: %s encrypted=%v", f.Version(), f.Encrypted())
	}
	catalog, err := f.Catalog()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if typ, _ := catalog.NameValue("Type"); typ != "Catalog" {
		t.Fatalf("catalog type = %q", typ)
	}
	info, err := f.Info()
	if err != nil || info == nil {
		t.Fatalf("info = %v, err = %v", info, err)
	}
	if title, _ := info.TextValue("Title"); title != "Test Document" {
		t.Fatalf("title = %q", title)
	}
	// Page tree must resolve to one page.
	pagesObj, _ := catalog.Get("Pages")
	pagesObj, err = f.Resolve(pagesObj)
	if err != nil {
		t.Fatalf("resolve pages: %v", err)
	}
	pages, ok := pagesObj.(Dict)
	if !ok {
		t.Fatalf("pages = %T", pagesObj)
	}
	if count, _ := pages.IntValue("Count"); count != 1 {
		t.Fatalf("page count = %d", count)
	}

	rewritten, err := f.Bytes(WriteOptions{})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	f2, err := Open(rewritten, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	info2, _ := f2.Info()
	if title, _ := info2.TextValue("Title"); title != "Test Document" {
		t.Fatalf("rewritten title = %q", title)
	}
}

func TestOpenEncryptedRoundTrips(t *testing.T) {
	cases := []struct {
		name string
		opts pdfgen.EncryptionOptions
	}{
		{
			name: "aes-128",
			opts: pdfgen.EncryptionOptions{UserPassword: "secret", OwnerPassword: "owner", Algorithm: "aes-128"},
		},
		{
			name: "rc4-128",
			opts: pdfgen.EncryptionOptions{UserPassword: "secret", OwnerPassword: "owner", Algorithm: "rc4-128"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := generatePDF(t, pdfgen.WithEncryption(tc.opts))
			if _, err := Open(data, OpenOptions{}); !errors.Is(err, ErrEncrypted) {
				t.Fatalf("open without password = %v, want ErrEncrypted", err)
			}
			if _, err := Open(data, OpenOptions{Password: "wrong"}); !errors.Is(err, ErrWrongPassword) {
				t.Fatalf("open wrong password = %v, want ErrWrongPassword", err)
			}
			f, err := Open(data, OpenOptions{Password: "secret"})
			if err != nil {
				t.Fatalf("open user password: %v", err)
			}
			if !f.Encrypted() {
				t.Fatal("expected encrypted document")
			}
			info, _ := f.Info()
			if title, _ := info.TextValue("Title"); title != "Test Document" {
				t.Fatalf("decrypted title = %q", title)
			}
			// Owner password also opens the document.
			if _, err := Open(data, OpenOptions{Password: "owner"}); err != nil {
				t.Fatalf("open owner password: %v", err)
			}
			// Rewriting preserves encryption and readability.
			rewritten, err := f.Bytes(WriteOptions{})
			if err != nil {
				t.Fatalf("write encrypted: %v", err)
			}
			if _, err := Open(rewritten, OpenOptions{}); !errors.Is(err, ErrEncrypted) {
				t.Fatalf("rewritten without password = %v, want ErrEncrypted", err)
			}
			rf, err := Open(rewritten, OpenOptions{Password: "secret"})
			if err != nil {
				t.Fatalf("reopen rewritten: %v", err)
			}
			info2, _ := rf.Info()
			if title, _ := info2.TextValue("Title"); title != "Test Document" {
				t.Fatalf("rewritten title = %q", title)
			}
			// Decrypting writes a plaintext PDF.
			plain, err := f.Bytes(WriteOptions{Decrypt: true})
			if err != nil {
				t.Fatalf("write decrypted: %v", err)
			}
			pf, err := Open(plain, OpenOptions{})
			if err != nil {
				t.Fatalf("open decrypted: %v", err)
			}
			if pf.Encrypted() {
				t.Fatal("decrypted output is still encrypted")
			}
		})
	}
}

func TestWriteWithNewEncryptionAlgorithms(t *testing.T) {
	data := generatePDF(t)
	f, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	algorithms := []struct {
		name string
		alg  EncryptAlgorithm
	}{
		{"rc4-40", EncryptRC4_40},
		{"rc4-128", EncryptRC4_128},
		{"aes-128", EncryptAES128},
		{"aes-256", EncryptAES256},
	}
	for _, tc := range algorithms {
		t.Run(tc.name, func(t *testing.T) {
			encrypted, err := f.Bytes(WriteOptions{Encrypt: &EncryptOptions{
				UserPassword:  "user",
				OwnerPassword: "owner",
				Algorithm:     tc.alg,
				Permissions:   Permissions{Print: true},
			}})
			if err != nil {
				t.Fatalf("encrypt: %v", err)
			}
			opened, err := Open(encrypted, OpenOptions{Password: "user"})
			if err != nil {
				t.Fatalf("open user: %v", err)
			}
			if perms := opened.Permissions(); !perms.Print || perms.Copy {
				t.Fatalf("permissions = %+v", perms)
			}
			if _, err := Open(encrypted, OpenOptions{Password: "owner"}); err != nil {
				t.Fatalf("open owner: %v", err)
			}
			if _, err := Open(encrypted, OpenOptions{Password: "nope"}); !errors.Is(err, ErrWrongPassword) {
				t.Fatalf("wrong password = %v", err)
			}
		})
	}
}

func TestOpenXRefStreamAndObjectStream(t *testing.T) {
	// Build a minimal PDF whose catalog and page tree live inside an object
	// stream and whose cross-reference is an xref stream.
	var objStm bytes.Buffer
	obj1 := `<< /Type /Catalog /Pages 2 0 R >>`
	obj2 := `<< /Type /Pages /Kids [] /Count 0 >>`
	header := fmt.Sprintf("1 0 2 %d ", len(obj1)+1)
	objStm.WriteString(header)
	objStm.WriteString(obj1)
	objStm.WriteByte('\n')
	objStm.WriteString(obj2)

	var file bytes.Buffer
	file.WriteString("%PDF-1.5\n%\xE2\xE3\xCF\xD3\n")
	offset5 := file.Len()
	fmt.Fprintf(&file, "5 0 obj\n<< /Type /ObjStm /N 2 /First %d /Length %d >>\nstream\n", len(header), objStm.Len())
	file.Write(objStm.Bytes())
	file.WriteString("\nendstream\nendobj\n")
	offset6 := file.Len()
	// Build xref stream data after we know offset6; use a placeholder length
	// and patch it by constructing the xref row with fixed widths.
	// W = [1 2 1]: type, field1, field2.
	rows := [][3]int{
		{0, 0, 0},       // 0 free
		{2, 5, 0},       // 1 compressed in obj 5 index 0
		{2, 5, 1},       // 2 compressed in obj 5 index 1
		{0, 0, 0},       // 3 free
		{0, 0, 0},       // 4 free
		{1, offset5, 0}, // 5 objstm
		{1, offset6, 0}, // 6 xref stream
	}
	var xrefData bytes.Buffer
	for _, row := range rows {
		xrefData.WriteByte(byte(row[0]))
		xrefData.WriteByte(byte(row[1] >> 8))
		xrefData.WriteByte(byte(row[1]))
		xrefData.WriteByte(byte(row[2]))
	}
	// xref stream object; size of xref data is known, offset6 is fixed because
	// the object header length is computed from the literal text below.
	header6 := fmt.Sprintf("6 0 obj\n<< /Type /XRef /Size 7 /W [1 2 1] /Root 1 0 R /Length %d >>\nstream\n", xrefData.Len())
	file.WriteString(header6)
	file.Write(xrefData.Bytes())
	file.WriteString("\nendstream\nendobj\n")
	file.WriteString("startxref\n")
	fmt.Fprintf(&file, "%d\n%%%%EOF\n", offset6)

	f, err := Open(file.Bytes(), OpenOptions{})
	if err != nil {
		t.Fatalf("open xref stream: %v", err)
	}
	catalog, err := f.Catalog()
	if err != nil {
		t.Fatalf("catalog: %v", err)
	}
	if typ, _ := catalog.NameValue("Type"); typ != "Catalog" {
		t.Fatalf("catalog type = %q", typ)
	}
	pagesObj, _ := catalog.Get("Pages")
	resolved, err := f.Resolve(pagesObj)
	if err != nil {
		t.Fatalf("resolve pages: %v", err)
	}
	pages, ok := resolved.(Dict)
	if !ok {
		t.Fatalf("pages = %T", resolved)
	}
	if count, _ := pages.IntValue("Count"); count != 0 {
		t.Fatalf("page count = %d", count)
	}
	// Rewriting materializes compressed objects as plain objects.
	out, err := f.Bytes(WriteOptions{})
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	f2, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen rewritten: %v", err)
	}
	if _, err := f2.Catalog(); err != nil {
		t.Fatalf("catalog after rewrite: %v", err)
	}
}

func TestRepairCorruptXref(t *testing.T) {
	data := generatePDF(t)
	// Corrupt the startxref offset while keeping objects intact.
	idx := bytes.LastIndex(data, []byte("startxref"))
	if idx < 0 {
		t.Fatal("no startxref")
	}
	corrupt := append([]byte(nil), data[:idx]...)
	corrupt = append(corrupt, []byte("startxref\n999999999\n%%EOF\n")...)
	if _, err := Open(corrupt, OpenOptions{}); err == nil {
		t.Fatal("expected error without repair")
	}
	f, err := Open(corrupt, OpenOptions{Repair: true})
	if err != nil {
		t.Fatalf("repair: %v", err)
	}
	if _, err := f.Catalog(); err != nil {
		t.Fatalf("catalog after repair: %v", err)
	}
}

func TestPermissionsFromValueSeparatesCopyAndAccessibility(t *testing.T) {
	accessibilityOnly := PermissionsFromValue(512)
	if accessibilityOnly.Copy || !accessibilityOnly.Accessibility {
		t.Fatalf("512 = %+v, want accessibility only", accessibilityOnly)
	}
	copyOnly := PermissionsFromValue(16)
	if !copyOnly.Copy || copyOnly.Accessibility {
		t.Fatalf("16 = %+v, want copy only", copyOnly)
	}
}
