package pdfgen

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func expectedPermissionsValue(p Permissions) int32 {
	v := int32(-4)
	if !p.Print {
		v &^= 4
	}
	if !p.Modify {
		v &^= 8
	}
	if !p.Copy {
		v &^= 16
	}
	if !p.Annotate {
		v &^= 32
	}
	if !p.FillForms {
		v &^= 256
	}
	if !p.Accessibility {
		v &^= 512
	}
	if !p.Assemble {
		v &^= 1024
	}
	if !p.HighQualityPrint {
		v &^= 2048
	}
	return v
}

func buildEncryptedDoc(t *testing.T, opts EncryptionOptions) []byte {
	t.Helper()
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithDeterministicOutput(true),
		WithCompression(false),
		WithEncryption(opts),
	)
	doc.SetTitle("Secret Title")
	doc.SetAuthor("Ada")
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	doc.Text(20, 30, "Hello Secret")
	return mustBytes(t, doc)
}

func TestEncryptionAES128AndRC4Structure(t *testing.T) {
	perms := Permissions{Print: true, Copy: true, Accessibility: true}
	aesBytes := buildEncryptedDoc(t, EncryptionOptions{
		UserPassword: "user-pass", OwnerPassword: "owner-pass",
		Algorithm: EncryptionAES128, Permissions: &perms,
	})
	if bytes.Contains(aesBytes, []byte("Hello Secret")) || bytes.Contains(aesBytes, []byte("Secret Title")) {
		t.Error("encrypted PDF leaks plaintext content or metadata strings")
	}
	text := string(aesBytes)
	wantP := expectedPermissionsValue(perms)
	if !strings.Contains(text, "/ID [<") || !strings.Contains(text, "> <") {
		t.Errorf("trailer missing /ID entries: %s", text[len(text)-400:])
	}
	if !strings.Contains(text, "/Encrypt ") {
		t.Error("trailer missing /Encrypt reference")
	}

	objects := parsePDFObjects(t, aesBytes)
	var encryptBody string
	encryptRef := 0
	for id, obj := range objects {
		if strings.Contains(obj.body, "/Filter /Standard") {
			encryptBody = obj.body
			encryptRef = id
		}
	}
	if encryptBody == "" {
		t.Fatal("encrypt dictionary not found")
	}
	for _, want := range []string{
		"/Filter /Standard", "/V 4", "/R 4", "/Length 128",
		"/O <", "/U <", "/P " + itoaSimple(int(wantP)),
		"/EncryptMetadata true",
		"/CF << /StdCF << /CFM /AESV2 /AuthEvent /DocOpen /Length 16 >> >>",
		"/StmF /StdCF", "/StrF /StdCF",
	} {
		if !strings.Contains(encryptBody, want) {
			t.Errorf("AES encrypt dict missing %q: %s", want, encryptBody)
		}
	}
	if encryptRef == 0 {
		t.Fatal("encrypt ref not found")
	}
	// Info dictionary strings are encrypted (no literal Title value visible).
	for _, obj := range objects {
		if strings.Contains(obj.body, "/Producer") {
			if strings.Contains(obj.body, "Secret Title") || strings.Contains(obj.body, "(Ada)") {
				t.Errorf("info dictionary strings are not encrypted: %s", obj.body)
			}
		}
	}

	// Deterministic encryption produces identical bytes.
	again := buildEncryptedDoc(t, EncryptionOptions{
		UserPassword: "user-pass", OwnerPassword: "owner-pass",
		Algorithm: EncryptionAES128, Permissions: &perms,
	})
	if !bytes.Equal(aesBytes, again) {
		t.Error("deterministic encrypted output differs between identical documents")
	}

	// RC4-128 variant.
	rc4Bytes := buildEncryptedDoc(t, EncryptionOptions{
		UserPassword: "user-pass",
		Algorithm:    EncryptionRC4_128,
	})
	rc4Text := string(rc4Bytes)
	if !strings.Contains(rc4Text, "/V 2 /R 3 /Length 128") || !strings.Contains(rc4Text, "/P -4") {
		t.Errorf("RC4 encrypt dictionary incorrect: %s", rc4Text)
	}
	if strings.Contains(rc4Text, "/CFM /AESV2") {
		t.Error("RC4 encryption should not include AES crypt filter")
	}
	if bytes.Contains(rc4Bytes, []byte("Hello Secret")) {
		t.Error("RC4 encrypted PDF leaks plaintext content")
	}
	rc4Again := buildEncryptedDoc(t, EncryptionOptions{
		UserPassword: "user-pass",
		Algorithm:    EncryptionRC4_128,
	})
	if !bytes.Equal(rc4Bytes, rc4Again) {
		t.Error("deterministic RC4 output differs between identical documents")
	}

	// Empty algorithm defaults to AES and nil permissions allow every operation.
	defaultBytes := buildEncryptedDoc(t, EncryptionOptions{UserPassword: "u"})
	if !strings.Contains(string(defaultBytes), "/V 4 /R 4") || !strings.Contains(string(defaultBytes), "/P -4") {
		t.Errorf("default encryption should be AES-128 with all permissions")
	}
}

func itoaSimple(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

func TestEncryptionSetMethodAndValidation(t *testing.T) {
	doc := mustDocument(t, WithDeterministicOutput(true), WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	doc.Text(10, 20, "via setter")
	if err := doc.SetEncryption(EncryptionOptions{UserPassword: "pw", OwnerPassword: "owner"}); err != nil {
		t.Fatalf("SetEncryption: %v", err)
	}
	data := mustBytes(t, doc)
	if !strings.Contains(string(data), "/Filter /Standard") || bytes.Contains(data, []byte("via setter")) {
		t.Error("SetEncryption did not encrypt the document")
	}

	bad := mustDocument(t)
	if err := bad.SetEncryption(EncryptionOptions{UserPassword: "x", Algorithm: "rot13"}); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("SetEncryption bad algorithm = %v, want ErrInvalidOption", err)
	}
	if !errors.Is(bad.Err(), ErrInvalidOption) {
		t.Fatalf("sticky error = %v", bad.Err())
	}
	if _, err := New(WithEncryption(EncryptionOptions{Algorithm: "rot13"})); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("New with bad algorithm = %v, want ErrInvalidOption", err)
	}
}
