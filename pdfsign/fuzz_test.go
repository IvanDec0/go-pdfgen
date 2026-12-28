package pdfsign_test

import (
	"testing"

	"github.com/IvanDec0/go-pdfgen/pdfsign"
)

func FuzzVerify(f *testing.F) {
	id := defaultIdentity(f, "ecdsa")
	base := makeSimplePDF(f)
	signed, _, err := pdfsign.Sign(base, pdfsign.SignOptions{
		Signer:      id.leafKey,
		Certificate: id.leaf,
		SigningTime: testSigningTime,
	})
	if err != nil {
		f.Fatalf("seed Sign: %v", err)
	}
	f.Add(signed)
	f.Add(buildMalformedSignaturePDF())
	f.Add([]byte("%PDF-1.7\n"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 256<<10 {
			return
		}
		reports, err := pdfsign.Verify(data, pdfsign.VerifyOptions{Roots: id.rootPool})
		if err != nil {
			return
		}
		for _, report := range reports {
			if len(report.Warnings) > 64 {
				t.Fatalf("too many warnings: %d", len(report.Warnings))
			}
		}
	})
}
