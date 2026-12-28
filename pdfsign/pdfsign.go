// Package pdfsign signs and verifies PDF documents with PAdES B-B detached
// CMS signatures using only the Go standard library.
//
// Sign rewrites the input PDF, adds a /Sig AcroForm field (and optionally a
// visible widget appearance) and signs the whole output except the /Contents
// hex string with a CMS SignedData structure using ETSI.CAdES.detached
// semantics. Verify works on arbitrary PDF bytes,
// including incremental revisions (/Prev chains), locating signature fields
// and verifying ByteRange digest, signed attributes, CMS signature, signer
// certificate validity and (when Roots are supplied) certificate chain trust.
//
// PAdES B-B has no RFC 3161 signature timestamp, DocMDP/certification
// signatures, incremental countersigning, OCSP/CRL revocation checking or
// network access. Encrypted inputs and documents that already contain a
// signature are refused with typed errors.
package pdfsign

import (
	core "github.com/IvanDec0/go-pdfgen/internal/pdfsign"
)

// Rect is a PDF rectangle in page user space (points, origin at the bottom
// left of the page).
type Rect = core.Rect

// Appearance configures a visible signature widget and its appearance stream.
// Page is one-based. Rect is expressed in page user space points. Lines
// overrides the default "Signed by", "Date", "Reason" and "Location" lines.
// Appearance text uses core Helvetica WinAnsi encoding. A nil Appearance on
// SignOptions produces an invisible signature (a hidden widget is placed on
// page 1 when the document has pages).
type Appearance = core.Appearance

// SignOptions configures Sign. Signer and Certificate are required;
// Certificate must match Signer's public key. DigestAlgorithm defaults to
// SHA-256 (SHA-384 and SHA-512 are supported). SigningTime defaults to the
// current UTC time. FieldName defaults to a unique SignatureN field. Name
// defaults to the certificate subject common name. All text options are
// stored in the signature dictionary.
type SignOptions = core.SignOptions

// SignReport describes the signature created by Sign. Page is the one-based
// page carrying the signature widget (invisible signatures use a hidden
// widget on page 1 when the document has pages), or 0 when no widget was
// placed. Visible reports whether the widget has a visible appearance.
type SignReport = core.SignReport

// VerifyOptions configures Verify. Roots is the trust anchor set;
// Intermediates augments the intermediates embedded in each CMS. CurrentTime
// is used when a signature has no signing time and defaults to the current UTC
// time. Revocation is never checked over the network.
type VerifyOptions = core.VerifyOptions

// SignatureReport is the verification result for one PDF signature.
// SignatureValid reports a valid CMS signature over valid required signed
// attributes (contentType, messageDigest and signingCertificateV2), including
// a matching ByteRange digest. DigestValid isolates the messageDigest check.
// ByteRangeValid reports valid ByteRange structure and a gap matching the
// /Contents region. CoversWholeDocument and TrailingChanges describe coverage.
// Error is set for malformed signature structures; validation failures are
// reported through the boolean fields and Warnings.
type SignatureReport = core.SignatureReport

// Warning is a structured non-fatal verification finding.
type Warning = core.Warning

// WarningCode identifies a verification warning category.
type WarningCode = core.WarningCode

// Verification warning codes.
const (
	WarningMalformedByteRange         = core.WarningMalformedByteRange
	WarningMalformedContents          = core.WarningMalformedContents
	WarningContentsMismatch           = core.WarningContentsMismatch
	WarningMalformedCMS               = core.WarningMalformedCMS
	WarningMissingSignedAttribute     = core.WarningMissingSignedAttribute
	WarningSigningCertificateMismatch = core.WarningSigningCertificateMismatch
	WarningDigestMismatch             = core.WarningDigestMismatch
	WarningInvalidSignature           = core.WarningInvalidSignature
	WarningUnsupportedAlgorithm       = core.WarningUnsupportedAlgorithm
	WarningSignerCertNotFound         = core.WarningSignerCertNotFound
	WarningUntrustedRoot              = core.WarningUntrustedRoot
	WarningCertificateExpired         = core.WarningCertificateExpired
	WarningCertificateNotYetValid     = core.WarningCertificateNotYetValid
	WarningCertificateInvalid         = core.WarningCertificateInvalid
	WarningNoTrustRoots               = core.WarningNoTrustRoots
	WarningTrailingChanges            = core.WarningTrailingChanges
	WarningNoTimestamp                = core.WarningNoTimestamp
	WarningRevocationNotChecked       = core.WarningRevocationNotChecked
	WarningMultipleSigners            = core.WarningMultipleSigners
	WarningDuplicateAttribute         = core.WarningDuplicateAttribute
)

// Errors returned by Sign and Verify. Returned errors wrap these sentinels
// where applicable; use errors.Is to test them.
var (
	ErrInvalidPDF        = core.ErrInvalidPDF
	ErrEncrypted         = core.ErrEncrypted
	ErrAlreadySigned     = core.ErrAlreadySigned
	ErrInvalidOptions    = core.ErrInvalidOptions
	ErrInvalidSigner     = core.ErrInvalidSigner
	ErrUnsupportedDigest = core.ErrUnsupportedDigest
	ErrInvalidPage       = core.ErrInvalidPage
	ErrInvalidRect       = core.ErrInvalidRect
	ErrSignatureTooLarge = core.ErrSignatureTooLarge
)

// Sign signs input with a PAdES B-B detached CMS signature and returns the
// rewritten PDF and a report. It supports RSA PKCS#1 v1.5 and ECDSA keys with
// SHA-256 (default), SHA-384 or SHA-512. The whole output except the /Contents
// hex string is covered by /ByteRange. Existing pages, content, annotations
// and AcroForm fields are preserved; a /FT /Sig field is added to /Fields and
// /SigFlags is set to 3. With a non-nil Appearance a visible widget annotation
// and /AP appearance stream are added to the selected page without changing
// the page content stream.
//
// Sign refuses encrypted documents (ErrEncrypted), documents that already
// contain a signature (ErrAlreadySigned), invalid options, signer/certificate
// mismatches (ErrInvalidSigner), unsupported digests (ErrUnsupportedDigest),
// invalid visible pages (ErrInvalidPage) and invalid rectangles
// (ErrInvalidRect). Expired certificates are not rejected at signing time;
// verification reports their validity at the signing time.
func Sign(input []byte, opts SignOptions) ([]byte, *SignReport, error) {
	return core.Sign(input, opts)
}

// Verify verifies every signature found in input and returns one
// SignatureReport per signature field in document order. It accepts arbitrary
// PDF bytes, including incremental revisions (/Prev chains), and does not
// require the file to have been produced by Sign.
//
// The returned error is reserved for document-level failures: malformed PDF
// input (ErrInvalidPDF) and encrypted input (ErrEncrypted). Malformed
// individual signatures produce a report with Error and Warnings set instead
// of failing the whole call.
//
// For each signature Verify validates the ByteRange structure and coverage,
// checks that the ByteRange gap matches the /Contents region, decodes the CMS
// SignedData, matches the signer certificate, verifies contentType,
// messageDigest (against the ByteRange bytes) and signingCertificateV2 signed
// attributes, verifies the RSA or ECDSA signature over the DER SET OF signed
// attributes, checks certificate validity at the signing time (or now if no
// signing time is present), and verifies chain trust against opts.Roots with
// embedded certificates and opts.Intermediates as intermediates. Embedded
// roots are never trusted implicitly. Warnings always note that no verified
// timestamp is present (PAdES B-T is unsupported) and that revocation was not
// checked (no network OCSP/CRL access).
func Verify(input []byte, opts VerifyOptions) ([]SignatureReport, error) {
	return core.Verify(input, opts)
}
