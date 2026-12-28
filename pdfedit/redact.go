package pdfedit

import (
	"errors"
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfdoc"
)

// RedactTarget selects content to remove. Exactly one of Term, Regex or Rect
// must be set. Page is one-based. For Term and Regex, Page 0 selects every
// page; for Rect, Page is required.
//
// Rect is specified in unrotated default page user space in points (origin at
// the page origin, y up), matching the coordinates of Glyph.Quad returned by
// ExtractText. Page /Rotate and CropBox offsets are not applied to Rect.
type RedactTarget = pdfdoc.RedactTarget

// RedactOptions configures Redact and FindMatches.
type RedactOptions = pdfdoc.RedactOptions

// RedactReport summarizes a redaction and its verification checks.
type RedactReport = pdfdoc.RedactReport

// RedactWarningCode identifies a recoverable redaction warning category.
type RedactWarningCode = pdfdoc.RedactWarningCode

// Redact warning codes.
const (
	RedactWarningOutlinesDropped         = pdfdoc.RedactWarningOutlinesDropped
	RedactWarningShadingNeutralized      = pdfdoc.RedactWarningShadingNeutralized
	RedactWarningHiddenOCGStripped       = pdfdoc.RedactWarningHiddenOCGStripped
	RedactWarningUnsupportedImageRemoved = pdfdoc.RedactWarningUnsupportedImageRemoved
	RedactWarningImageReencoded          = pdfdoc.RedactWarningImageReencoded
	RedactWarningAnnotationRemoved       = pdfdoc.RedactWarningAnnotationRemoved
)

// RedactWarning is a structured warning produced during redaction.
type RedactWarning = pdfdoc.RedactWarning

// RedactionVerification reports the fail-closed post-redaction checks.
type RedactionVerification = pdfdoc.RedactionVerification

// RedactionMatch describes one preview match without mutating a document.
type RedactionMatch = pdfdoc.RedactionMatch

// OptionalContentPolicy controls hidden optional content handling.
type OptionalContentPolicy = pdfdoc.OptionalContentPolicy

// Optional content policies.
const (
	OptionalContentRefuse      = pdfdoc.OptionalContentRefuse
	OptionalContentStripHidden = pdfdoc.OptionalContentStripHidden
)

// Redaction errors.
var (
	ErrRedactInvalidTarget   = pdfdoc.ErrRedactInvalidTarget
	ErrRedactUnsupported     = pdfdoc.ErrRedactUnsupported
	ErrRedactEncrypted       = pdfdoc.ErrRedactEncrypted
	ErrRedactLimit           = pdfdoc.ErrRedactLimit
	ErrRedactVerification    = pdfdoc.ErrRedactVerification
	ErrRedactOptionalContent = pdfdoc.ErrRedactOptionalContent
)

// Redact removes targeted content and performs privacy-complete document
// sanitization, returning a fully rewritten PDF only after verification
// succeeds.
//
// Targets are one-based pages with either NFKC-normalized Term/Regex text
// targets over content-order extracted text, or Rect targets in unrotated
// page user space (points, origin bottom-left; page /Rotate and CropBox
// offsets are not applied). Text matches remove every overlapping glyph by
// rewriting Tj/TJ/'/" operators with TJ kerning compensation; region targets
// remove intersecting glyphs, neutralize painted paths with n, neutralize
// shadings whose clip may intersect, remove fully covered images and blank
// pixels of partially covered images (copy-on-write for shared resources and
// Form XObjects).
//
// The output is always fully rewritten with unreachable objects pruned;
// incremental updates are never produced. Metadata, XMP, annotations,
// attachments, JavaScript, AcroForm/XFA, thumbnails, the structure tree and
// outline entries matching text targets are removed (unless KeepAnnotations
// or KeepAttachments opts in). Hidden optional content is refused by default
// and can be stripped with OptionalContentStripHidden. Encrypted input,
// Type3/vertical/unsupported text intersecting targets, malformed structures,
// intersecting inline images and unsupported image codecs fail closed with
// typed errors. If verification fails, the returned bytes are nil and the
// error wraps ErrRedactVerification.
func Redact(input []byte, opts RedactOptions) ([]byte, *RedactReport, error) {
	return pdfdoc.Redact(input, opts)
}

// FindMatches previews text-level target matches without modifying the input.
// It returns term/regex matches spanning glyphs and one match per glyph
// intersecting a region target. Glyph indexes are zero-based indexes into the
// page's ExtractText glyph slice. Region matches report text glyphs only;
// vector, image and shading intersections are checked during Redact.
func FindMatches(input []byte, opts RedactOptions) ([]RedactionMatch, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("%w: empty input", ErrInvalidDocument)
	}
	doc, err := pdfdoc.Open(input, pdfdoc.OpenOptions{})
	if err != nil {
		if errors.Is(err, ErrEncrypted) || errors.Is(err, ErrWrongPassword) {
			return nil, fmt.Errorf("%w: %w", ErrRedactEncrypted, ErrEncrypted)
		}
		return nil, err
	}
	return doc.FindMatches(opts)
}
