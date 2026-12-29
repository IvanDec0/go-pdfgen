# Changelog

All notable changes to this project are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and this
project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [v0.4.0] - 2026-12-29

### Added

- Content-level verified PDF redaction via `pdfedit.Redact`,
  `pdfedit.FindMatches` and `RedactOptions`/`RedactTarget`/`RedactReport`/
  `RedactionVerification`/`RedactionMatch`/`RedactWarning`:
  - Term/Regex targets over NFKC-normalized content-order page text (compact
    pure-Go canonical/compatibility normalization tables) and region targets
    in unrotated page user space (`Rect`, matching `ExtractText` quads), with
    cross-operator multi-glyph matches and read-only match previews.
  - True glyph removal by rewriting `Tj`/`TJ`/`'`/`"` with TJ kerning
    compensation preserving surviving glyph positions; supports 2-byte Type0
    codes, multi-rune mappings, spacing/scaling/rise, `Tm`/`cm` matrices,
    invisible `Tr 3` text and whole-line removal; Type3/vertical/unsupported
    CMaps/unmapped text intersecting targets fail closed with
    `ErrRedactUnsupported`.
  - Vector path tracking (CTM, `q`/`Q`, `re`/curves, stroke width + miter
    expansion) neutralizing intersecting painted paths to `n`; clip-aware
    shading neutralization; inline image refusal (or opt-in removal); full
    image removal and partial pixel blanking for Flate/raw (Gray/RGB/CMYK/
    Indexed, predictors, ImageMask, SMask) and DCT JPEG (stdlib `image/jpeg`,
    default quality 85) with copy-on-write for shared resources and Form
    XObjects; Form recursion with form matrices and bounded depth; unsupported
    image codecs fail closed or can be conservatively removed.
  - Privacy-complete sanitization by reusing `ScrubMetadata` (Info, XMP,
    annotations, attachments, JS, AcroForm/XFA, thumbnails) plus structure
    tree drop and outline title filtering, full rewrite and unreachable object
    pruning (never incremental), sentinel raw-byte verification.
  - Optional content policy: hidden OCGs refused by default
    (`ErrRedactOptionalContent`) or stripped with
    `OptionalContentStripHidden` (visible groups preserved, unknown visibility
    fails closed); hidden OCG XObjects handled consistently.
  - Mandatory fail-closed post-serialization verification: reopens output,
    checks normalized extracted text and decoded content strings, region
    glyph/path/shading/image geometry and blanked pixels, sanitization and raw
    sentinels, page count and non-targeted page text/glyph geometry; returns
    nil bytes on any failure (`ErrRedactVerification`). Encrypted input is
    always refused (`ErrRedactEncrypted`); configurable pages/targets/glyphs/
    tokens/content bytes/form depth/image pixels/image bytes limits
    (`ErrRedactLimit`); invalid targets (`ErrRedactInvalidTarget`).
  - Tests for term/TJ/quotes/Type0/rotated/invisible text, paths/strokes/
    shading, images (full/partial/shared/DCT/SMask/predictor/unsupported),
    forms (matrix/shared copy-on-write), sanitization sentinels, outline
    filtering, OCG policies, fail-closed structures, limits and NFKC; public
    `ExampleRedact`, `FuzzRedact`, `BenchmarkRedactMultiPage`, and runnable
    `examples/redact`.
- New `pdfsign` package for PAdES B-B detached CMS signing and verification
  using only the standard library (`crypto/*`, `encoding/asn1`). `Sign`
  rewrites an input PDF with `/SigFlags 3`, an `/FT /Sig` field (with an
  optional visible `/Rect`/`/AP /N` appearance stream or hidden widget),
  reserved padded hex `/Contents` and `/ByteRange` covering the whole output
  except the `<...>` `/Contents` string, preserving pages, page content,
  annotations and existing AcroForm fields. It supports RSA PKCS#1 v1.5 and
  ECDSA with SHA-256 (default), SHA-384 and SHA-512, emits `contentType`,
  `messageDigest`, `signingCertificateV2` (ESSCertIDv2) and `signingTime`
  signed attributes, embeds the signer certificate and optional chain
  certificates, and refuses encrypted inputs, already-signed documents and
  invalid options/keys/certificates/pages/rectangles with typed errors.
  `Verify` works on arbitrary PDFs (including incremental `/Prev` revisions),
  discovers nested/inherited signature fields and widget annotations, validates
  ByteRange structure/coverage and the `/Contents` gap, verifies CMS digest and
  signature and required signed attributes, checks certificate validity at the
  signing time and chain trust against caller-provided `Roots`/`Intermediates`,
  and reports signer metadata, `SignatureValid`, `DigestValid`,
  `SignedAttributesValid`, `CertValidAtSigningTime`, `ChainTrusted`,
  `CoversWholeDocument`, `TrailingChanges` and structured warnings (including
  untrusted root, expired certificate, trailing changes, no verified timestamp
  and unchecked revocation). Malformed signatures yield per-signature reports
  instead of panics. Includes `FuzzParseCMS`/`FuzzVerify`, `BenchmarkSign`/
  `BenchmarkVerify`, `ExampleSign` and runnable `examples/sign`.
- `pdfedit` positioned text extraction with `Document.ExtractText` and
  `Document.ExtractPageText`. Results are `PageText` values containing
  content-ordered `Glyph`s (decoded Unicode, approximate page-user-space quad
  and `Bounds()`, effective size and advance width), concatenated plain
  `Text`, and structured `TextWarning`s. `TextOptions` supports page selection
  and explicit glyph, decoded-content-byte, token and Form XObject depth
  limits; limits return `pdfedit.ErrTextLimit`.
- Content-stream tokenizer and parser (`internal/pdfcontent`) preserving
  operator/operand byte spans for lossless operator-level rewriting, with
  arrays/dictionaries, string escapes, hex strings, comments, inline image
  skipping, bounded tokens/depth and edit application.
- Font/ToUnicode reader supporting simple Type1/TrueType fonts
  (Standard/WinAnsi/MacRoman encodings, Differences, Widths, descriptors and
  standard-14 metrics), Type0 Identity-H/CID fonts (`W`/`DW`, width ranges),
  ToUnicode CMaps (`codespacerange`, `bfchar`, `bfrange` array form, UTF-16BE
  surrogate pairs), nested Form XObjects and text state/text-showing operators
  (`TJ`, `'`, `"`, matrices, spacing, scaling, rise and leading). Type3 fonts,
  vertical writing and unsupported predefined CMaps emit typed warnings.
- Bounded decoded stream decoding (`pdfcore.DecodeStreamLimit` /
  `DecodeFiltersLimit`) with `ErrStreamLimit`.
- XMP metadata model: `pdfedit.XMPMetadata`/`XMPWarning` and
  `ParseXMP`/`Document.XMPMetadata` parse common `dc`, `pdf`, `xmp`/`xap`
  and `pdfaid` properties (including PDF/A part and conformance) while
  preserving raw XML and reporting malformed, oversized or bounded-limit
  input as structured warnings; `Document.XMP`/`SetXMP` keep their raw
  behavior.
- Document inspection via `pdfedit.Document.Inspect` returning
  `InspectionReport`: page count/version/encryption/permissions, all `/Info`
  entries, parsed XMP/PDF-A claim, unique fonts, annotation counts/types and
  per-page summaries, attachment names, JavaScript/OpenAction/`/AA` presence
  and locations, AcroForm field count, OutputIntents, structure tree/tagging,
  bookmarks, PageLabels summary, thumbnail pages, deterministic privacy
  `RiskFlag`s and recoverable warnings.
- Metadata scrubbing via `pdfedit.Document.ScrubMetadata` (`ScrubOptions`,
  `ScrubReport`, `ErrScrubIncomplete`): removes `/Info`, XMP, document
  JavaScript/OpenAction/`/AA`, form fields/widgets, annotations, embedded
  files and page thumbnails (with opt-in `KeepAnnotations`/`KeepAttachments`
  variants), prunes unreachable objects and verifies removal so deleted data
  does not remain in rewritten bytes; encrypted documents are supported while
  preserving encryption unless decrypted.
- Page labels via `pdfedit.Document.PageLabels`, `SetPageLabels` and
  `ClearPageLabels` (`PageLabelRange`, style constants,
  `ErrInvalidPageLabel`), reading flat `/Nums` and `/Kids` number trees and
  writing sorted flat `/Nums` with validation.
- Fuzz targets `FuzzParseXMP` and `FuzzPageLabels`, `BenchmarkInspect` and
  `BenchmarkScrubMetadata`, plus runnable `examples/inspect` and public
  `pdfedit` examples for inspection and page labels.
- Runnable `examples/extract` program and public `pdfedit` example.
- Catalog preservation across page operations (`ExtractPages`, `Merge`,
  `MergeWithRanges`, `NUp`, `RemovePages`, `ReorderPages`):
  - Outlines preserve nesting, titles, style entries, open/closed state and
    counts; explicit and named destinations are remapped and bookmarks whose
    target page disappears are dropped while surviving children are promoted.
  - `Names` trees preserve `/EmbeddedFiles` attachments (payload streams and
    metadata), `/Dests`, catalog `/Dests`, `/JavaScript` and arbitrary name
    trees. Merge deterministically renames colliding attachment names
    (`name (2).ext`, updating `/F`/`/UF`) and destination/JavaScript/name-tree
    keys (`name_2`, ...), with links and outline destinations following
    renames.
  - AcroForm fields on surviving widget pages are preserved with remapped
    page/widget references and filtered `/CO`; merge combines forms with
    unique field names (`field_2`, ...), first-wins `/DR`/attributes and
    drops XFA with a warning; n-up drops forms with a warning.
  - OutputIntents are preserved for single-document operations and n-up;
    merge keeps the first set, deduplicating identical sets silently and
    warning on differing ones.
  - PageLabels are remapped for extracted ranges, merge offsets, remove/
    reorder and n-up sheet mapping. Malformed source label trees drop with a
    warning.
  - `StructTreeRoot`/`MarkInfo` survive safe identity mappings and rotate/
    crop; subset/reordered extraction, removal, n-up and merge drop them with
    a warning instead of corrupting structure references.
  - Document-level `OpenAction`/`/AA` are remapped with dead GoTo actions
    dropped; merge preserves the first document's entries and warns for later
    documents.
  - Additive operation reporting API: `OperationReport`, `OperationWarning`
    and `OperationWarningCode`, `Document.OperationReport()`,
    `Document.ExtractPagesWithReport`, `Document.NUpWithReport`,
    `MergeWithReport`, `MergeWithRangesWithReport`, `MergeFilesWithReport`.
  - Cross-document object import now pre-maps page references, uses sorted
    dictionary traversal and prunes unreachable objects, keeping output bytes
    deterministic and avoiding cross-document reference collisions.
- Repair hardening for `WithRepair(true)`: bounded linear recovery from
  truncated files (mid-object, missing trailer/startxref/EOF), bad startxref
  values, missing/corrupt classic xref tables or xref streams, recovered
  object streams (including compressed catalog/page objects), incorrect
  stream `/Length` values located via `endstream`, and broken page-tree links
  (missing page nodes and missing page `/Contents` are pruned, tree counts
  recomputed). Structured `RepairReport` with `ObjectsRecovered`,
  `ObjectsSkipped`, `CompressedObjects`, `StreamLengthsFixed`,
  `PagesRecovered`, bounded `RepairWarning`s and `RepairWarningCode` values is
  exposed through `Document.RepairReport()`/`File.RepairReport()`. Zero
  recoverable pages return the typed `ErrRepairNoPages`; damaged encrypted
  files require a recoverable trailer `/ID` and otherwise return
  `ErrRepairEncrypted`, with normal `ErrEncrypted`/`ErrWrongPassword`
  semantics preserved. Recovery is bounded in scan bytes, object/page counts,
  object numbers, decoded object-stream bytes and parser/page-tree recursion
  depth, and the parser now enforces a nesting depth limit. Added seeded
  `FuzzRepair` target and `examples/catalog`/`examples/repair`.
- Public page operations now prune unreachable objects after remove/reorder
  and cross-document operations, and `Validate` counts nested page-tree leaves
  correctly.

## [v0.3.1] - 2026-12-23

### Fixed

- `PermissionsFromValue` now maps bit 16 to Copy and bit 10 (512) to
  Accessibility independently, matching the PDF standard security handler
  instead of treating accessibility as copy permission.
- Form filling now keeps `NeedAppearances` false when appearance streams are
  generated for text and combo fields, so viewers keep the styled appearances
  instead of regenerating plain ones; list boxes still request regeneration.
- Generated text-field appearance streams use a readable font size clamped to
  the field height instead of filling the whole box.
- Sticky-note text annotations now draw a proper note icon (folded corner and
  text lines) instead of clipping the annotation contents inside the small
  icon rectangle.

## [v0.3.0] - 2026-12-22

### Added

- New `pdfedit/` package for reading and editing existing PDF documents with
  the same pure-Go, standard-library-only promise:
  - `Open`, `OpenFile`, `OpenReader`, `New`, `Merge`, `MergeWithRanges`,
    `MergeFiles`, page selection parsing (`ParsePageSelection`,
    `ParseReorderOrder`, `ParseSplitRanges`).
  - Page operations: extract, merge, remove, reorder, rotate, crop and margin
    cropping.
  - N-up imposition and booklets (`NUp`), including page counts and standard
    paper sizes.
  - Text/image stamps, watermarks, page numbers and Bates numbering with
    anchors, opacity, rotation, repeat grids and `/Artifact` marking.
  - Annotations (text and link), annotation listing and flattening; form
    fields listing, filling, locking and flattening; bookmark tree read/write;
    embedded file attachments read/write; metadata, keywords, custom
    properties and XMP read/write; image XObject extraction; content stream
    reading; structural validation; reachable-object optimization/trim.
  - Document inspection helpers (`Info`, `Fonts`, `OutputIntents`,
    `StructureFigures`, `Tagged`, `Language`) used for PDF/A and PDF/UA
    readiness checks.
  - Standard security handler support for reading and writing: RC4-40,
    RC4-128, AES-128 and AES-256 (R5/R6), including user/owner passwords and
    permission flags. Encrypted documents can be rewritten while preserving
    their original encryption dictionary and passwords, or decrypted.
  - Full PDF syntax layer (`internal/pdfcore`): object parser/serializer,
    classic and stream cross-reference tables, object streams, incremental
    xref chains, Flate/LZW/ASCIIHex/ASCII85/RunLength filters with PNG/TIFF
    predictors, repair fallback for damaged xref data, and metadata/encryption
    handling.
- `pdfgen` now supports list-box AcroForm fields (`FormFieldListBox`) with the
  `Multi` flag, so list fields can be generated as well as read and filled.
- Comprehensive tests for the new reader/editor, including encrypted round
  trips and interop checks against PDFs produced by other tools.

## [v0.2.0] - 2026-12-21

### Changed

- The public package now lives in `pdfgen/`; the import path is
  `github.com/IvanDec0/go-pdfgen/pdfgen`. The repository root contains no Go
  files, only module metadata, documentation, CI and examples.

### Added

- MIT `LICENSE`, `CONTRIBUTING.md`, CI (gofmt/vet/race on Go 1.22 and
  stable), rewritten README and godoc package documentation.
- Runnable examples under `examples/` (`basic`, `report`, `complex`, `form`) and GoDoc
  examples in `pdfgen/example_test.go`.
- Text-state helpers: `SetCharSpacing`/`GetCharSpacing`,
  `SetWordSpacing`/`GetWordSpacing`, `SetTextRise`/`GetTextRise`,
  `SetHorzScaling`/`GetHorzScaling`, `SetTextRenderMode`/`GetTextRenderMode`
  and `TextRotated` for rendering rotated text around its baseline anchor.
  Character/word spacing, rise and horizontal scale are reflected in text
  measurement and wrapping.
- Custom metadata entries via `Metadata.Custom`,
  `SetCustomMetadata`/`GetCustomMetadata`.
- Catalog and viewer preferences: `SetPageLayout`, `SetPageMode` and
  `SetViewerPreferences` with `PageLayout`, `PageMode` and
  `ViewerPreferences` types and constants.
- Paginated tables via `Table(headers, rows, TableOptions)` with fixed or
  automatic column widths, per-column alignment, wrapping cells, header
  repetition, zebra rows, custom `TableStyle`, and automatic page breaks for
  rows (rows taller than a page split line by line).
- Annotations via `AddAnnotation` (and `AddNote`/`AddHighlight` shortcuts):
  sticky notes, FreeText with generated appearance streams, text markup
  (highlight, underline, strike-out, squiggly), stamps with generated
  appearance streams, embedded-file attachments and Square/Circle shapes.
  Supports author/subject/contents, icon names, colors, opacity, borders and
  open state.
- Document-level embedded file attachments via `AddAttachment` and
  `AttachFile`, written as Filespec/EmbeddedFile objects exposed through the
  sorted `/EmbeddedFiles` name tree with optional description and MIME type.
- Interactive AcroForm fields via `AddFormField`: text fields (single-line and
  multiline), checkboxes with custom export values, grouped radio buttons and
  dropdowns, with generated appearance streams, field flags (`ReadOnly`,
  `Required`), colors, fonts and a catalog `/AcroForm` dictionary.
- Standard PDF encryption via `WithEncryption`/`SetEncryption` with AES-128
  (V4/R4 AESV2) or RC4-128 (V2/R3), user/owner passwords, granular
  `Permissions` (print, copy, modify, annotate, forms, accessibility, assemble,
  high-quality print) and deterministic encrypted output when deterministic
  mode is enabled. All object strings and streams are encrypted; embedded files,
  annotations and form appearances are preserved under encryption.
- Code128 barcodes via `Code128` (`BarcodeOptions`): automatic A/B/C code set
  switching for compact numeric runs, checksum and stop symbols, vector bar
  rendering with explicit width or module width, optional centered
  human-readable text with configurable font/color, and ASCII validation.
- Gradient fills via `GradientRect`, `GradientRoundedRect`, `GradientCircle`,
  `GradientEllipse` and `GradientPolygon` using PDF axial (type 2) and radial
  (type 3) shadings with two or more color stops, stitching functions for
  multi-stop gradients, optional end-color extension and automatic shading
  resource deduplication.

## [v0.1.0]

- Initial standalone pure-Go PDF generation library extracted from FileForge:
  page geometry and units, core fonts, embedded subsetted TrueType UTF-8 fonts,
  cells and wrapped text, vector drawing, clipping, transparency, images,
  links, bookmarks, metadata, headers/footers, aliases and deterministic output.
