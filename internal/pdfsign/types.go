package pdfsign

import (
	"crypto"
	"crypto/x509"
	"time"
)

// Rect is a PDF rectangle in page user space (points, origin at the bottom
// left of the page).
type Rect struct {
	X1 float64
	Y1 float64
	X2 float64
	Y2 float64
}

// Width returns the absolute width of the rectangle.
func (r Rect) Width() float64 { return r.X2 - r.X1 }

// Height returns the absolute height of the rectangle.
func (r Rect) Height() float64 { return r.Y2 - r.Y1 }

// Appearance configures the visible signature widget and its appearance
// stream. Page is one-based. Rect is expressed in page user space points,
// with X2 > X1 and Y2 > Y1. Lines overrides the default text lines
// ("Signed by", "Date", "Reason" and "Location" when present). FontSize is
// optional and defaults to 9 points. Appearance text is drawn with the core
// Helvetica font using WinAnsi encoding; characters outside that range are
// rendered as '?'.
type Appearance struct {
	Page     int
	Rect     Rect
	Lines    []string
	FontSize float64
}

// SignOptions configures Sign.
//
// Signer and Certificate are required. Certificate must be the certificate
// whose public key matches Signer. Certificates lists additional certificates
// (for example intermediates) to embed in the CMS SignedData. DigestAlgorithm
// defaults to SHA-256 and supports SHA-384 and SHA-512. SigningTime defaults
// to time.Now().UTC(). FieldName defaults to a unique "SignatureN" field.
// Name defaults to the certificate subject common name (or the full subject
// when it has no common name). Appearance is optional; when nil the signature
// is invisible and no page widget is added.
type SignOptions struct {
	Signer          crypto.Signer
	Certificate     *x509.Certificate
	Certificates    []*x509.Certificate
	DigestAlgorithm crypto.Hash
	SigningTime     time.Time
	FieldName       string
	Name            string
	Reason          string
	Location        string
	ContactInfo     string
	Appearance      *Appearance
}

// SignReport describes the signature produced by Sign. Page is the one-based
// page carrying the signature widget (for invisible signatures this is a
// hidden widget placed on page 1 when the document has pages), or 0 when no
// widget was placed. Visible reports whether the widget has a visible
// appearance.
type SignReport struct {
	FieldName        string
	Page             int
	Visible          bool
	Filter           string
	SubFilter        string
	DigestAlgorithm  string
	SigningTime      time.Time
	ByteRange        []int
	ContentsCapacity int
	CMSSize          int
	CertificateCount int
	SignerSubject    string
	SignerIssuer     string
	SerialNumber     string
}

// VerifyOptions configures Verify.
//
// Roots is the only trust anchor set; embedded certificates are never
// trusted as roots. Intermediates augments the intermediates extracted from
// each CMS SignedData. CurrentTime is used when a signature has no signing
// time; it defaults to time.Now().UTC().
type VerifyOptions struct {
	Roots         *x509.CertPool
	Intermediates *x509.CertPool
	CurrentTime   time.Time
}

// SignatureReport is the verification result for one PDF signature.
//
// SignatureValid reports that the CMS signature over the signed attributes
// verified with the signer certificate and that the required signed
// attributes (contentType, messageDigest and signingCertificateV2) are valid,
// which includes the messageDigest matching the ByteRange bytes. DigestValid
// isolates the messageDigest comparison. ByteRangeValid reports that the
// ByteRange is structurally valid and its gap matches the /Contents region;
// ContentsRangeValid isolates the gap check. CoversWholeDocument reports
// whether the ByteRange starts at byte 0 and ends at the end of the input;
// TrailingChanges is the number of bytes after the final range (for example
// from a later incremental update).
//
// Error is set for malformed signature structures or CMS/ByteRange problems
// that prevent complete verification; validation failures such as a bad
// signature, digest mismatch, expired certificate or untrusted chain are
// reported through the boolean fields and Warnings.
type SignatureReport struct {
	FieldName   string
	Page        int
	Filter      string
	SubFilter   string
	Name        string
	Reason      string
	Location    string
	ContactInfo string

	SigningTime     time.Time
	HasSigningTime  bool
	DigestAlgorithm string

	ByteRange           []int
	ByteRangeValid      bool
	ContentsRangeValid  bool
	CoversWholeDocument bool
	TrailingChanges     int
	ContentsLength      int
	CMSSize             int

	SignerSubject          string
	SignerIssuer           string
	SerialNumber           string
	CertNotBefore          time.Time
	CertNotAfter           time.Time
	CertValidAtSigningTime bool
	ChainTrusted           bool

	SignatureValid        bool
	DigestValid           bool
	SignedAttributesValid bool

	Timestamped       bool
	RevocationChecked bool

	Warnings []Warning
	Error    string
}
