package pdfsign_test

import (
	"crypto/x509"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

func TestVerifyUnsignedAndInvalidInput(t *testing.T) {
	base := makeFixturePDF(t)
	reports, err := pdfsign.Verify(base, pdfsign.VerifyOptions{})
	if err != nil {
		t.Fatalf("Verify unsigned: %v", err)
	}
	if len(reports) != 0 {
		t.Fatalf("unsigned reports = %+v", reports)
	}
	if _, err := pdfsign.Verify([]byte("not a pdf"), pdfsign.VerifyOptions{}); !errors.Is(err, pdfsign.ErrInvalidPDF) {
		t.Fatalf("invalid pdf err = %v, want ErrInvalidPDF", err)
	}
	if _, err := pdfsign.Verify(nil, pdfsign.VerifyOptions{}); !errors.Is(err, pdfsign.ErrInvalidPDF) {
		t.Fatalf("nil input err = %v, want ErrInvalidPDF", err)
	}
}

func TestVerifyEncryptedRefused(t *testing.T) {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
		pdfgen.WithEncryption(pdfgen.EncryptionOptions{UserPassword: "", OwnerPassword: "owner"}),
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
	gen.Text(50, 100, "encrypted")
	encrypted, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pdfsign.Verify(encrypted, pdfsign.VerifyOptions{}); !errors.Is(err, pdfsign.ErrEncrypted) {
		t.Fatalf("verify encrypted err = %v, want ErrEncrypted", err)
	}
}

func TestVerifyTampering(t *testing.T) {
	id := defaultIdentity(t, "rsa")
	base := makeFixturePDF(t)
	signed, report := signWithIdentity(t, id, base, pdfsign.SignOptions{Name: "Tamper Signer"})

	t.Run("byte in signed range", func(t *testing.T) {
		tampered := tamperSignedRange(t, signed, report.ByteRange)
		reports, err := pdfsign.Verify(tampered, pdfsign.VerifyOptions{Roots: id.rootPool})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if len(reports) != 1 {
			t.Fatalf("reports = %d", len(reports))
		}
		r := reports[0]
		if r.SignatureValid || r.DigestValid || r.SignedAttributesValid || r.Error != "" {
			t.Fatalf("tampered report = %+v", r)
		}
		if !r.ByteRangeValid || !hasWarningCode(r.Warnings, pdfsign.WarningDigestMismatch) {
			t.Fatalf("tampered warnings = %+v", r.Warnings)
		}
	})

	t.Run("CMS signature bytes", func(t *testing.T) {
		tampered := tamperCMSSignature(t, signed, report.ByteRange)
		reports, err := pdfsign.Verify(tampered, pdfsign.VerifyOptions{Roots: id.rootPool})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if len(reports) != 1 {
			t.Fatalf("reports = %d", len(reports))
		}
		r := reports[0]
		if r.SignatureValid || !r.DigestValid || !r.SignedAttributesValid || r.Error != "" {
			t.Fatalf("tampered CMS report = %+v", r)
		}
		if !hasWarningCode(r.Warnings, pdfsign.WarningInvalidSignature) {
			t.Fatalf("tampered CMS warnings = %+v", r.Warnings)
		}
	})

	t.Run("all-zero Contents", func(t *testing.T) {
		tampered := zeroContentsHex(signed, report.ByteRange)
		reports, err := pdfsign.Verify(tampered, pdfsign.VerifyOptions{Roots: id.rootPool})
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if len(reports) != 1 {
			t.Fatalf("reports = %d", len(reports))
		}
		r := reports[0]
		if r.SignatureValid || r.Error == "" || !hasWarningCode(r.Warnings, pdfsign.WarningMalformedCMS) {
			t.Fatalf("zero contents report = %+v", r)
		}
	})
}

func TestVerifyTrailingChangesAndIncrementalRevision(t *testing.T) {
	id := defaultIdentity(t, "rsa")
	base := makeFixturePDF(t)
	signed, _ := signWithIdentity(t, id, base, pdfsign.SignOptions{})

	extra := []byte("\n% trailing bytes after signature\n")
	appended := append(append([]byte(nil), signed...), extra...)
	reports, err := pdfsign.Verify(appended, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil {
		t.Fatalf("Verify appended: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %d", len(reports))
	}
	r := reports[0]
	if !r.SignatureValid || !r.DigestValid || r.CoversWholeDocument || r.TrailingChanges != len(extra) {
		t.Fatalf("appended report = %+v", r)
	}
	if !hasWarningCode(r.Warnings, pdfsign.WarningTrailingChanges) {
		t.Fatalf("appended warnings = %+v", r.Warnings)
	}
	// Truncating the trailing bytes still leaves a valid PDF and reduces the
	// reported trailing change count.
	partial := appended[:len(signed)+5]
	reports, err = pdfsign.Verify(partial, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil {
		t.Fatalf("Verify partial trailing: %v", err)
	}
	if len(reports) != 1 || reports[0].TrailingChanges != 5 || reports[0].CoversWholeDocument {
		t.Fatalf("partial trailing report = %+v, %v", reports, err)
	}
	// Removing the trailing bytes entirely restores whole-document coverage.
	reports, err = pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil || len(reports) != 1 || reports[0].TrailingChanges != 0 || !reports[0].CoversWholeDocument {
		t.Fatalf("original report = %+v, %v", reports, err)
	}

	// A real incremental update using /Prev keeps the old signature valid and
	// reports the appended revision as trailing changes.
	updated := appendIncrementalUpdate(t, signed, "<< /IncrementalMarker true >>")
	delta := len(updated) - len(signed)
	reports, err = pdfsign.Verify(updated, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil {
		t.Fatalf("Verify incremental: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("incremental reports = %d", len(reports))
	}
	r = reports[0]
	if !r.SignatureValid || !r.DigestValid || r.Error != "" || r.CoversWholeDocument || r.TrailingChanges != delta {
		t.Fatalf("incremental report = %+v (delta=%d)", r, delta)
	}
	if !hasWarningCode(r.Warnings, pdfsign.WarningTrailingChanges) {
		t.Fatalf("incremental warnings = %+v", r.Warnings)
	}

	// Severely truncating the PDF must not panic.
	truncated := signed[:len(signed)-25]
	if _, err := pdfsign.Verify(truncated, pdfsign.VerifyOptions{Roots: id.rootPool}); err != nil && !errors.Is(err, pdfsign.ErrInvalidPDF) {
		t.Fatalf("truncated err = %v, want ErrInvalidPDF or a report", err)
	}
}

func TestVerifyTrustAndCertificateValidity(t *testing.T) {
	base := makeFixturePDF(t)
	id := defaultIdentity(t, "rsa")

	t.Run("wrong root", func(t *testing.T) {
		signed, _ := signWithIdentity(t, id, base, pdfsign.SignOptions{})
		wrongID := defaultIdentity(t, "rsa")
		reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: wrongID.rootPool})
		if err != nil || len(reports) != 1 {
			t.Fatalf("Verify = %+v, %v", reports, err)
		}
		r := reports[0]
		if !r.SignatureValid || !r.DigestValid || r.ChainTrusted || !r.CertValidAtSigningTime {
			t.Fatalf("wrong root report = %+v", r)
		}
		if !hasWarningCode(r.Warnings, pdfsign.WarningUntrustedRoot) {
			t.Fatalf("wrong root warnings = %+v", r.Warnings)
		}
	})

	t.Run("no roots", func(t *testing.T) {
		signed, _ := signWithIdentity(t, id, base, pdfsign.SignOptions{})
		reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{})
		if err != nil || len(reports) != 1 {
			t.Fatalf("Verify = %+v, %v", reports, err)
		}
		r := reports[0]
		if !r.SignatureValid || r.ChainTrusted {
			t.Fatalf("no roots report = %+v", r)
		}
		if !hasWarningCode(r.Warnings, pdfsign.WarningNoTrustRoots) {
			t.Fatalf("no roots warnings = %+v", r.Warnings)
		}
	})

	t.Run("expired at signing time", func(t *testing.T) {
		expiredID := newTestIdentity(t, "rsa",
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC))
		signed, _ := signWithIdentity(t, expiredID, base, pdfsign.SignOptions{})
		reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: expiredID.rootPool})
		if err != nil || len(reports) != 1 {
			t.Fatalf("Verify = %+v, %v", reports, err)
		}
		r := reports[0]
		if r.CertValidAtSigningTime || r.ChainTrusted {
			t.Fatalf("expired report = %+v", r)
		}
		if !r.SignatureValid || !r.DigestValid {
			t.Fatalf("expired cryptographic validity = %+v", r)
		}
		if !hasWarningCode(r.Warnings, pdfsign.WarningCertificateExpired) {
			t.Fatalf("expired warnings = %+v", r.Warnings)
		}
	})

	t.Run("not yet valid at signing time", func(t *testing.T) {
		futureID := newTestIdentity(t, "rsa",
			time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
			time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC))
		signed, _ := signWithIdentity(t, futureID, base, pdfsign.SignOptions{})
		reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: futureID.rootPool})
		if err != nil || len(reports) != 1 {
			t.Fatalf("Verify = %+v, %v", reports, err)
		}
		r := reports[0]
		if r.CertValidAtSigningTime || r.ChainTrusted || !hasWarningCode(r.Warnings, pdfsign.WarningCertificateNotYetValid) {
			t.Fatalf("future cert report = %+v", r)
		}
	})
}

func TestVerifyEmbeddedAndSuppliedIntermediates(t *testing.T) {
	chain := newChainIdentity(t)
	base := makeFixturePDF(t)

	signedWithChain, report, err := pdfsign.Sign(base, pdfsign.SignOptions{
		Signer:       chain.leafKey,
		Certificate:  chain.leaf,
		Certificates: []*x509.Certificate{chain.intermediate, chain.root},
		SigningTime:  testSigningTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.CertificateCount != 3 {
		t.Fatalf("certificate count = %d", report.CertificateCount)
	}
	reports, err := pdfsign.Verify(signedWithChain, pdfsign.VerifyOptions{Roots: chain.rootPool})
	if err != nil || len(reports) != 1 {
		t.Fatalf("Verify embedded = %+v, %v", reports, err)
	}
	if !reports[0].SignatureValid || !reports[0].ChainTrusted {
		t.Fatalf("embedded chain report = %+v", reports[0])
	}

	signedLeafOnly, _, err := pdfsign.Sign(base, pdfsign.SignOptions{
		Signer:      chain.leafKey,
		Certificate: chain.leaf,
		SigningTime: testSigningTime,
	})
	if err != nil {
		t.Fatal(err)
	}
	reports, err = pdfsign.Verify(signedLeafOnly, pdfsign.VerifyOptions{Roots: chain.rootPool})
	if err != nil || len(reports) != 1 {
		t.Fatalf("Verify leaf only no intermediates = %+v, %v", reports, err)
	}
	if !reports[0].SignatureValid || reports[0].ChainTrusted || !hasWarningCode(reports[0].Warnings, pdfsign.WarningUntrustedRoot) {
		t.Fatalf("leaf only no intermediates report = %+v", reports[0])
	}
	reports, err = pdfsign.Verify(signedLeafOnly, pdfsign.VerifyOptions{
		Roots:         chain.rootPool,
		Intermediates: chain.intermediatePool,
	})
	if err != nil || len(reports) != 1 {
		t.Fatalf("Verify supplied intermediates = %+v, %v", reports, err)
	}
	if !reports[0].SignatureValid || !reports[0].ChainTrusted {
		t.Fatalf("supplied intermediates report = %+v", reports[0])
	}
}

func TestVerifyNestedInheritedFieldAndWidget(t *testing.T) {
	pdf := buildHandBuiltPDF([]string{
		`<< /Type /Catalog /Pages 2 0 R /AcroForm 3 0 R >>`,
		`<< /Type /Pages /Kids [4 0 R] /Count 1 >>`,
		`<< /Fields [5 0 R] /SigFlags 3 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots [8 0 R] >>`,
		`<< /FT /Sig /T (Parent) /Kids [6 0 R] >>`,
		`<< /T (Child) /V 7 0 R /Kids [8 0 R] >>`,
		`<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /ETSI.CAdES.detached /ByteRange [0 10 20] /Contents <00> >>`,
		`<< /Type /Annot /Subtype /Widget /Parent 6 0 R /P 4 0 R /Rect [10 10 50 50] >>`,
	})
	reports, err := pdfsign.Verify(pdf, pdfsign.VerifyOptions{})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(reports) != 1 {
		t.Fatalf("reports = %+v", reports)
	}
	r := reports[0]
	if r.FieldName != "Parent.Child" || r.Page != 1 {
		t.Fatalf("nested field = %+v", r)
	}
	if r.SignatureValid || r.Error == "" {
		t.Fatalf("nested malformed signature accepted: %+v", r)
	}
}

func TestVerifyMalformedSignatures(t *testing.T) {
	cases := []struct {
		name        string
		pdf         []byte
		wantErrPart string
		wantWarning pdfsign.WarningCode
	}{
		{
			name:        "malformed ByteRange",
			pdf:         buildMalformedSignaturePDF(),
			wantErrPart: "malformed ByteRange",
			wantWarning: pdfsign.WarningMalformedByteRange,
		},
		{
			name: "ByteRange gap mismatch",
			pdf: buildHandBuiltSignaturePDF(
				`<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /ETSI.CAdES.detached /ByteRange [0 20 30 10] /Contents <00> >>`),
			wantErrPart: "gap does not match",
			wantWarning: pdfsign.WarningContentsMismatch,
		},
		{
			name: "missing Contents",
			pdf: buildHandBuiltSignaturePDF(
				`<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /ETSI.CAdES.detached /ByteRange [0 20 30 10] >>`),
			wantErrPart: "malformed Contents",
			wantWarning: pdfsign.WarningMalformedContents,
		},
		{
			name: "missing ByteRange",
			pdf: buildHandBuiltSignaturePDF(
				`<< /Type /Sig /Filter /Adobe.PPKLite /SubFilter /ETSI.CAdES.detached /Contents <00> >>`),
			wantErrPart: "malformed ByteRange",
			wantWarning: pdfsign.WarningMalformedByteRange,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reports, err := pdfsign.Verify(tc.pdf, pdfsign.VerifyOptions{})
			if err != nil {
				t.Fatalf("Verify returned top-level error for malformed signature: %v", err)
			}
			if len(reports) != 1 {
				t.Fatalf("reports = %+v", reports)
			}
			r := reports[0]
			if r.FieldName != "BrokenSig" || r.Error == "" || !strings.Contains(r.Error, tc.wantErrPart) {
				t.Fatalf("malformed report = %+v", r)
			}
			if r.SignatureValid || r.ByteRangeValid || !hasWarningCode(r.Warnings, tc.wantWarning) {
				t.Fatalf("malformed flags/warnings = %+v", r)
			}
		})
	}

	// Corners of hand-built malformed ByteRange arrays must not panic.
	extra := []struct {
		name string
		body string
	}{
		{"non-array ByteRange", `<< /Type /Sig /ByteRange 12 /Contents <00> >>`},
		{"non-integer ByteRange", `<< /Type /Sig /ByteRange [0 1 2 x] /Contents <00> >>`},
		{"negative ByteRange", `<< /Type /Sig /ByteRange [0 -1 2 3] /Contents <00> >>`},
		{"ByteRange not starting at zero", `<< /Type /Sig /ByteRange [1 2 3 4] /Contents <00> >>`},
		{"ByteRange beyond file", `<< /Type /Sig /ByteRange [0 10 20 999999] /Contents <00> >>`},
		{"ByteRange overlap", `<< /Type /Sig /ByteRange [0 100 50 10] /Contents <00> >>`},
	}
	for _, tc := range extra {
		t.Run(tc.name, func(t *testing.T) {
			reports, err := pdfsign.Verify(buildHandBuiltSignaturePDF(tc.body), pdfsign.VerifyOptions{})
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if len(reports) != 1 || reports[0].SignatureValid || reports[0].Error == "" {
				t.Fatalf("report = %+v", reports)
			}
		})
	}
}
