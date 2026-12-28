package pdfsign_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"time"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

func exampleCertificate() (*ecdsa.PrivateKey, *x509.Certificate, *x509.CertPool) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		panic(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Example Signer"},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		panic(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		panic(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return key, cert, pool
}

func ExampleSign() {
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	if err := doc.AddPage(); err != nil {
		panic(err)
	}
	doc.Text(50, 100, "Document to sign")
	pdfBytes, err := doc.Bytes()
	if err != nil {
		panic(err)
	}
	key, cert, roots := exampleCertificate()
	signed, report, err := pdfsign.Sign(pdfBytes, pdfsign.SignOptions{
		Signer:      key,
		Certificate: cert,
		SigningTime: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
		Name:        "Example Signer",
		Reason:      "Example",
		Appearance: &pdfsign.Appearance{
			Page: 1,
			Rect: pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
		},
	})
	if err != nil {
		panic(err)
	}
	reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: roots})
	if err != nil {
		panic(err)
	}
	r := reports[0]
	fmt.Printf("field=%s signature=%t digest=%t trusted=%t\n",
		report.FieldName, r.SignatureValid, r.DigestValid, r.ChainTrusted)
	// Output:
	// field=Signature1 signature=true digest=true trusted=true
}
