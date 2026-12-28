package pdfsign_test

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

var testSigningTime = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

type testIdentity struct {
	root     *x509.Certificate
	rootKey  crypto.Signer
	leaf     *x509.Certificate
	leafKey  crypto.Signer
	rootPool *x509.CertPool
}

func newTestIdentity(t testing.TB, kind string, leafNotBefore, leafNotAfter time.Time) testIdentity {
	t.Helper()
	var rootKey, leafKey crypto.Signer
	switch kind {
	case "rsa":
		var err error
		rootKey, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		leafKey, err = rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
	case "ecdsa":
		var err error
		rootKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		leafKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown key kind %q", kind)
	}

	rootTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1001),
		Subject:               pkix.Name{CommonName: "pdfsign Test Root", Organization: []string{"go-pdfgen"}},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId:          []byte{1, 2, 3, 4, 5, 6, 7, 8},
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootKey.Public(), rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}

	leafTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(2002),
		Subject:               pkix.Name{CommonName: "pdfsign Test Signer", Organization: []string{"go-pdfgen"}},
		NotBefore:             leafNotBefore,
		NotAfter:              leafNotAfter,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageContentCommitment,
		SubjectKeyId:          []byte{8, 7, 6, 5, 4, 3, 2, 1},
		AuthorityKeyId:        root.SubjectKeyId,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, root, leafKey.Public(), rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(root)
	return testIdentity{root: root, rootKey: rootKey, leaf: leaf, leafKey: leafKey, rootPool: pool}
}

func newSelfSignedIdentityWithKeyUsage(t testing.TB, key crypto.Signer, keyUsage x509.KeyUsage) *x509.Certificate {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(4001),
		Subject:               pkix.Name{CommonName: "Usage Test Signer"},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		BasicConstraintsValid: true,
		KeyUsage:              keyUsage,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func newUnsupportedSigner(t testing.TB) (crypto.Signer, *x509.Certificate) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := newSelfSignedIdentityWithKeyUsage(t, key, x509.KeyUsageDigitalSignature)
	return key, cert
}

func defaultIdentity(t testing.TB, kind string) testIdentity {
	return newTestIdentity(t, kind, time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 27, 0, 0, 0, 0, time.UTC))
}

type chainIdentity struct {
	root             *x509.Certificate
	intermediate     *x509.Certificate
	leaf             *x509.Certificate
	leafKey          crypto.Signer
	rootPool         *x509.CertPool
	intermediatePool *x509.CertPool
}

func newChainIdentity(t testing.TB) chainIdentity {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	interKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(3001),
		Subject:               pkix.Name{CommonName: "Chain Root"},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId:          []byte{3, 1, 1, 1},
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTmpl, rootTmpl, rootKey.Public(), rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	interTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(3002),
		Subject:               pkix.Name{CommonName: "Chain Intermediate"},
		NotBefore:             time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		SubjectKeyId:          []byte{3, 2, 2, 2},
		AuthorityKeyId:        root.SubjectKeyId,
	}
	interDER, err := x509.CreateCertificate(rand.Reader, interTmpl, root, interKey.Public(), rootKey)
	if err != nil {
		t.Fatal(err)
	}
	intermediate, err := x509.ParseCertificate(interDER)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(3003),
		Subject:               pkix.Name{CommonName: "Chain Signer"},
		NotBefore:             time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2027, 1, 27, 0, 0, 0, 0, time.UTC),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		SubjectKeyId:          []byte{3, 3, 3, 3},
		AuthorityKeyId:        intermediate.SubjectKeyId,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, intermediate, leafKey.Public(), interKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	rootPool := x509.NewCertPool()
	rootPool.AddCert(root)
	intermediatePool := x509.NewCertPool()
	intermediatePool.AddCert(intermediate)
	return chainIdentity{
		root: root, intermediate: intermediate, leaf: leaf, leafKey: leafKey,
		rootPool: rootPool, intermediatePool: intermediatePool,
	}
}

func makeSimplePDF(t testing.TB) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Simple PDF for signing")
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func makeFixturePDF(t testing.TB) []byte {
	t.Helper()
	fontData, err := os.ReadFile(filepath.Join("..", "pdfgen", "testdata", "NotoSans-TestSubset.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
		pdfgen.WithCompression(false),
	)
	if err != nil {
		t.Fatal(err)
	}
	gen.SetTitle("PDFSIGN_FIXTURE_TITLE")
	gen.SetAuthor("PDFSIGN_FIXTURE_AUTHOR")
	if err := gen.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Original page one text TAMPER_TARGET")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText,
		X:    40, Y: 140, Width: 20, Height: 20,
		Contents: "Existing annotation content",
		Title:    "Existing annotation author",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "existing_field", Type: pdfgen.FormFieldText,
		X: 50, Y: 200, Width: 120, Height: 20,
		Value: "existing value",
	}); err != nil {
		t.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatal(err)
	}
	if err := gen.SetFont("Noto", "", 12); err != nil {
		t.Fatal(err)
	}
	gen.Text(50, 100, "Café — 日本語 ñandú")
	gen.AddBookmark(0, "Fixture bookmark", 1, 0)
	data, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func signWithIdentity(t *testing.T, id testIdentity, input []byte, opts pdfsign.SignOptions) ([]byte, *pdfsign.SignReport) {
	t.Helper()
	if opts.Signer == nil {
		opts.Signer = id.leafKey
	}
	if opts.Certificate == nil {
		opts.Certificate = id.leaf
	}
	if opts.Certificates == nil {
		opts.Certificates = []*x509.Certificate{id.root}
	}
	if opts.SigningTime.IsZero() {
		opts.SigningTime = testSigningTime
	}
	out, report, err := pdfsign.Sign(input, opts)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	return out, report
}

func hasWarningCode(warnings []pdfsign.Warning, code pdfsign.WarningCode) bool {
	for _, warning := range warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

func tamperSignedRange(t *testing.T, signed []byte, byteRange []int) []byte {
	t.Helper()
	limit := byteRange[1]
	idx := bytes.Index(signed[:limit], []byte("TAMPER_TARGET"))
	if idx < 0 {
		t.Fatal("fixture tamper marker not found in signed range")
	}
	out := append([]byte(nil), signed...)
	copy(out[idx:idx+len("TAMPER_TARGET")], []byte("TAMPER_TARGEt"))
	return out
}

func tamperCMSSignature(t *testing.T, signed []byte, byteRange []int) []byte {
	t.Helper()
	gapStart := byteRange[1]
	gapEnd := byteRange[2]
	if gapEnd < gapStart+2 || signed[gapStart] != '<' || signed[gapEnd-1] != '>' {
		t.Fatalf("unexpected Contents gap %d..%d", gapStart, gapEnd)
	}
	raw, err := hex.DecodeString(string(signed[gapStart+1 : gapEnd-1]))
	if err != nil {
		t.Fatalf("decode Contents hex: %v", err)
	}
	last := len(raw) - 1
	for last >= 0 && raw[last] == 0 {
		last--
	}
	if last < 0 {
		t.Fatal("Contents is all zero")
	}
	raw[last] ^= 0x01
	encoded := strings.ToUpper(hex.EncodeToString(raw))
	out := append([]byte(nil), signed...)
	copy(out[gapStart+1:gapEnd-1], []byte(encoded))
	return out
}

func appendIncrementalUpdate(t *testing.T, original []byte, objectBody string) []byte {
	t.Helper()
	rootRe := regexp.MustCompile(`/Root\s+(\d+)\s+(\d+)\s+R`)
	rootMatch := rootRe.FindSubmatch(original[bytes.LastIndex(original, []byte("trailer")):])
	if len(rootMatch) != 3 {
		t.Fatal("could not find trailer Root")
	}
	sizeRe := regexp.MustCompile(`/Size\s+(\d+)`)
	sizeMatch := sizeRe.FindSubmatch(original[bytes.LastIndex(original, []byte("trailer")):])
	if len(sizeMatch) != 2 {
		t.Fatal("could not find trailer Size")
	}
	oldSize, err := strconv.Atoi(string(sizeMatch[1]))
	if err != nil {
		t.Fatal(err)
	}
	startRe := regexp.MustCompile(`startxref\s+(\d+)`)
	startMatch := startRe.FindSubmatch(original[bytes.LastIndex(original, []byte("startxref")):])
	if len(startMatch) != 2 {
		t.Fatal("could not find startxref")
	}
	oldXref, err := strconv.Atoi(string(startMatch[1]))
	if err != nil {
		t.Fatal(err)
	}
	newNum := oldSize
	var out bytes.Buffer
	out.Write(original)
	if len(original) > 0 && original[len(original)-1] != '\n' {
		out.WriteByte('\n')
	}
	objOffset := out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", newNum, objectBody)
	xrefOffset := out.Len()
	out.WriteString("xref\n")
	fmt.Fprintf(&out, "%d 1\n", newNum)
	fmt.Fprintf(&out, "%010d 00000 n \n", objOffset)
	out.WriteString("trailer\n")
	fmt.Fprintf(&out, "<< /Size %d /Root %s %s R /Prev %d >>\n", newNum+1, rootMatch[1], rootMatch[2], oldXref)
	out.WriteString("startxref\n")
	fmt.Fprintf(&out, "%d\n%%%%EOF\n", xrefOffset)
	return out.Bytes()
}

func buildHandBuiltPDF(objects []string) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(objects)+1)
	for i, body := range objects {
		offsets[i+1] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", len(objects)+1)
	out.WriteString("0000000000 65535 f \n")
	for i := 1; i <= len(objects); i++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return out.Bytes()
}

func buildHandBuiltSignaturePDF(sigDict string) []byte {
	objects := []string{
		`<< /Type /Catalog /Pages 2 0 R /AcroForm 3 0 R >>`,
		`<< /Type /Pages /Kids [4 0 R] /Count 1 >>`,
		`<< /Fields [5 0 R] /SigFlags 3 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>`,
		`<< /FT /Sig /T (BrokenSig) /V 6 0 R >>`,
		sigDict,
	}
	return buildHandBuiltPDF(objects)
}

func buildMalformedSignaturePDF() []byte {
	return buildHandBuiltSignaturePDF(`<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /ETSI.CAdES.detached /ByteRange [0 10 20] /Contents <00> >>`)
}

func zeroContentsHex(signed []byte, byteRange []int) []byte {
	out := append([]byte(nil), signed...)
	gapStart, gapEnd := byteRange[1], byteRange[2]
	for i := gapStart + 1; i < gapEnd-1; i++ {
		out[i] = '0'
	}
	return out
}
