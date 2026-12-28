package pdfdoc

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Redaction errors. All failures are typed so callers can distinguish invalid
// input from unsupported structures, resource limits and verification
// failures. A failed Redact call never returns partially redacted bytes.
var (
	// ErrRedactInvalidTarget reports an invalid RedactTarget configuration.
	ErrRedactInvalidTarget = errors.New("pdfdoc: invalid redaction target")
	// ErrRedactUnsupported reports a structure that cannot be redacted safely.
	ErrRedactUnsupported = errors.New("pdfdoc: unsupported redaction structure")
	// ErrRedactEncrypted reports that encrypted input was refused.
	ErrRedactEncrypted = errors.New("pdfdoc: encrypted document cannot be redacted")
	// ErrRedactLimit reports that a configured redaction limit was exceeded.
	ErrRedactLimit = errors.New("pdfdoc: redaction limit exceeded")
	// ErrRedactVerification reports that post-redaction verification failed.
	ErrRedactVerification = errors.New("pdfdoc: redaction verification failed")
	// ErrRedactOptionalContent reports hidden or undetermined optional content.
	ErrRedactOptionalContent = errors.New("pdfdoc: optional content policy violation")
)

// OptionalContentPolicy controls how optional content groups (OCGs) are
// handled when redacting. The zero value refuses hidden optional content;
// OptionalContentStripHidden removes hidden optional content from the output
// while still failing closed when visibility cannot be determined.
type OptionalContentPolicy int

const (
	// OptionalContentRefuse refuses documents containing hidden optional
	// content marked content or hidden optional-content XObjects.
	OptionalContentRefuse OptionalContentPolicy = iota
	// OptionalContentStripHidden removes hidden marked content and hidden
	// optional-content XObjects. Unknown visibility still fails closed.
	OptionalContentStripHidden
)

// RedactTarget selects content to remove. Exactly one of Term, Regex or Rect
// must be set. Page is one-based. For Term and Regex, Page 0 selects every
// page; for Rect, Page is required.
//
// Rect is specified in unrotated default page user space in points (origin at
// the page origin, y up), matching the glyph quads returned by ExtractText.
// Page /Rotate and CropBox offsets are not applied to Rect coordinates.
type RedactTarget struct {
	// Page is the one-based page selector; 0 means all pages for text targets.
	Page int
	// Term matches literal text after NFKC normalization. Every occurrence on
	// the page's content-order text is matched, including multi-glyph matches.
	Term string
	// Regex matches a Go RE2 regular expression against the NFKC-normalized
	// content-order text of a page. Literal non-ASCII pattern runes are NFKC
	// normalized; escape sequences are left untouched.
	Regex string
	// Rect selects all content geometrically intersecting an axis-aligned
	// rectangle in unrotated page user space.
	Rect *Rect
}

// RedactOptions configures Redact. The zero value applies privacy-maximum
// document sanitization (all metadata, annotations, attachments, forms,
// scripts, thumbnails and the structure tree are removed) and fails closed on
// hidden optional content, unsupported intersecting structures and
// verification failures.
type RedactOptions struct {
	// Targets is the list of content targets to remove. At least one target is
	// required; use ScrubMetadata for sanitization without content targets.
	Targets []RedactTarget
	// RemoveUnsupportedImages removes a whole overlapping image when its codec
	// or color space cannot be blanked pixel-safely. The default is false,
	// which returns ErrRedactUnsupported for partially covered unsupported
	// images. Fully covered images are removed regardless of codec.
	RemoveUnsupportedImages bool
	// RemoveUnsupportedInlineImages removes an intersecting inline image
	// (BI...EI) instead of failing closed. The default is false.
	RemoveUnsupportedInlineImages bool
	// JPEGQuality sets the quality (1-100) used when blanking a DCTDecode image
	// requires re-encoding. Values <= 0 use 85.
	JPEGQuality int
	// OptionalContent selects the optional content policy. The zero value
	// refuses hidden optional content.
	OptionalContent OptionalContentPolicy
	// KeepAnnotations preserves non-widget annotations after stripping actions
	// and attachments, except annotations overlapping region targets or on
	// pages with text targets, which are removed. The default removes all.
	KeepAnnotations bool
	// KeepAttachments preserves the document embedded-file tree. The default
	// removes all attachments. Attachments are not searched for text targets.
	KeepAttachments bool

	// Limits. Values <= 0 use the defaults documented on each field.
	MaxPages        int // default 10000
	MaxTargets      int // default 10000
	MaxGlyphs       int // default 1000000 (total extracted glyphs scanned)
	MaxContentBytes int // default 16 MiB decoded content per page
	MaxTokens       int // default 1000000 content tokens per page
	MaxFormDepth    int // default 16 nested Form XObjects
	MaxImagePixels  int // default 50000000 pixels per image
	MaxImageBytes   int // default 64 MiB decoded image/mask bytes
}

// RedactWarningCode identifies a recoverable redaction warning category.
type RedactWarningCode string

const (
	// RedactWarningOutlinesDropped reports that the outline tree could not be
	// safely filtered and was dropped.
	RedactWarningOutlinesDropped RedactWarningCode = "outlines-dropped"
	// RedactWarningShadingNeutralized reports a shading neutralized for safety.
	RedactWarningShadingNeutralized RedactWarningCode = "shading-neutralized"
	// RedactWarningHiddenOCGStripped reports stripped hidden optional content.
	RedactWarningHiddenOCGStripped RedactWarningCode = "hidden-optional-content-stripped"
	// RedactWarningUnsupportedImageRemoved reports a whole image removed via
	// RemoveUnsupportedImages or RemoveUnsupportedInlineImages.
	RedactWarningUnsupportedImageRemoved RedactWarningCode = "unsupported-image-removed"
	// RedactWarningImageReencoded reports a DCT image re-encoded at reduced
	// precision after pixel blanking.
	RedactWarningImageReencoded RedactWarningCode = "image-reencoded"
	// RedactWarningAnnotationRemoved reports an annotation removed beyond the
	// default scrub (for example with KeepAnnotations when it intersects).
	RedactWarningAnnotationRemoved RedactWarningCode = "annotation-removed"
)

// RedactWarning is a structured warning produced during redaction.
type RedactWarning struct {
	Code    RedactWarningCode
	Page    int
	Message string
}

// RedactionVerification reports the fail-closed post-redaction checks.
type RedactionVerification struct {
	// Passed reports whether every verification check succeeded.
	Passed bool
	// TextTargetsAbsent reports that normalized extracted text and decoded
	// content no longer contain any Term/Regex target on targeted pages.
	TextTargetsAbsent bool
	// RegionTargetsClear reports that no glyph, painted path, shading, inline
	// image or non-blanked image intersects a region target.
	RegionTargetsClear bool
	// SanitizationVerified reports that metadata, XMP, annotations,
	// attachments, JavaScript, forms, thumbnails, structure tree and outline
	// target strings are absent from the reopened output and raw bytes.
	SanitizationVerified bool
	// PagesPreserved reports the page count is unchanged and the document is
	// readable.
	PagesPreserved bool
	// ContentReadable reports that text extraction succeeds after redaction.
	ContentReadable bool
	// UnchangedPages reports that pages without targets (and without stripped
	// hidden optional content) retain their extracted text.
	UnchangedPages bool
	// Issues lists verification failures in deterministic order.
	Issues []string
}

// RedactReport summarizes a successful redaction. On verification failure the
// report is returned with Verified false, Verification.Issues populated and no
// output bytes.
type RedactReport struct {
	Pages   int
	Targets int

	GlyphsRemoved        int
	TextOpsRewritten     int
	PathsNeutralized     int
	ShadingsNeutralized  int
	InlineImagesRemoved  int
	ImagesRemoved        int
	ImagesBlanked        int
	ImagesReencoded      int
	FormsRedacted        int
	HiddenLayersStripped int
	OutlinesRemoved      int

	// Document sanitization counts.
	RemovedInfoEntries   int
	RemovedXMP           bool
	RemovedAnnotations   int
	RemovedAttachments   int
	RemovedJavaScript    int
	RemovedFormFields    int
	RemovedThumbnails    int
	StructureTreeDropped bool
	PrunedObjects        int

	Warnings     []RedactWarning
	Verification RedactionVerification
	Verified     bool
}

// RedactionMatch describes one text-level preview match without mutating a
// document. StartGlyph and EndGlyph are zero-based half-open indexes into the
// page's ExtractText glyph slice. Text is the NFKC-normalized matched text.
type RedactionMatch struct {
	Page       int
	Target     int
	StartGlyph int
	EndGlyph   int
	Text       string
	Bounds     Rect
}

type redactTargetKind int

const (
	redactTargetTerm redactTargetKind = iota
	redactTargetRegex
	redactTargetRect
)

type compiledTarget struct {
	kind      redactTargetKind
	page      int
	termRaw   string
	termNorm  string
	regex     *regexp.Regexp
	regexText string
	rect      Rect
}

type redactConfig struct {
	opts              RedactOptions
	targets           []compiledTarget
	maxPages          int
	maxTargets        int
	maxGlyphs         int
	maxContentBytes   int
	maxTokens         int
	maxFormDepth      int
	maxImagePixels    int
	maxImageBytes     int
	jpegQuality       int
	optionalPolicy    OptionalContentPolicy
	removeUnsupImages bool
	removeUnsupInline bool
	hasTextTargets    bool
	hasRegionTargets  bool
	rectTargetsByPage map[int][]Rect
	textTargetsByPage map[int][]int // target indexes applying to page
	pagesWithTargets  map[int]bool
	textPages         map[int]bool
}

func defaultLimit(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func compileRedactOptions(opts RedactOptions) (*redactConfig, error) {
	cfg := &redactConfig{
		opts:              opts,
		maxPages:          defaultLimit(opts.MaxPages, 10000),
		maxTargets:        defaultLimit(opts.MaxTargets, 10000),
		maxGlyphs:         defaultLimit(opts.MaxGlyphs, 1_000_000),
		maxContentBytes:   defaultLimit(opts.MaxContentBytes, 16<<20),
		maxTokens:         defaultLimit(opts.MaxTokens, 1_000_000),
		maxFormDepth:      defaultLimit(opts.MaxFormDepth, 16),
		maxImagePixels:    defaultLimit(opts.MaxImagePixels, 50_000_000),
		maxImageBytes:     defaultLimit(opts.MaxImageBytes, 64<<20),
		jpegQuality:       opts.JPEGQuality,
		optionalPolicy:    opts.OptionalContent,
		removeUnsupImages: opts.RemoveUnsupportedImages,
		removeUnsupInline: opts.RemoveUnsupportedInlineImages,
		rectTargetsByPage: make(map[int][]Rect),
		textTargetsByPage: make(map[int][]int),
		pagesWithTargets:  make(map[int]bool),
		textPages:         make(map[int]bool),
	}
	if cfg.jpegQuality <= 0 {
		cfg.jpegQuality = 85
	}
	if cfg.jpegQuality > 100 {
		return nil, fmt.Errorf("%w: JPEGQuality %d is not in 1-100", ErrRedactInvalidTarget, cfg.jpegQuality)
	}
	if cfg.optionalPolicy != OptionalContentRefuse && cfg.optionalPolicy != OptionalContentStripHidden {
		return nil, fmt.Errorf("%w: unknown optional content policy %d", ErrRedactInvalidTarget, cfg.optionalPolicy)
	}
	if len(opts.Targets) == 0 {
		return nil, fmt.Errorf("%w: at least one target is required", ErrRedactInvalidTarget)
	}
	if len(opts.Targets) > cfg.maxTargets {
		return nil, fmt.Errorf("%w: %d targets exceed limit %d", ErrRedactLimit, len(opts.Targets), cfg.maxTargets)
	}
	for index, raw := range opts.Targets {
		target, err := compileTarget(index, raw, cfg)
		if err != nil {
			return nil, err
		}
		cfg.targets = append(cfg.targets, target)
		switch target.kind {
		case redactTargetTerm, redactTargetRegex:
			cfg.hasTextTargets = true
		case redactTargetRect:
			cfg.hasRegionTargets = true
		}
	}
	return cfg, nil
}

func compileTarget(index int, raw RedactTarget, cfg *redactConfig) (compiledTarget, error) {
	if raw.Page < 0 {
		return compiledTarget{}, fmt.Errorf("%w: target %d has invalid page %d", ErrRedactInvalidTarget, index, raw.Page)
	}
	count := 0
	if raw.Term != "" {
		count++
	}
	if raw.Regex != "" {
		count++
	}
	if raw.Rect != nil {
		count++
	}
	if count != 1 {
		return compiledTarget{}, fmt.Errorf("%w: target %d must set exactly one of Term, Regex or Rect", ErrRedactInvalidTarget, index)
	}
	if raw.Rect != nil {
		if raw.Page < 1 {
			return compiledTarget{}, fmt.Errorf("%w: target %d uses Rect with page %d; a one-based page is required", ErrRedactInvalidTarget, index, raw.Page)
		}
		rect, ok := normalizeRedactRect(*raw.Rect)
		if !ok {
			return compiledTarget{}, fmt.Errorf("%w: target %d has an invalid or empty rectangle", ErrRedactInvalidTarget, index)
		}
		return compiledTarget{kind: redactTargetRect, page: raw.Page, rect: rect}, nil
	}
	if raw.Term != "" {
		term := normalizeNFKC(raw.Term)
		if term == "" {
			return compiledTarget{}, fmt.Errorf("%w: target %d has an empty term after normalization", ErrRedactInvalidTarget, index)
		}
		return compiledTarget{kind: redactTargetTerm, page: raw.Page, termRaw: raw.Term, termNorm: term}, nil
	}
	if len(raw.Regex) > 4096 {
		return compiledTarget{}, fmt.Errorf("%w: target %d regex is too long", ErrRedactInvalidTarget, index)
	}
	pattern := normalizeRegexPattern(raw.Regex)
	if pattern == "" {
		return compiledTarget{}, fmt.Errorf("%w: target %d has an empty regex", ErrRedactInvalidTarget, index)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return compiledTarget{}, fmt.Errorf("%w: target %d regex: %v", ErrRedactInvalidTarget, index, err)
	}
	if re.MatchString("") {
		return compiledTarget{}, fmt.Errorf("%w: target %d regex matches empty text", ErrRedactInvalidTarget, index)
	}
	return compiledTarget{kind: redactTargetRegex, page: raw.Page, regex: re, regexText: pattern}, nil
}

func resolveTargetPages(cfg *redactConfig, pageCount int) error {
	for index, target := range cfg.targets {
		if target.page < 0 || (target.kind == redactTargetRect && (target.page < 1 || target.page > pageCount)) ||
			(target.kind != redactTargetRect && (target.page < 0 || target.page > pageCount)) {
			return fmt.Errorf("%w: target %d page %d out of range 1-%d", ErrRedactInvalidTarget, index, target.page, pageCount)
		}
	}
	// This is computed once after page validation.
	cfg.textTargetsByPage = make(map[int][]int)
	cfg.rectTargetsByPage = make(map[int][]Rect)
	cfg.pagesWithTargets = make(map[int]bool)
	cfg.textPages = make(map[int]bool)
	for index, target := range cfg.targets {
		if target.kind == redactTargetRect {
			cfg.rectTargetsByPage[target.page] = append(cfg.rectTargetsByPage[target.page], target.rect)
			cfg.pagesWithTargets[target.page] = true
			continue
		}
		pages := []int{target.page}
		if target.page == 0 {
			pages = make([]int, pageCount)
			for i := range pages {
				pages[i] = i + 1
			}
		}
		for _, page := range pages {
			cfg.textTargetsByPage[page] = append(cfg.textTargetsByPage[page], index)
			cfg.pagesWithTargets[page] = true
			cfg.textPages[page] = true
		}
	}
	return nil
}

// normalizeRegexPattern normalizes literal non-ASCII runes while leaving
// ASCII syntax and backslash escape sequences untouched.
func normalizeRegexPattern(pattern string) string {
	var b strings.Builder
	b.Grow(len(pattern))
	escaped := false
	for i := 0; i < len(pattern); {
		r, size := utf8.DecodeRuneInString(pattern[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteByte(pattern[i])
			i++
			continue
		}
		if escaped {
			b.WriteString(pattern[i : i+size])
			escaped = false
			i += size
			continue
		}
		if r == '\\' {
			b.WriteByte('\\')
			escaped = true
			i += size
			continue
		}
		if r < utf8.RuneSelf {
			b.WriteRune(r)
		} else {
			b.WriteString(normalizeNFKC(string(r)))
		}
		i += size
	}
	return b.String()
}
