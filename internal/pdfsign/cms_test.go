package pdfsign

import (
	"bytes"
	"crypto"
	"encoding/asn1"
	"math/big"
	"testing"
	"time"
)

func testValidCMS(tb testing.TB) []byte {
	tb.Helper()
	key, cert := testSigningIdentity(tb)
	contentDigest, err := hashParts(crypto.SHA256, []byte("payload"))
	if err != nil {
		tb.Fatal(err)
	}
	cmsBytes, err := buildCMSSignedData(cmsSignOptions{
		DigestAlgorithm: crypto.SHA256,
		Certificate:     cert,
		Signer:          key,
		SigningTime:     time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
		ContentDigest:   contentDigest,
	})
	if err != nil {
		tb.Fatal(err)
	}
	return cmsBytes
}

func TestDERPrimitives(t *testing.T) {
	if got := derInt64(0); !bytes.Equal(got, []byte{0x02, 0x01, 0x00}) {
		t.Fatalf("derInt64(0) = %x", got)
	}
	if got := derInt64(128); !bytes.Equal(got, []byte{0x02, 0x02, 0x00, 0x80}) {
		t.Fatalf("derInt64(128) = %x", got)
	}
	for _, oid := range []asn1.ObjectIdentifier{
		{1, 2, 840, 113549, 1, 7, 2},
		{2, 16, 840, 1, 101, 3, 4, 2, 1},
		{1, 2, 840, 10045, 4, 3, 2},
	} {
		encoded := derOID(oid)
		el, rest, err := readDER(encoded)
		if err != nil || len(rest) != 0 {
			t.Fatalf("readDER(oid %v) = %v rest=%x", oid, err, rest)
		}
		decoded, err := parseOIDElement(el)
		if err != nil || !decoded.Equal(oid) {
			t.Fatalf("OID roundtrip %v -> %v, %v", oid, decoded, err)
		}
	}
	times := []time.Time{
		time.Date(2026, 12, 28, 12, 34, 56, 0, time.UTC),
		time.Date(2049, 12, 31, 23, 59, 59, 0, time.UTC),
		time.Date(2050, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(1949, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	for _, want := range times {
		encoded := derTime(want)
		el, rest, err := readDER(encoded)
		if err != nil || len(rest) != 0 {
			t.Fatalf("readDER(time) = %v rest=%x", err, rest)
		}
		got, err := parseDERTime(el)
		if err != nil || !got.Equal(want) {
			t.Fatalf("time roundtrip %v -> %v, %v", want, got, err)
		}
	}
	if el, _, _ := readDER(derInteger(big.NewInt(1))); el.tag != 0x02 {
		t.Fatalf("integer tag = %x", el.tag)
	}
}

func TestParsePDFDateAndGapContents(t *testing.T) {
	cases := []struct {
		in   string
		want time.Time
		ok   bool
	}{
		{"D:20261228120000+00'00'", time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), true},
		{"D:20261228120000Z", time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), true},
		{"D:20261228120000-03'00'", time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC), true},
		{"D:202612281200", time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC), true},
		{"20261228120000", time.Time{}, false},
		{"D:bad", time.Time{}, false},
	}
	for _, tc := range cases {
		got, ok := parsePDFDate(tc.in)
		if ok != tc.ok || (ok && !got.Equal(tc.want)) {
			t.Fatalf("parsePDFDate(%q) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	decoded, ok := decodeGapContents([]byte(" <00ff 0102> "))
	if !ok || !bytes.Equal(decoded, []byte{0x00, 0xff, 0x01, 0x02}) {
		t.Fatalf("gap hex = %x, %v", decoded, ok)
	}
	decoded, ok = decodeGapContents([]byte("(a\\(b)"))
	if !ok || string(decoded) != "a(b" {
		t.Fatalf("gap literal = %q, %v", decoded, ok)
	}
	if _, ok := decodeGapContents([]byte("not-hex")); ok {
		t.Fatal("invalid gap decoded")
	}
}

func TestCMSBuildParseVerifyAndTamper(t *testing.T) {
	cmsBytes := testValidCMS(t)
	parsed, err := parseCMS(cmsBytes)
	if err != nil {
		t.Fatalf("parseCMS: %v", err)
	}
	if parsed.signerInfo == nil || parsed.encapsulated || len(parsed.certificates) != 1 {
		t.Fatalf("parsed = %+v", parsed)
	}
	result := verifyCMS(cmsBytes, [][]byte{[]byte("pay"), []byte("load")})
	if result.parseError != "" || !result.digestValid || !result.signedAttrsValid || !result.cryptoValid {
		t.Fatalf("verifyCMS = %+v", result)
	}
	if !result.hasSigningTime || !result.signingTime.Equal(time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("signing time = %v", result.signingTime)
	}
	if result.digestName != "SHA-256" || result.signingCert == nil {
		t.Fatalf("metadata = %+v", result)
	}
	// Trailing zero padding is ignored.
	padded := append(append([]byte(nil), cmsBytes...), make([]byte, 64)...)
	if result := verifyCMS(padded, [][]byte{[]byte("payload")}); !result.cryptoValid {
		t.Fatalf("padded verifyCMS = %+v", result)
	}
	// Non-zero trailing bytes are rejected.
	badPad := append(append([]byte(nil), cmsBytes...), 0, 0, 1)
	if result := verifyCMS(badPad, [][]byte{[]byte("payload")}); result.parseError == "" {
		t.Fatalf("bad padding verifyCMS = %+v", result)
	}
	// Wrong signed content fails the digest.
	if result := verifyCMS(cmsBytes, [][]byte{[]byte("different")}); result.digestValid || result.signedAttrsValid {
		t.Fatalf("wrong content verifyCMS = %+v", result)
	}
	// Tamper the signature bytes.
	tampered := append([]byte(nil), cmsBytes...)
	tampered[len(tampered)-1] ^= 0x01
	result = verifyCMS(tampered, [][]byte{[]byte("payload")})
	if result.parseError != "" || !result.digestValid || result.cryptoValid {
		t.Fatalf("tampered verifyCMS = %+v", result)
	}
}

func FuzzParseCMS(f *testing.F) {
	key, cert := testSigningIdentity(f)
	digest, err := hashParts(crypto.SHA256, []byte("payload"))
	if err != nil {
		f.Fatal(err)
	}
	valid, err := buildCMSSignedData(cmsSignOptions{
		DigestAlgorithm: crypto.SHA256,
		Certificate:     cert,
		Signer:          key,
		SigningTime:     time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
		ContentDigest:   digest,
	})
	if err != nil {
		f.Fatal(err)
	}
	f.Add(valid)
	f.Add(valid[:len(valid)/2])
	f.Add([]byte{})
	f.Add([]byte{0x30, 0x80, 0x00})
	f.Add(make([]byte, 64))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		parsed, err := parseCMS(data)
		if err != nil {
			return
		}
		if parsed == nil {
			t.Fatal("nil parsed with nil error")
		}
		result := verifyCMS(data, [][]byte{[]byte("payload")})
		if len(result.warnings) > maxWarnings {
			t.Fatalf("warnings = %d", len(result.warnings))
		}
	})
}
