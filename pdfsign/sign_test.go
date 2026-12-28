package pdfsign_test

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"errors"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfedit"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

func TestSignVerifyRSAAndECDSA(t *testing.T) {
	base := makeFixturePDF(t)
	for _, kind := range []string{"rsa", "ecdsa"} {
		t.Run(kind, func(t *testing.T) {
			id := defaultIdentity(t, kind)
			signed, report := signWithIdentity(t, id, base, pdfsign.SignOptions{
				Name:        "Signer " + kind,
				Reason:      "Approval",
				Location:    "Buenos Aires",
				ContactInfo: "signer@example.test",
			})
			if report.FieldName != "Signature1" || report.Visible || report.Page != 1 {
				t.Fatalf("sign report = %+v", report)
			}
			if report.Filter != "Adobe.PPKLite" || report.SubFilter != "ETSI.CAdES.detached" ||
				report.DigestAlgorithm != "SHA-256" || !report.SigningTime.Equal(testSigningTime) {
				t.Fatalf("sign report fields = %+v", report)
			}
			if len(report.ByteRange) != 4 || report.ByteRange[0] != 0 || report.ContentsCapacity <= 0 || report.CMSSize <= 0 || report.CMSSize > report.ContentsCapacity {
				t.Fatalf("sign report sizing = %+v", report)
			}
			reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
			if err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if len(reports) != 1 {
				t.Fatalf("got %d reports, want 1", len(reports))
			}
			r := reports[0]
			if !r.SignatureValid || !r.DigestValid || !r.SignedAttributesValid || !r.ByteRangeValid ||
				!r.ContentsRangeValid || !r.CoversWholeDocument || !r.CertValidAtSigningTime || !r.ChainTrusted {
				t.Fatalf("valid report = %+v", r)
			}
			if r.Error != "" || r.TrailingChanges != 0 || r.FieldName != "Signature1" ||
				r.SubFilter != "ETSI.CAdES.detached" || r.DigestAlgorithm != "SHA-256" ||
				r.Name != "Signer "+kind || r.Reason != "Approval" || r.Location != "Buenos Aires" ||
				r.ContactInfo != "signer@example.test" {
				t.Fatalf("report metadata = %+v", r)
			}
			if !r.HasSigningTime || !r.SigningTime.Equal(testSigningTime) {
				t.Fatalf("signing time = %v (has=%t)", r.SigningTime, r.HasSigningTime)
			}
			if r.SignerSubject != id.leaf.Subject.String() || r.SignerIssuer != id.leaf.Issuer.String() ||
				r.SerialNumber != strings.ToUpper(id.leaf.SerialNumber.Text(16)) {
				t.Fatalf("signer metadata = %+v", r)
			}
			if !hasWarningCode(r.Warnings, pdfsign.WarningNoTimestamp) ||
				!hasWarningCode(r.Warnings, pdfsign.WarningRevocationNotChecked) {
				t.Fatalf("warnings = %+v", r.Warnings)
			}
			if r.Timestamped || r.RevocationChecked {
				t.Fatalf("timestamp/revocation flags = %+v", r)
			}
		})
	}
}

func TestSignDigestAlgorithms(t *testing.T) {
	base := makeFixturePDF(t)
	id := defaultIdentity(t, "rsa")
	cases := []struct {
		name string
		hash crypto.Hash
		want string
	}{
		{"default", 0, "SHA-256"},
		{"sha256", crypto.SHA256, "SHA-256"},
		{"sha384", crypto.SHA384, "SHA-384"},
		{"sha512", crypto.SHA512, "SHA-512"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signed, report := signWithIdentity(t, id, base, pdfsign.SignOptions{DigestAlgorithm: tc.hash})
			if report.DigestAlgorithm != tc.want {
				t.Fatalf("digest = %q, want %q", report.DigestAlgorithm, tc.want)
			}
			reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
			if err != nil || len(reports) != 1 {
				t.Fatalf("Verify = %+v, %v", reports, err)
			}
			if !reports[0].SignatureValid || reports[0].DigestAlgorithm != tc.want || reports[0].Error != "" {
				t.Fatalf("report = %+v", reports[0])
			}
		})
	}
}

func TestSignPreservesContentFormsAndAnnotations(t *testing.T) {
	base := makeFixturePDF(t)
	baseDoc, err := pdfedit.Open(base)
	if err != nil {
		t.Fatal(err)
	}
	beforeContent1, err := baseDoc.PageContent(1)
	if err != nil {
		t.Fatal(err)
	}
	beforeContent2, err := baseDoc.PageContent(2)
	if err != nil {
		t.Fatal(err)
	}
	beforeAnnots, err := baseDoc.Annotations(0)
	if err != nil {
		t.Fatal(err)
	}
	beforeFields, err := baseDoc.FormFields()
	if err != nil {
		t.Fatal(err)
	}

	for _, visible := range []bool{false, true} {
		name := "invisible"
		if visible {
			name = "visible"
		}
		t.Run(name, func(t *testing.T) {
			id := defaultIdentity(t, "rsa")
			opts := pdfsign.SignOptions{
				Name:     "Preservation Signer",
				Reason:   "Preserve everything",
				Location: "Room 42",
			}
			if visible {
				opts.Appearance = &pdfsign.Appearance{
					Page:  1,
					Rect:  pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
					Lines: nil,
				}
			}
			signed, report := signWithIdentity(t, id, base, opts)
			if report.Visible != visible {
				t.Fatalf("report visible = %t", report.Visible)
			}
			if report.Page != 1 {
				t.Fatalf("report page = %d", report.Page)
			}
			if visible {
				if !bytes.Contains(signed, []byte("Signed by: Preservation Signer")) ||
					!bytes.Contains(signed, []byte("Reason: Preserve everything")) {
					t.Fatal("visible appearance text not found in signed bytes")
				}
			}

			doc, err := pdfedit.Open(signed)
			if err != nil {
				t.Fatalf("open signed: %v", err)
			}
			if doc.PageCount() != 2 {
				t.Fatalf("page count = %d", doc.PageCount())
			}
			afterContent1, err := doc.PageContent(1)
			if err != nil {
				t.Fatal(err)
			}
			afterContent2, err := doc.PageContent(2)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(beforeContent1, afterContent1) || !bytes.Equal(beforeContent2, afterContent2) {
				t.Fatal("page content changed after signing")
			}
			pagesText, err := doc.ExtractText(pdfedit.TextOptions{})
			if err != nil {
				t.Fatalf("ExtractText: %v", err)
			}
			if len(pagesText) != 2 {
				t.Fatalf("text pages = %d", len(pagesText))
			}
			if !strings.Contains(pagesText[0].Text, "Original page one text") {
				t.Fatalf("page 1 text = %q", pagesText[0].Text)
			}
			if !strings.Contains(pagesText[1].Text, "Café") || !strings.Contains(pagesText[1].Text, "ñandú") {
				t.Fatalf("page 2 embedded font text = %q", pagesText[1].Text)
			}
			fields, err := doc.FormFields()
			if err != nil {
				t.Fatalf("FormFields: %v", err)
			}
			if len(fields) != len(beforeFields) {
				t.Fatalf("fields = %+v, want %d existing", fields, len(beforeFields))
			}
			foundField := false
			for _, field := range fields {
				if field.Name == "existing_field" && field.Value == "existing value" {
					foundField = true
				}
			}
			if !foundField {
				t.Fatalf("existing form field not preserved: %+v", fields)
			}
			annots, err := doc.Annotations(0)
			if err != nil {
				t.Fatalf("Annotations: %v", err)
			}
			if len(annots) != len(beforeAnnots)+1 {
				t.Fatalf("annotations = %d, want %d", len(annots), len(beforeAnnots)+1)
			}
			beforeWidgets := 0
			afterWidgets := 0
			foundExistingAnnot := false
			for _, annot := range beforeAnnots {
				if annot.Type == "Widget" {
					beforeWidgets++
				}
			}
			for _, annot := range annots {
				if annot.Type == "Widget" {
					afterWidgets++
				}
				if annot.Type == "Text" && annot.Contents == "Existing annotation content" {
					foundExistingAnnot = true
				}
			}
			if afterWidgets != beforeWidgets+1 {
				t.Fatalf("widget count = %d, want %d, annotations = %+v", afterWidgets, beforeWidgets+1, annots)
			}
			if !foundExistingAnnot {
				t.Fatalf("existing annotation not preserved: %+v", annots)
			}
			reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
			if err != nil || len(reports) != 1 || !reports[0].SignatureValid {
				t.Fatalf("Verify = %+v, %v", reports, err)
			}
			if reports[0].Page != 1 {
				t.Fatalf("verified page = %d", reports[0].Page)
			}
		})
	}
}

func TestSignDeterministicRSA(t *testing.T) {
	id := defaultIdentity(t, "rsa")
	base := makeFixturePDF(t)
	opts := pdfsign.SignOptions{
		Name:   "Deterministic",
		Reason: "Repeatable",
		Appearance: &pdfsign.Appearance{
			Page: 1,
			Rect: pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
		},
	}
	first, firstReport := signWithIdentity(t, id, base, opts)
	second, secondReport := signWithIdentity(t, id, base, opts)
	if !bytes.Equal(first, second) {
		t.Fatal("RSA signing with fixed time is not deterministic")
	}
	if firstReport.ByteRange[1] != secondReport.ByteRange[1] || firstReport.CMSSize != secondReport.CMSSize {
		t.Fatalf("reports differ: %+v vs %+v", firstReport, secondReport)
	}
	reports, err := pdfsign.Verify(first, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil || len(reports) != 1 || !reports[0].SignatureValid {
		t.Fatalf("Verify = %+v, %v", reports, err)
	}
}

func TestSignECDSARepeatableVerification(t *testing.T) {
	id := defaultIdentity(t, "ecdsa")
	base := makeFixturePDF(t)
	first, _ := signWithIdentity(t, id, base, pdfsign.SignOptions{})
	second, _ := signWithIdentity(t, id, base, pdfsign.SignOptions{})
	for i, signed := range [][]byte{first, second} {
		reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
		if err != nil || len(reports) != 1 || !reports[0].SignatureValid || reports[0].Error != "" {
			t.Fatalf("run %d Verify = %+v, %v", i, reports, err)
		}
	}
}

func TestSignRefusalsAndValidation(t *testing.T) {
	base := makeFixturePDF(t)
	rsaID := defaultIdentity(t, "rsa")
	ecdsaID := defaultIdentity(t, "ecdsa")
	signed, _ := signWithIdentity(t, rsaID, base, pdfsign.SignOptions{})
	unsupportedSigner, unsupportedCert := newUnsupportedSigner(t)
	badUsageCert := newSelfSignedIdentityWithKeyUsage(t, ecdsaID.leafKey, x509.KeyUsageKeyEncipherment)

	t.Run("encrypted input", func(t *testing.T) {
		gen, err := pdfgen.New(
			pdfgen.WithUnit(pdfgen.UnitPoint),
			pdfgen.WithDeterministicOutput(true),
			pdfgen.WithEncryption(pdfgen.EncryptionOptions{UserPassword: "reader", OwnerPassword: "owner"}),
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
		gen.Text(50, 100, "secret")
		encrypted, err := gen.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = pdfsign.Sign(encrypted, pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf})
		if !errors.Is(err, pdfsign.ErrEncrypted) {
			t.Fatalf("encrypted err = %v, want ErrEncrypted", err)
		}
	})

	t.Run("already signed", func(t *testing.T) {
		_, _, err := pdfsign.Sign(signed, pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf})
		if !errors.Is(err, pdfsign.ErrAlreadySigned) {
			t.Fatalf("already signed err = %v, want ErrAlreadySigned", err)
		}
	})

	t.Run("invalid pdf", func(t *testing.T) {
		_, _, err := pdfsign.Sign([]byte("not a PDF"), pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf})
		if !errors.Is(err, pdfsign.ErrInvalidPDF) {
			t.Fatalf("invalid pdf err = %v, want ErrInvalidPDF", err)
		}
		_, _, err = pdfsign.Sign(nil, pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf})
		if !errors.Is(err, pdfsign.ErrInvalidPDF) {
			t.Fatalf("empty input err = %v, want ErrInvalidPDF", err)
		}
	})

	cases := []struct {
		name string
		opts pdfsign.SignOptions
		want error
	}{
		{
			name: "nil signer",
			opts: pdfsign.SignOptions{Certificate: rsaID.leaf},
			want: pdfsign.ErrInvalidSigner,
		},
		{
			name: "nil certificate",
			opts: pdfsign.SignOptions{Signer: rsaID.leafKey},
			want: pdfsign.ErrInvalidSigner,
		},
		{
			name: "key mismatch",
			opts: pdfsign.SignOptions{Signer: ecdsaID.leafKey, Certificate: rsaID.leaf},
			want: pdfsign.ErrInvalidSigner,
		},
		{
			name: "unsupported key type",
			opts: pdfsign.SignOptions{Signer: unsupportedSigner, Certificate: unsupportedCert},
			want: pdfsign.ErrInvalidSigner,
		},
		{
			name: "certificate without digital signature usage",
			opts: pdfsign.SignOptions{Signer: ecdsaID.leafKey, Certificate: badUsageCert},
			want: pdfsign.ErrInvalidSigner,
		},
		{
			name: "unsupported digest",
			opts: pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf, DigestAlgorithm: crypto.SHA1},
			want: pdfsign.ErrUnsupportedDigest,
		},
		{
			name: "invalid chain certificate",
			opts: pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf, Certificates: []*x509.Certificate{nil}},
			want: pdfsign.ErrInvalidOptions,
		},
		{
			name: "whitespace field name",
			opts: pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf, FieldName: "   "},
			want: pdfsign.ErrInvalidOptions,
		},
		{
			name: "duplicate field name",
			opts: pdfsign.SignOptions{Signer: rsaID.leafKey, Certificate: rsaID.leaf, FieldName: "existing_field"},
			want: pdfsign.ErrInvalidOptions,
		},
		{
			name: "invalid page",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 3, Rect: pdfsign.Rect{X1: 10, Y1: 10, X2: 100, Y2: 50}},
			},
			want: pdfsign.ErrInvalidPage,
		},
		{
			name: "zero page",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 0, Rect: pdfsign.Rect{X1: 10, Y1: 10, X2: 100, Y2: 50}},
			},
			want: pdfsign.ErrInvalidPage,
		},
		{
			name: "empty rect",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 1, Rect: pdfsign.Rect{X1: 10, Y1: 10, X2: 10, Y2: 50}},
			},
			want: pdfsign.ErrInvalidRect,
		},
		{
			name: "reversed rect",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 1, Rect: pdfsign.Rect{X1: 100, Y1: 10, X2: 10, Y2: 50}},
			},
			want: pdfsign.ErrInvalidRect,
		},
		{
			name: "outside page rect",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 1, Rect: pdfsign.Rect{X1: 10, Y1: 10, X2: 700, Y2: 50}},
			},
			want: pdfsign.ErrInvalidRect,
		},
		{
			name: "invalid font size",
			opts: pdfsign.SignOptions{
				Signer: rsaID.leafKey, Certificate: rsaID.leaf,
				Appearance: &pdfsign.Appearance{Page: 1, Rect: pdfsign.Rect{X1: 10, Y1: 10, X2: 100, Y2: 50}, FontSize: -1},
			},
			want: pdfsign.ErrInvalidOptions,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := pdfsign.Sign(base, tc.opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestSignDirectAcroFormAndIndirectAnnots(t *testing.T) {
	pdf := buildHandBuiltPDF([]string{
		`<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [] >> >>`,
		`<< /Type /Pages /Kids [3 0 R] /Count 1 >>`,
		`<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Annots 4 0 R >>`,
		`[5 0 R]`,
		`<< /Type /Annot /Subtype /Text /Rect [10 10 30 30] /Contents (Existing note) /P 3 0 R >>`,
	})
	id := defaultIdentity(t, "ecdsa")
	signed, report := signWithIdentity(t, id, pdf, pdfsign.SignOptions{
		Appearance: &pdfsign.Appearance{
			Page:  1,
			Rect:  pdfsign.Rect{X1: 100, Y1: 100, X2: 250, Y2: 150},
			Lines: []string{"Custom line one", "Custom line two"},
		},
	})
	if !report.Visible || report.Page != 1 || report.FieldName != "Signature1" {
		t.Fatalf("report = %+v", report)
	}
	if !bytes.Contains(signed, []byte("(Custom line one)")) || !bytes.Contains(signed, []byte("(Custom line two)")) {
		t.Fatal("custom appearance lines not found in signed output")
	}
	reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil || len(reports) != 1 || !reports[0].SignatureValid {
		t.Fatalf("Verify = %+v, %v", reports, err)
	}
	doc, err := pdfedit.Open(signed)
	if err != nil {
		t.Fatal(err)
	}
	annots, err := doc.Annotations(1)
	if err != nil {
		t.Fatal(err)
	}
	foundExisting := false
	foundWidget := false
	for _, annot := range annots {
		switch {
		case annot.Type == "Text" && annot.Contents == "Existing note":
			foundExisting = true
		case annot.Type == "Widget":
			foundWidget = true
		}
	}
	if !foundExisting || !foundWidget {
		t.Fatalf("annotations = %+v", annots)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestSignCustomFieldNameAndDefaultUniqueness(t *testing.T) {
	id := defaultIdentity(t, "rsa")
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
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
	gen.Text(50, 100, "Field naming")
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "Signature1", Type: pdfgen.FormFieldText, X: 50, Y: 150, Width: 100, Height: 20,
	}); err != nil {
		t.Fatal(err)
	}
	base, err := gen.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	signed, report := signWithIdentity(t, id, base, pdfsign.SignOptions{})
	if report.FieldName != "Signature2" {
		t.Fatalf("default field name = %q, want Signature2", report.FieldName)
	}
	reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: id.rootPool})
	if err != nil || len(reports) != 1 || !reports[0].SignatureValid {
		t.Fatalf("Verify default name = %+v, %v", reports, err)
	}
	if reports[0].Name != id.leaf.Subject.CommonName {
		t.Fatalf("default Name = %q, want %q", reports[0].Name, id.leaf.Subject.CommonName)
	}
	_, report = signWithIdentity(t, id, base, pdfsign.SignOptions{FieldName: "CustomSig"})
	if report.FieldName != "CustomSig" {
		t.Fatalf("custom field name = %q", report.FieldName)
	}
}
