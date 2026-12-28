// Package pdfsign implements PAdES B-B digital signing and verification of
// PDF documents using only the Go standard library. It is exposed by the
// public pdfsign package.
package pdfsign

import "errors"

// Errors returned by signing and verification. Errors returned by Sign and
// Verify wrap one or more of these sentinels where applicable.
var (
	ErrInvalidPDF        = errors.New("pdfsign: invalid PDF")
	ErrEncrypted         = errors.New("pdfsign: encrypted PDF is not supported")
	ErrAlreadySigned     = errors.New("pdfsign: document already contains a signature")
	ErrInvalidOptions    = errors.New("pdfsign: invalid options")
	ErrInvalidSigner     = errors.New("pdfsign: invalid signer")
	ErrUnsupportedDigest = errors.New("pdfsign: unsupported digest algorithm")
	ErrInvalidPage       = errors.New("pdfsign: invalid page")
	ErrInvalidRect       = errors.New("pdfsign: invalid rectangle")
	ErrSignatureTooLarge = errors.New("pdfsign: signature does not fit the reserved placeholder")
)

// WarningCode identifies a non-fatal verification finding.
type WarningCode string

// Verification warning codes.
const (
	WarningMalformedByteRange         WarningCode = "malformed-byte-range"
	WarningMalformedContents          WarningCode = "malformed-contents"
	WarningContentsMismatch           WarningCode = "contents-mismatch"
	WarningMalformedCMS               WarningCode = "malformed-cms"
	WarningMissingSignedAttribute     WarningCode = "missing-signed-attribute"
	WarningSigningCertificateMismatch WarningCode = "signing-certificate-mismatch"
	WarningDigestMismatch             WarningCode = "digest-mismatch"
	WarningInvalidSignature           WarningCode = "invalid-signature"
	WarningUnsupportedAlgorithm       WarningCode = "unsupported-algorithm"
	WarningSignerCertNotFound         WarningCode = "signer-certificate-not-found"
	WarningUntrustedRoot              WarningCode = "untrusted-root"
	WarningCertificateExpired         WarningCode = "certificate-expired"
	WarningCertificateNotYetValid     WarningCode = "certificate-not-yet-valid"
	WarningCertificateInvalid         WarningCode = "certificate-invalid"
	WarningNoTrustRoots               WarningCode = "no-trust-roots"
	WarningTrailingChanges            WarningCode = "trailing-changes"
	WarningNoTimestamp                WarningCode = "no-timestamp"
	WarningRevocationNotChecked       WarningCode = "revocation-not-checked"
	WarningMultipleSigners            WarningCode = "multiple-signers"
	WarningDuplicateAttribute         WarningCode = "duplicate-attribute"
)

// Warning is a non-fatal verification finding with a stable code and a
// human-readable message.
type Warning struct {
	Code    WarningCode
	Message string
}

const maxWarnings = 64
const maxWarningMessage = 240

func addWarning(warnings *[]Warning, code WarningCode, message string) {
	if len(*warnings) >= maxWarnings {
		return
	}
	if len(message) > maxWarningMessage {
		message = message[:maxWarningMessage-3] + "..."
	}
	for _, existing := range *warnings {
		if existing.Code == code && existing.Message == message {
			return
		}
	}
	*warnings = append(*warnings, Warning{Code: code, Message: message})
}

func hasWarning(warnings []Warning, code WarningCode) bool {
	for _, warning := range warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}
