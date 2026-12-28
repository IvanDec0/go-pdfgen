package pdfsign_test

import (
	"crypto/x509"
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

var (
	benchmarkSignedBytes []byte
	benchmarkSignReport  *pdfsign.SignReport
	benchmarkReports     []pdfsign.SignatureReport
)

func BenchmarkSign(b *testing.B) {
	id := defaultIdentity(b, "rsa")
	input := makeFixturePDF(b)
	opts := pdfsign.SignOptions{
		Signer:       id.leafKey,
		Certificate:  id.leaf,
		Certificates: []*x509.Certificate{id.root},
		SigningTime:  testSigningTime,
		Name:         "Benchmark Signer",
		Appearance: &pdfsign.Appearance{
			Page: 1,
			Rect: pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
		},
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, report, err := pdfsign.Sign(input, opts)
		if err != nil {
			b.Fatal(err)
		}
		benchmarkSignedBytes = out
		benchmarkSignReport = report
	}
}

func BenchmarkVerify(b *testing.B) {
	id := defaultIdentity(b, "rsa")
	input := makeFixturePDF(b)
	signed, _, err := pdfsign.Sign(input, pdfsign.SignOptions{
		Signer:       id.leafKey,
		Certificate:  id.leaf,
		Certificates: []*x509.Certificate{id.root},
		SigningTime:  testSigningTime,
		Name:         "Benchmark Signer",
	})
	if err != nil {
		b.Fatal(err)
	}
	opts := pdfsign.VerifyOptions{Roots: id.rootPool}
	b.ReportAllocs()
	b.SetBytes(int64(len(signed)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		reports, err := pdfsign.Verify(signed, opts)
		if err != nil {
			b.Fatal(err)
		}
		if len(reports) != 1 || !reports[0].SignatureValid {
			b.Fatalf("unexpected reports: %+v", reports)
		}
		benchmarkReports = reports
	}
}
