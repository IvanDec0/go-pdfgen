// Command sign generates a small PDF, signs it with a fresh in-memory test
// certificate using PAdES B-B (pdfsign), verifies the signature and prints the
// signing and verification report. An optional path argument writes the signed
// PDF to disk.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"os"
	"time"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

func main() {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		fatal(err)
	}
	gen.SetTitle("Signed example")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		fatal(err)
	}
	gen.Text(50, 100, "This document is signed with PAdES B-B.")
	base, err := gen.Bytes()
	if err != nil {
		fatal(err)
	}

	signTime := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	leafKey, leafCert, roots, err := makeCertificateChain(signTime)
	if err != nil {
		fatal(err)
	}
	signed, signReport, err := pdfsign.Sign(base, pdfsign.SignOptions{
		Signer:      leafKey,
		Certificate: leafCert,
		SigningTime: signTime,
		Name:        "Example Signer",
		Reason:      "Example approval",
		Location:    "Buenos Aires",
		Appearance: &pdfsign.Appearance{
			Page: 1,
			Rect: pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
		},
	})
	if err != nil {
		fatal(err)
	}
	reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: roots})
	if err != nil {
		fatal(err)
	}
	if len(reports) != 1 {
		fatal(fmt.Errorf("expected one signature, got %d", len(reports)))
	}
	verify := reports[0]
	fmt.Printf("sign: field=%s page=%d visible=%t digest=%s cms_bytes=%d\n",
		signReport.FieldName, signReport.Page, signReport.Visible, signReport.DigestAlgorithm, signReport.CMSSize)
	fmt.Printf("verify: valid=%t digest=%t trusted=%t covers_all=%t warnings=%d\n",
		verify.SignatureValid, verify.DigestValid, verify.ChainTrusted, verify.CoversWholeDocument, len(verify.Warnings))
	for _, warning := range verify.Warnings {
		fmt.Printf("warning: %s: %s\n", warning.Code, warning.Message)
	}
	if len(os.Args) > 1 {
		if err := os.WriteFile(os.Args[1], signed, 0o644); err != nil {
			fatal(err)
		}
		fmt.Printf("wrote %s\n", os.Args[1])
	}
}

func makeCertificateChain(signTime time.Time) (*rsa.PrivateKey, *x509.Certificate, *x509.CertPool, error) {
	rootKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, err
	}
	rootTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Example Root"},
		NotBefore:             signTime.Add(-24 * time.Hour),
		NotAfter:              signTime.Add(365 * 24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, rootKey.Public(), rootKey)
	if err != nil {
		return nil, nil, nil, err
	}
	rootCert, err := x509.ParseCertificate(rootDER)
	if err != nil {
		return nil, nil, nil, err
	}

	leafKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, nil, nil, err
	}
	leafTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		Subject:               pkix.Name{CommonName: "Example Signer"},
		NotBefore:             signTime.Add(-24 * time.Hour),
		NotAfter:              signTime.Add(180 * 24 * time.Hour),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTemplate, rootCert, leafKey.Public(), rootKey)
	if err != nil {
		return nil, nil, nil, err
	}
	leafCert, err := x509.ParseCertificate(leafDER)
	if err != nil {
		return nil, nil, nil, err
	}
	roots := x509.NewCertPool()
	roots.AddCert(rootCert)
	return leafKey, leafCert, roots, nil
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
