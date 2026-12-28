# go-pdfgen

[![CI](https://github.com/IvanDec0/go-pdfgen/actions/workflows/ci.yml/badge.svg)](https://github.com/IvanDec0/go-pdfgen/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/IvanDec0/go-pdfgen/pdfgen.svg)](https://pkg.go.dev/github.com/IvanDec0/go-pdfgen/pdfgen)
[![License: MIT](https://img.shields.io/badge/license-MIT-green.svg)](LICENSE)

A pure-Go PDF 1.7 document generation and editing library with zero
dependencies outside the Go standard library. The `pdfgen` package is an
immediate-mode canvas: create pages, draw text, shapes, images, tables,
gradients and barcodes, add interactive forms, annotations and attachments,
optionally encrypt the result, and write the PDF to bytes, a writer or a file.
The `pdfedit` package opens existing PDFs and edits them: page operations,
merge/split, n-up/booklets, stamps and watermarks, annotations, forms,
bookmarks, attachments, metadata/XMP, encryption, image extraction, positioned
text extraction, document inspection, metadata scrubbing, content-level
redaction, page labels, catalog preservation reports and bounded repair of
damaged files. The `pdfsign` package
signs and verifies PDFs with PAdES B-B detached CMS signatures using RSA or
ECDSA keys and only the Go standard library.

## Install

```sh
go get github.com/IvanDec0/go-pdfgen/pdfgen
```

Requires Go 1.22 or newer. No CGo, no external modules.

## Quick start

```go
package main

import (
	"log"

	pdfgen "github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	doc, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitMillimeter),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithMargins(15, 15, 15),
		pdfgen.WithAutoPageBreak(true, 18),
	)
	if err != nil {
		log.Fatal(err)
	}
	doc.SetTitle("Quarterly report")
	if err := doc.SetFont("Helvetica", "B", 18); err != nil {
		log.Fatal(err)
	}
	if err := doc.AddPage(); err != nil {
		log.Fatal(err)
	}
	doc.Text(15, 30, "Quarterly report")
	if err := doc.SetFont("Helvetica", "", 11); err != nil {
		log.Fatal(err)
	}
	doc.MultiCell(180, 6, "Generated with go-pdfgen.", pdfgen.MultiCellOptions{Align: pdfgen.AlignLeft})
	if err := doc.Table(
		[]string{"Region", "Revenue"},
		[][]string{{"North", "$1.2M"}, {"South", "$850k"}},
		pdfgen.TableOptions{RepeatHeader: true},
	); err != nil {
		log.Fatal(err)
	}
	if err := doc.OutputFileAndClose("report.pdf"); err != nil {
		log.Fatal(err)
	}
}
```

`Bytes()` returns the finalized PDF as a `[]byte`, `Output(io.Writer)` writes
to any writer, and `OutputFileAndClose(path)`/`SaveFile(path)` write a file.
Calling `Bytes()` more than once returns the same cached bytes. After
finalization, mutating operations record `ErrClosed`. Errors are typed and
sticky: the first error is stored on the document (`doc.Err()`) and returned by
subsequent error-returning calls.

## Building blocks

- **Pages and geometry** — standard formats (A1–A6, Letter, Legal, Tabloid),
  custom sizes, portrait/landscape, millimetres/centimetres/inches/points,
  per-page format overrides (`AddPageFormat`), margins, cursor helpers, page
  size/page count/page number accessors, rotation and page boxes.
- **Text** — core PDF fonts (Helvetica, Times, Courier, Symbol,
  ZapfDingbats; regular/bold/italic/bold-italic), embedded TrueType UTF-8
  fonts with subsetting and TTC support, cells and wrapped `MultiCell`, text
  state controls (character/word spacing, rise, horizontal scaling, render
  mode), rotated text, `GetStringWidth`, font metrics and glyph coverage.
- **Graphics** — lines, rectangles, rounded rectangles, circles, ellipses,
  polygons, incremental paths, clipping regions and alpha/blend modes.
- **Gradients** — linear (axial) and radial shadings with multiple color
  stops, painted into rectangles, rounded rectangles, circles, ellipses and
  polygons.
- **Images** — JPEG/PNG/GIF and Go `image.Image` registration, DPI metadata,
  aspect-preserving placement, flow mode, PNG/Go alpha soft masks and content
  deduplication.
- **Tables** — paginated data tables with header repetition, wrapping cells,
  per-column width/alignment, zebra rows, borders, fills, padding, minimum row
  heights and row splitting across pages.
- **Barcodes** — Code128 with automatic A/B/C code-set switching, checksum,
  vector bars, explicit width or module width and optional human-readable text.
- **Annotations** — sticky notes, FreeText (with generated appearance),
  highlight/underline/strike-out/squiggly markup, stamps (with generated
  appearance), file attachments and Square/Circle annotations.
- **Forms** — AcroForm text fields (single-line and multiline), checkboxes,
  radio groups and dropdowns with generated appearance streams and field flags.
- **Attachments** — document-level embedded files exposed through the
  `/EmbeddedFiles` name tree with description and MIME type.
- **Encryption** — standard security handler with AES-128 (V4/R4 AESV2) or
  RC4-128 (V2/R3), user/owner passwords and granular permissions.
- **Navigation and metadata** — URL and internal page links, nested
  bookmarks/outlines, title/author/subject/keywords/creator/producer/dates,
  language, custom metadata entries, page layout/page mode and viewer
  preferences.
- **Layout helpers** — header/footer callbacks with state save/restore, page
  count aliases (`AliasNbPages`), arbitrary text aliases and deterministic
  output.

## Recipes

### Tables

```go
style := pdfgen.DefaultTableStyle()
style.FontSize = 9
style.HeaderFontSize = 9
style.Zebra = true
style.Padding = 1.5

err := doc.Table(
	[]string{"Product", "Description", "Units", "Revenue"},
	rows,
	pdfgen.TableOptions{
		Columns: []pdfgen.TableColumn{
			{Width: 40, Align: pdfgen.AlignLeft},
			{Align: pdfgen.AlignLeft},
			{Width: 22, Align: pdfgen.AlignRight},
			{Width: 30, Align: pdfgen.AlignRight},
		},
		Style:        &style,
		RepeatHeader: true,
	},
)
```

Columns with zero width share remaining width evenly. Rows move to the next
page when they do not fit and split line by line when taller than a page. The
cursor ends at the left margin below the table.

### Text state and rotation

```go
doc.SetCharSpacing(0.2)
doc.SetWordSpacing(0.5)
doc.SetTextRise(1)
doc.SetHorzScaling(110)
doc.SetTextRenderMode(pdfgen.TextRenderFillStroke)
doc.Text(20, 40, "Styled text")
doc.SetCharSpacing(0)
doc.SetWordSpacing(0)
doc.SetTextRise(0)
doc.SetHorzScaling(100)
doc.SetTextRenderMode(pdfgen.TextRenderFill)
doc.TextRotated(20, 80, 45, "Rotated label")
```

### Embedded TrueType UTF-8 fonts

```go
fontData, err := os.ReadFile("NotoSans-Regular.ttf")
if err != nil {
	return err
}
if err := doc.AddUTF8FontFromBytes("Noto", "", fontData); err != nil {
	return err
}
if err := doc.SetFont("Noto", "", 12); err != nil {
	return err
}
doc.Text(20, 40, "Café — 日本語 ñandú")
```

Fonts are subset at output time to the glyphs actually measured and drawn,
with digits retained for page-count aliases. `AddUTF8FontFile` and
`AddUTF8FontReader` register from paths and readers; TTC collections use the
first face. `HasGlyph` supports fallback chains.

### Gradients

```go
err := doc.GradientRect(15, 15, 180, 28, pdfgen.Gradient{
	Kind: pdfgen.GradientLinear,
	X1:   15, Y1: 15, X2: 195, Y2: 15,
	Stops: []pdfgen.GradientStop{
		{Offset: 0, Color: pdfgen.RGB(20, 60, 110)},
		{Offset: 0.5, Color: pdfgen.RGB(40, 130, 160)},
		{Offset: 1, Color: pdfgen.RGB(70, 190, 150)},
	},
	Extend: true,
})
```

Radial gradients use `Kind: pdfgen.GradientRadial` with center `(X1, Y1)`
radius `R1` to center `(X2, Y2)` radius `R2`. `GradientRoundedRect`,
`GradientCircle`, `GradientEllipse` and `GradientPolygon` paint the same
shadings into other shapes. Stops must start at 0, end at 1 and increase
strictly; identical shadings share one resource.

### Code128 barcodes

```go
err := doc.Code128(15, 60, "ORDER-2026-0042", pdfgen.BarcodeOptions{
	Width:      60,
	Height:     15,
	ShowText:   true,
	FontFamily: "Helvetica",
	FontSize:   9,
	Color:      pdfgen.Black,
})
```

`Width` sets the overall symbol width; when zero, `ModuleWidth` (default about
0.33 mm) sets the narrow bar width. Data must be ASCII. Quiet zones are not
added automatically—leave about ten modules of clear space around the symbol.

### Annotations

```go
err := doc.AddAnnotation(pdfgen.Annotation{
	Type:     pdfgen.AnnotationText,
	X:        20, Y: 30, Width: 8, Height: 8,
	Contents: "Please review this section",
	Title:    "Reviewer",
	Icon:     "Comment",
	Open:     true,
})
_ = doc.AddAnnotation(pdfgen.Annotation{
	Type:     pdfgen.AnnotationHighlight,
	X:        20, Y: 45, Width: 80, Height: 6,
	Contents: "Highlighted text",
	Opacity:  0.5,
})
_ = doc.AddNote(195, 25, "Shortcut for sticky notes")
_ = doc.AddHighlight(20, 60, 60, 5, "Shortcut for highlights")
```

Supported types: `AnnotationText`, `AnnotationFreeText` (generated
appearance), `AnnotationHighlight`, `AnnotationUnderline`, `AnnotationStrikeOut`,
`AnnotationSquiggly`, `AnnotationStamp` (generated appearance),
`AnnotationFileAttachment` (`FileName`/`FileData`), `AnnotationSquare` and
`AnnotationCircle`. Use `Title`, `Subject`, `Icon`, `Color`, `InteriorColor`,
`Opacity`, `BorderWidth`, `Open` and `FontSize` to control them.

### Interactive forms

```go
_ = doc.AddFormField(pdfgen.FormField{
	Name: "full_name", Type: pdfgen.FormFieldText,
	X: 15, Y: 40, Width: 120, Height: 10, Required: true,
})
_ = doc.AddFormField(pdfgen.FormField{
	Name: "comments", Type: pdfgen.FormFieldText,
	X: 15, Y: 58, Width: 170, Height: 22, Multiline: true,
})
plan := pdfgen.FormField{Name: "plan", Type: pdfgen.FormFieldRadio, X: 15, Y: 87, Width: 5, Height: 5, Option: "Basic"}
_ = doc.AddFormField(plan)
plan.X, plan.Option, plan.Checked = 30, "Pro", true
_ = doc.AddFormField(plan)
_ = doc.AddFormField(pdfgen.FormField{
	Name: "country", Type: pdfgen.FormFieldDropdown,
	X: 95, Y: 87, Width: 60, Height: 10,
	Options: []string{"Argentina", "Uruguay", "Chile"}, Value: "Argentina",
})
_ = doc.AddFormField(pdfgen.FormField{
	Name: "terms", Type: pdfgen.FormFieldCheckbox,
	X: 15, Y: 107, Width: 6, Height: 6, Required: true,
})
```

Radio buttons with the same `Name` form one group; each needs a unique
`Option` and at most one can be `Checked`. Checkboxes use `Option` as the
export state (default `"Yes"`). Dropdowns require `Options` and an optional
`Value` matching one of them. Appearance streams and the catalog `/AcroForm`
dictionary are generated automatically.

### Embedded attachments

```go
err := doc.AddAttachment(pdfgen.Attachment{
	Name:        "report.csv",
	Description: "Raw report data",
	MIMEType:    "text/csv",
	Data:        csvBytes,
})
// Convenience for a named file:
_ = doc.AttachFile("notes.txt", []byte("Generated by go-pdfgen.\n"))
```

Attachments are written as Filespec/EmbeddedFile objects in a sorted
`/EmbeddedFiles` name tree. Names must be unique and non-empty.

### Encryption and permissions

```go
permissions := pdfgen.Permissions{
	Print: true, Copy: true, Accessibility: true,
}
doc, err := pdfgen.New(
	pdfgen.WithEncryption(pdfgen.EncryptionOptions{
		UserPassword:  "reader",
		OwnerPassword: "owner",
		Algorithm:     pdfgen.EncryptionAES128,
		Permissions:   &permissions,
	}),
)
```

Algorithms: `EncryptionAES128` (default, V4/R4 AESV2) and `EncryptionRC4_128`
(V2/R3, for legacy viewers). A nil `Permissions` pointer allows everything;
`DefaultPermissions()` returns all-allowed and the zero value denies all. If
`OwnerPassword` is empty the user password is used as owner password.
`SetEncryption` configures encryption after construction. Every string and
stream is encrypted; embedded files, annotations and form appearances work
under encryption.

### Images

```go
if err := doc.RegisterImageBytes("chart", pngBytes, pdfgen.ImageOptions{
	ImageType: pdfgen.ImageTypePNG,
	ReadDPI:   true,
}); err != nil {
	return err
}
if err := doc.ImageOptions("chart", 20, 60, 100, 0, false, pdfgen.ImageOptions{}); err != nil {
	return err
}
```

`Image(name, x, y, w, h, flow, opts...)` is a convenience wrapper around
`ImageOptions`. A zero width/height places the image at 96 DPI; a zero width
or height preserves the aspect ratio; `-1` uses the embedded DPI; a negative
dimension other than `-1` treats its absolute value as the desired DPI.
`flow=true` draws at the cursor and advances by the height, breaking pages as
needed. `AllowNegativePosition` keeps negative `x` for clipped/cover layouts.

### Shapes, clipping, transparency and gradients

```go
doc.SetFillColor(pdfgen.RGB(230, 240, 250))
doc.SetDrawColor(pdfgen.RGB(20, 40, 80))
doc.SetLineWidth(0.5)
doc.SetLineCap(pdfgen.LineCapRound)
doc.SetLineJoin(pdfgen.LineJoinBevel)
doc.SetDashPattern([]float64{2, 1}, 0)

doc.Rect(20, 20, 40, 20, pdfgen.PaintFillStroke)
doc.RoundedRect(70, 20, 40, 20, 3, "", pdfgen.PaintFill)
doc.Circle(30, 60, 10, pdfgen.PaintStroke)
doc.Ellipse(70, 60, 15, 8, 30, pdfgen.PaintFill)
doc.Polygon([]pdfgen.Point{{X: 20, Y: 80}, {X: 40, Y: 90}, {X: 30, Y: 100}}, pdfgen.PaintFillStroke)

doc.SetAlpha(0.5, 0.25, pdfgen.BlendMultiply)
doc.ClipRect(80, 60, 30, 20, false)
doc.Text(82, 72, "clipped text")
doc.ClipEnd()
```

Every clipping region opened with `ClipRect`, `ClipRoundedRect`, `ClipCircle`,
`ClipEllipse` or `ClipPolygon` must be closed with `ClipEnd` before adding
pages or finalizing; an unbalanced clip records `ErrInvalidState`.

### Links, bookmarks, page boxes and catalog options

```go
doc.LinkString(20, 30, 100, 8, "https://example.com")
doc.LinkPage(20, 40, 100, 8, 2, 0)
doc.AddBookmark(0, "Introduction", 1, 0)
doc.AddBookmark(1, "Details", 2, 10)
doc.SetPageBox("crop", 10, 10, 100, 150)
doc.SetPageRotation(90)
doc.SetLanguage("es-AR")
_ = doc.SetPageLayout(pdfgen.PageLayoutTwoColumnLeft)
_ = doc.SetPageMode(pdfgen.PageModeFullScreen)
doc.SetViewerPreferences(pdfgen.ViewerPreferences{
	HideToolbar: true, FitWindow: true, DisplayDocTitle: true,
})
doc.SetCustomMetadata("Department", "Engineering")
```

`AddBookmark(level, title, page, top)` builds nested outlines by level.
`SetPageBox` supports `trim`, `crop`, `bleed` and `art` (optionally suffixed
with `box`) and applies to the current and following pages. `SetCropBox` is a
convenience wrapper. `PageLayout`, `PageMode` and `ViewerPreferences` control
the generated catalog entries. Custom metadata keys are written as extra info
dictionary text strings.

### Headers, footers and aliases

```go
doc.AliasNbPages("{nb}")
doc.SetHeaderFuncMode(func() {
	_ = doc.SetFont("Helvetica", "", 9)
	doc.SetXY(15, 5)
	doc.CellFormat(0, 6, "Header", pdfgen.CellOptions{Align: pdfgen.AlignCenter})
}, true)
doc.SetFooterFunc(func() {
	_ = doc.SetFont("Helvetica", "", 9)
	doc.SetXY(15, -10)
	doc.Cell(0, 6, fmt.Sprintf("Page %d of {nb}", doc.PageNo()))
})
```

Headers run on each new page, footers on page changes and at finalization.
Their drawing state is saved and restored. With `homeMode=true`, the cursor
returns to the left/top margin after the header.

### Deterministic output

```go
doc, err := pdfgen.New(
	pdfgen.WithPageFormat(pdfgen.PageA4),
	pdfgen.WithDeterministicOutput(true),
)
```

With deterministic output enabled and no explicit dates, creation and
modification timestamps are fixed so repeated generation of the same content
produces byte-identical PDFs. When deterministic mode is combined with
encryption, the trailer file ID and AES IVs are also derived deterministically.

## Options

`New` accepts functional options applied over `DefaultConfig()` (A4 portrait,
millimetres, 10 mm left/top/right margins, auto page break at 20 mm, Flate
compression enabled):

- `WithUnit(Unit)` — `UnitPoint`, `UnitMillimeter` (default), `UnitCentimeter`,
  `UnitInch`.
- `WithOrientation(Orientation)` — `Portrait` (default), `Landscape`.
- `WithPageFormat(PageFormat)` — `PageA1`, `PageA2`, `PageA3`, `PageA4`
  (default), `PageA5`, `PageA6`, `PageLetter`, `PageLegal`, `PageTabloid`.
- `WithCustomSize(width, height)` — custom portrait size in the document unit.
- `WithMargins(left, top, right)` — margins in document units.
- `WithAutoPageBreak(enabled, bottomMargin)` — auto break toggle and bottom
  margin.
- `WithCompression(enabled)` — Flate compression toggle.
- `WithMetadata(Metadata)` — initial info dictionary and document language.
- `WithDeterministicOutput(enabled)` — fixed timestamps for reproducible bytes.
- `WithEncryption(EncryptionOptions)` — standard PDF encryption.

Enums and types are re-exported: `Color`/`RGB`/`Black`/`White`, `Align`,
`Border`, `LineBreak`, `PaintStyle`, `LineCap`, `LineJoin`, `BlendMode`,
`ImageType`, `ImageOptions`, `CellOptions`, `MultiCellOptions`, `TableColumn`,
`TableStyle`/`TableOptions`/`DefaultTableStyle`, `BarcodeOptions`,
`Gradient`/`GradientStop`/`GradientKind`, `Annotation`/`AnnotationType`,
`Attachment`, `FormField`/`FormFieldType`, `EncryptionOptions`/
`EncryptionAlgorithm`/`Permissions`/`DefaultPermissions`, `PageLayout`,
`PageMode`, `ViewerPreferences`, `TextRenderMode`, `FontDescriptor`, `Metadata`,
`Margins`, `Size`, `Point`, `Config`.

## Lifecycle, concurrency and determinism

- A `Document` is mutable and **not safe for concurrent use**; create one per
  goroutine. Independent documents can be generated concurrently.
- Output is lazy: pages, fonts, images, annotations, forms, attachments and
  resources are serialized when `Bytes`, `Output`, `OutputFileAndClose` or
  `SaveFile` is called.
- `Err()` returns the first sticky error. Validation failures record typed
  errors wrapping sentinels such as `ErrInvalidOption`, `ErrInvalidState`,
  `ErrInvalidPage`, `ErrInvalidFont`, `ErrFontNotFound`, `ErrInvalidImage`,
  `ErrUnsupportedImage`, `ErrClosed` and `ErrOutput`.
- `WithDeterministicOutput(true)` fixes timestamps and resource ordering for
  byte-identical output. Fonts, images and shadings are written in
  deterministic registration order and resources use sorted keys.

## Architecture

The public package lives in `pdfgen/`; there are no Go files at the repository
root. Dependencies flow inward:

```
core <- pdfobj, font, image, security, barcode <- engine <- pdfgen
```

- `pdfgen/` — thin public facade of type aliases, constants, constructors and
  options (`Document` aliases the engine type).
- `pdfsign/` — public PAdES B-B signing and verification API backed by
  `internal/pdfsign/` (DER/CMS codec, ByteRange handling and field discovery),
  using `internal/pdfcore`/`internal/pdfdoc` and only standard-library crypto.
- `internal/core/` — pure domain model: units, formats, colors, options,
  metadata, table/annotation/form/gradient/barcode/encryption types and typed
  errors.
- `internal/pdfobj/` — PDF object writer: indirect objects, dictionaries and
  streams, Flate compression, classic xref table, trailer, name/string/hex/
  UTF-16 formatting, string/stream encryption hooks.
- `internal/font/` — core font metrics/WinAnsi encoding and TrueType parsing
  (head, hhea, maxp, hmtx, cmap 4/12, name, OS/2, post, loca, glyf) with
  subsetting preserving glyph IDs.
- `internal/image/` — JPEG/PNG/GIF/Go image normalization to PDF image
  XObjects, soft masks and DPI parsing.
- `internal/security/` — PDF standard security handler: key derivation,
  owner/user entries, RC4-128 and AES-128 object encryption, permissions.
- `internal/barcode/` — Code128 symbol encoding and module patterns.
- `internal/engine/` — document orchestration: pages, graphics state, fonts,
  text, tables, images, shapes, gradients, annotations, forms, attachments,
  barcodes, encryption and final serialization.

## Editing existing PDFs

```go
package main

import (
	"log"

	pdfedit "github.com/IvanDec0/go-pdfgen/pdfedit"
)

func main() {
	doc, err := pdfedit.OpenFile("input.pdf")
	if err != nil {
		log.Fatal(err)
	}
	// Keep pages 1-3 and 5, rotate page 1 and add page numbers.
	extracted, err := doc.ExtractPages([]int{1, 2, 3, 5})
	if err != nil {
		log.Fatal(err)
	}
	if err := extracted.RotatePages([]int{1}, 90); err != nil {
		log.Fatal(err)
	}
	if _, err := extracted.Stamp(pdfedit.StampOptions{
		Mode:       pdfedit.StampModePageNumbers,
		Anchor:     "bc",
		TextFormat: "Page %p of %P",
		FontSize:   10,
		Opacity:    1,
		OnTop:      true,
	}, 0); err != nil {
		log.Fatal(err)
	}
	if err := extracted.Save("output.pdf", pdfedit.SaveOptions{}); err != nil {
		log.Fatal(err)
	}
}
```

`pdfedit` supports merge and page ranges, split/extract, remove/reorder,
rotate, crop, n-up/booklet imposition, stamps/watermarks/page numbers/Bates,
annotations and flattening, AcroForm listing/filling/locking/flattening,
bookmarks, attachments, metadata/XMP, image extraction, positioned text
extraction, document inspection, metadata scrubbing, page labels, validation,
optimization and RC4/AES encryption and decryption. Passwords are supplied
with `pdfedit.WithPassword`; damaged files can be recovered with
`pdfedit.WithRepair(true)` and inspected with `Document.RepairReport()`. Page
operations preserve and remap the supported catalog structures and expose
what was kept, renamed or dropped through `OperationReport`.

### Positioned text extraction

```go
pages, err := doc.ExtractText(pdfedit.TextOptions{Pages: []int{1, 2}})
if err != nil {
	log.Fatal(err)
}
for _, page := range pages {
	fmt.Printf("page %d: %q (%d glyphs)\n", page.Page, page.Text, len(page.Glyphs))
	for _, warning := range page.Warnings {
		log.Printf("page %d warning %s: %s", warning.Page, warning.Code, warning.Message)
	}
	if len(page.Glyphs) > 0 {
		fmt.Println(page.Glyphs[0].Bounds()) // page user space, points
	}
}
```

`ExtractText` returns glyphs in content order, including text from Form
XObjects at the point where `Do` is executed. Each `Glyph` carries decoded
Unicode `Text`, an approximate bounding `Quad` in page user space (points,
origin bottom-left, ordered bottom-left/bottom-right/top-right/top-left;
page `/Rotate` is not applied), `Width`, and effective `Size`; `Bounds()`
returns the axis-aligned rectangle. `PageText.Text` is the content-order
concatenation of glyph text with no implicit spaces or line breaks.
`ExtractPageText(page, opts)` extracts one page.

The extractor reads simple Type1/TrueType fonts (Standard, WinAnsi and
MacRoman encodings, `/Differences`, `/Widths`, descriptors and standard-14
metrics) and Type0/CID fonts with Identity-H, `/W`/`/DW` widths and parsed
`/ToUnicode` CMaps (`codespacerange`, `bfchar`, `bfrange` including array form
and UTF-16BE surrogate pairs). Missing Type0 ToUnicode falls back to decoding
Identity-H codes as UTF-16BE with a warning; Type3 fonts, vertical writing and
unsupported predefined CMaps are skipped with structured `TextWarning`s.
`TextOptions` can select pages and bound glyphs, decoded content bytes,
content-stream tokens and Form XObject depth; limits fail with
`pdfedit.ErrTextLimit`.

### Document inspection, XMP and scrubbing

```go
doc, err := pdfedit.Open(data)
if err != nil {
	log.Fatal(err)
}
report, err := doc.Inspect()
if err != nil {
	log.Fatal(err)
}
fmt.Println(report.PageCount, report.Version, report.Encrypted)
fmt.Println(report.XMP.Title, report.XMP.Creator, report.XMP.PDFAPart, report.XMP.PDFAConformance)
for _, entry := range report.Info {
	fmt.Printf("%s=%s\n", entry.Key, entry.Value)
}
fmt.Println(report.Fonts, report.AnnotationTypes, report.AttachmentNames)
fmt.Println(report.HasJavaScript, report.HasOpenAction, report.HasAdditionalActions)
fmt.Println(report.HasPageLabels, report.PageLabels, report.RiskFlags, report.Warnings)

scrub, err := doc.ScrubMetadata(pdfedit.ScrubOptions{})
if err != nil {
	log.Fatal(err)
}
fmt.Println(scrub.RemovedInfoEntries, scrub.RemovedXMP, scrub.RemovedAnnotations,
	scrub.RemovedAttachments, scrub.RemovedFormFields, scrub.PrunedObjects)
clean, err := doc.Bytes(pdfedit.SaveOptions{})
```

`Inspect` is read-only and returns deterministic, sorted slices: all `/Info`
entries, the parsed XMP subset with raw XML and structured warnings, PDF/A
claim (`pdfaid:part`/`pdfaid:conformance`), unique fonts (base font, subtype,
embedded), annotation counts/types and per-page summaries, attachment names,
JavaScript/OpenAction/`/AA` presence and locations, AcroForm field count,
OutputIntents, structure tree/tagging/language, bookmark count, PageLabels
summary, page thumbnail numbers, privacy `RiskFlag`s and recoverable
warnings. Malformed sections degrade to warnings instead of panicking. XMP
parsing is bounded to 1 MiB, 50,000 XML elements and nesting depth 64;
DTD/entity declarations are never expanded, and malformed or oversized
packets keep raw bytes (up to the cap) plus `XMPWarning` values. `ParseXMP`
parses a standalone packet.

`ScrubMetadata` defaults to a privacy-maximum policy: its zero-value
`ScrubOptions` removes the trailer `/Info` dictionary, catalog `/Metadata`
(XMP), document JavaScript (catalog, pages, annotations, form fields),
`/OpenAction` and `/AA` entries, catalog `/AcroForm` with all fields and
widgets, every page annotation and its appearance, `/Names/EmbeddedFiles`
(and associated file arrays), and page `/Thumb` streams. It then prunes
unreachable objects and verifies the removal, so deleted strings and streams
do not survive in serialized output. Page content streams and page count are
unchanged, and PageLabels/outlines/OutputIntents are preserved.
`ScrubOptions{KeepAnnotations: true}` retains non-widget annotations after
stripping their JavaScript/`/AA` actions; `KeepAttachments: true` retains the
document embedded-file tree. Form fields are always removed. Encrypted
documents opened with the correct password are supported: output keeps the
original encryption unless `Document.Decrypt` or `SaveOptions.Decrypt` is
used. `ScrubReport` reports counts and removed names, and
`pdfedit.ErrScrubIncomplete` is returned if verification fails.

### Content-level redaction

```go
rect := pdfedit.Rect{X1: 40, Y1: 300, X2: 550, Y2: 360} // page user space, points
opts := pdfedit.RedactOptions{
	Targets: []pdfedit.RedactTarget{
		{Page: 1, Term: "SSN 123-45-6789"},
		{Page: 0, Regex: `SECRET-\d+`},
		{Page: 2, Rect: &rect},
	},
	OptionalContent: pdfedit.OptionalContentStripHidden,
}
matches, err := pdfedit.FindMatches(data, opts) // preview without mutating
if err != nil {
	log.Fatal(err)
}
fmt.Println(len(matches))
out, report, err := pdfedit.Redact(data, opts)
if err != nil {
	log.Fatal(err) // nil output; verification/detection failed closed
}
fmt.Println(report.Verified, report.GlyphsRemoved, report.ImagesBlanked,
	report.FormsRedacted, report.AnnotationsRemoved, report.Warnings)
```

`pdfedit.Redact(input, opts)` is a safe file-in/bytes-out operation: it opens
the input, rewrites targeted content and sanitizes the document, serializes a
full rewrite, reopens and verifies the result, and only then returns bytes.
On any error or verification failure the returned bytes are `nil`; a
half-redacted file is never emitted. `report` is a structured `RedactReport`
with glyph/op/path/shading/image/form/outline/sanitization counts, warnings
and `Verification` checks (`TextTargetsAbsent`, `RegionTargetsClear`,
`SanitizationVerified`, `PagesPreserved`, `ContentReadable`,
`UnchangedPages`). `FindMatches` returns read-only `RedactionMatch` previews
(term/regex matches spanning glyphs plus one match per glyph intersecting a
region target) with zero-based glyph indexes into `ExtractText`.

Targets select one-based pages. `Term` and `Regex` match the NFKC-normalized
content-order page text (`Page` 0 means every page; `Page` > 0 restricts the
target to that page) and remove every overlapping glyph, including multi-glyph
and cross-operator matches. Matching uses per-glyph normalization followed by
concatenation; a compact pure-Go NFKC implementation covers Latin, Greek and
Cyrillic canonical decompositions/composition, Hangul, fullwidth forms,
ligatures, typographic spaces, super/subscripts and common compatibility
characters. `Rect` targets are axis-aligned rectangles in unrotated default
page user space in points with origin at the page origin and y up, matching
`ExtractText` glyph quads; page `/Rotate` and `CropBox` offsets are not applied
to `Rect` coordinates. It matches glyph quads (convex separating axis test)
and path/image/shading geometry.

Text removal rewrites `Tj`, `TJ`, `'` and `"` operands: targeted code bytes
are removed, surviving glyph codes (including 2-byte Type0 codes and
multi-rune mappings) are preserved, and removed advances are replaced with TJ
kerning compensation so remaining glyphs keep their positions. Character/word
spacing, horizontal scaling, text rise, leading, `Tm`/`cm` matrices, invisible
`Tr 3` text and multi-glyph matches are handled. If all glyphs in an operator
are removed, the string operands are dropped; an adjustment-only TJ remains
only when needed to preserve later text positions (or the operator is removed
when no advance remains). Type3 fonts, vertical writing, unsupported CMaps,
unmapped glyphs on text-target pages, malformed content and missing fonts fail
closed with `ErrRedactUnsupported` when they intersect a target (unrelated
text on non-targeted pages passes through).

Vector graphics track path construction (`m`, `l`, `c`, `v`, `y`, `re`, `h`),
CTM and `q`/`Q`, line width/join miter expansion and clipping. A painted path
whose (stroke-expanded) bounding box intersects a region target has its
painting operator replaced with `n` so the path is discarded; intersecting
shadings (`sh`) are neutralized based on their clipping bounds; inline images
(`BI`/`ID`/`EI`) intersecting a target fail closed unless
`RemoveUnsupportedInlineImages` removes them. Images drawn with `Do`: fully
covered images have the `Do` removed and their resource/object pruned when
unreferenced; partially covered images are blanked and rewritten with
copy-on-write resource names. Supported image codecs are raw and
`FlateDecode` samples (DeviceGray/RGB/CMYK/Indexed, 1/2/4/8-bit, with
predictors; Gray/RGB blank to white, CMYK to 0, Indexed to index 0), stencil
`ImageMask`, `DCTDecode` JPEG (decoded and re-encoded with stdlib
`image/jpeg`, default quality 85 via `JPEGQuality`), and `SMask` streams
(blanked to transparent consistently). Other codecs (JPX/JBIG2/CCITT/LZW),
`/Mask` entries or unsupported color spaces fail closed with
`ErrRedactUnsupported`; `RemoveUnsupportedImages` removes the whole
overlapping image instead. Form XObjects recurse with their own `/Matrix` and
`/Resources`, bounded by `MaxFormDepth`, and shared images/forms are never
mutated in place; modified objects become fresh copies referenced only by the
redacted page.

Redaction applies privacy-complete sanitization by reusing
`ScrubMetadata`: `/Info`, XMP, JavaScript/OpenAction/`/AA`, AcroForm/XFA,
annotations (default all; `KeepAnnotations` retains non-intersecting,
non-target-text annotations after action stripping), attachments (default all;
`KeepAttachments` opts in), thumbnails and associated files are removed,
structure tree/`MarkInfo`/`StructParents` are dropped, and outline/bookmark
entries whose titles match text targets are removed (malformed outlines are
dropped with a warning). Hidden optional content is refused by default with
`ErrRedactOptionalContent`; `OptionalContentStripHidden` removes hidden
marked-content content and hidden optional-content XObjects while still
failing closed on undetermined visibility. The document is always fully
rewritten with classic xref output and unreachable objects pruned (never
incremental); verification reopens the output and checks normalized text,
decoded content string operands, region geometry/images, sanitization,
raw-byte sentinels from removed structures, page count and unchanged text
geometry on non-targeted pages.

Limits (`RedactOptions`, all fail with `ErrRedactLimit`): default 10,000 pages,
10,000 targets, 1,000,000 glyphs, 16 MiB decoded content per page, 1,000,000
tokens, Form depth 16, 50,000,000 image pixels and 64 MiB decoded image/mask
data. Encrypted input is always refused with `ErrRedactEncrypted` (no
password flow). Invalid targets fail with `ErrRedactInvalidTarget` (exactly
one of Term/Regex/Rect, non-empty valid regex that does not match empty text,
rect requires a valid page and positive area). Fail-closed failures return
typed errors and nil bytes; `ErrRedactVerification` indicates a post-rewrite
verification failure. Raster text in images is not OCR'd, glyph outlines
inside embedded font subsets (or fonts shared with non-targeted pages) may
remain in the font program, and neutralized paths leave their construction
coordinates in the content stream even though their painting operator is `n`.

### XMP metadata and page labels

`Document.XMP()`/`SetXMP()` keep returning/setting the raw XML packet;
`Document.XMPMetadata()` adds the parsed model and warnings without failing on
malformed input. `Document.PageLabels()`, `SetPageLabels()` and
`ClearPageLabels()` read and write the catalog `/PageLabels` number tree
(flat `/Nums` and `/Kids` are supported on read; writes use a flat sorted
`/Nums` array). `PageLabelRange.StartPage` is a zero-based physical page
index; ranges must be sorted, strictly increasing and within the page count.
Numbering styles are `D`, `R`, `r`, `A` and `a`, with optional `Prefix` and
one-based `StartNumber` (zero defaults to 1). An empty style renders the
prefix only; an empty slice clears the labels. Invalid trees or ranges return
`pdfedit.ErrInvalidPageLabel`. Page operations remap PageLabels to the new
page order and count, splitting ranges when needed; malformed source label
trees are dropped with a report warning.

### Catalog preservation across page operations

`ExtractPages`, `Merge`, `MergeWithRanges`, `NUp`, `RemovePages`,
`ReorderPages` and `Split`-style page extraction preserve and remap the
supported document catalog structures instead of silently dropping them:

- **Outlines/bookmarks** keep titles, nesting, style entries (`/C`, `/F`),
  open/closed state and counts. Explicit destinations and named destinations
  are remapped to the new page references; bookmarks whose target page is
  removed are dropped (their surviving children are promoted one level), while
  bookmarks with no target or actionable external destinations are retained.
  Merge appends each document's top-level outlines with page offsets.
- **Names and attachments** preserve `/EmbeddedFiles` (all payloads, streams,
  descriptions and MIME types), `/Dests` and catalog `/Dests`, `/JavaScript`
  and arbitrary name trees. Merge combines them deterministically: colliding
  attachment names are renamed like `file (2).ext` (with `/F` and `/UF`
  updated), and colliding destination, JavaScript and other name-tree keys
  get a `_2`, `_3`, ... suffix. Document links and outline destinations that
  referenced a renamed destination follow the rename. Source JavaScript is
  preserved unless scrubbed separately with `ScrubMetadata`.
- **AcroForm** keeps fields whose widget pages survive, prunes widgets on
  removed pages and recalculates `/CO`. Merge combines forms, renames
  duplicate field names (`field_2`, ...), filters `/CO` to live fields and
  merges `/DR` first-wins, keeping the first document's attributes for
  conflicting `/DA`, `/Q`, etc. XFA payloads (`/XFA`) cannot be safely remapped
  and are dropped with a warning. N-up drops AcroForm with a warning because
  widget geometry cannot be mapped onto imposed sheets.
- **OutputIntents** are copied for single-document operations and N-up. In a
  merge the first non-empty set is kept; identical later sets are deduplicated
  silently and differing sets are dropped with a warning.
- **PageLabels** are remapped for extracted ranges, merges with offsets,
  reorder/remove and n-up (each n-up sheet takes the label of the first source
  page drawn on it).
- **StructTreeRoot / MarkInfo** are preserved only when the page mapping is a
  safe identity remap (such as extracting every page in order or rotate/crop).
  Extraction of a subset, reordered pages, removal, n-up and merge drop the
  structure tree and `MarkInfo` with a report warning instead of leaving
  dangling page/MCID references.
- **Catalog actions** (`OpenAction`, `/AA`) keep the first document's entries
  in a merge; later documents' document-level actions are dropped with a
  warning. GoTo destinations are remapped and dead actions are removed.

Merge and extract clone indirect object graphs across documents with
deterministic object order, remap kept page references before importing
annotations/forms/outlines, map dropped pages to a pruned placeholder so no
cross-document references leak, and prune unreachable objects from the result.
`OperationReport` lists sorted unique `Preserved`/`Dropped` structure names and
bounded `Warnings` (`OperationWarning` with codes such as `outlines`,
`forms`, `attachments`, `structure`, `page-labels`, `actions`). The report is
available from the returned document's `OperationReport()` method and through
the additive `ExtractPagesWithReport`, `NUpWithReport`, `MergeWithReport`,
`MergeWithRangesWithReport` and `MergeFilesWithReport` APIs.

### Repairing damaged PDFs

```go
doc, err := pdfedit.Open(damaged, pdfedit.WithRepair(true))
if err != nil {
	log.Fatal(err) // e.g. errors.Is(err, pdfedit.ErrRepairNoPages)
}
report := doc.RepairReport()
fmt.Printf("repaired=%t pages=%d objects=%d skipped=%d compressed=%d\n",
	report.Repaired, report.PagesRecovered, report.ObjectsRecovered,
	report.ObjectsSkipped, report.CompressedObjects)
for _, warning := range report.Warnings {
	fmt.Printf("%s: %s\n", warning.Code, warning.Message)
}
```

`WithRepair(true)` performs bounded recovery from truncated files (missing
`%%EOF`, trailer or `startxref`, or a cut mid-object), broken/wrong `startxref`
values, missing or corrupt classic xref tables, missing/corrupt xref streams,
recoverable object streams (compressed catalog/pages are expanded from a
recovered `/ObjStm`), incorrect stream `/Length` values (located via
`endstream`) and broken page-tree references (missing page nodes are pruned
and the tree count is recomputed; missing page `/Contents` references are
removed). A clean file opened with `WithRepair(true)` validates its
cross-reference/catalog and reports `Repaired=false`; if an apparently valid
table is unusable it falls back to linear recovery and records why. The
recovery report exposes counts and deterministic warnings (capped at 64) with
codes `startxref`, `xref`, `trailer`, `catalog`, `page-tree`, `stream-length`,
`skipped-objects` and `scan-limit`. If recovery yields zero pages the typed
`pdfedit.ErrRepairNoPages` error is returned instead of an empty document.
Recovery is bounded by a 64 MiB scan window, 50,000 objects, 50,000 pages,
100,000 maximum object number, 16 MiB decoded object-stream size and parser /
page-tree recursion depths, so malformed input cannot loop or recurse
unboundedly.

Encrypted documents can be repaired when the trailer `/ID` (or an xref stream
carrying it) and `/Encrypt` dictionary are recoverable: open with
`WithPassword` as usual, and missing/wrong passwords return `ErrEncrypted` /
`ErrWrongPassword`. If a damaged encrypted PDF lost its trailer ID, repair
refuses the file with `pdfedit.ErrRepairEncrypted` because the key cannot be
derived. Repaired documents serialize to a clean classic-xref PDF that reopens
without repair and validates.

## Digital signatures (PAdES B-B)

```go
signed, report, err := pdfsign.Sign(pdfBytes, pdfsign.SignOptions{
	Signer:       signer, // crypto.Signer: *rsa.PrivateKey or *ecdsa.PrivateKey
	Certificate:  cert,   // *x509.Certificate matching Signer
	Certificates: []*x509.Certificate{intermediate},
	SigningTime:  time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
	Name:         "Ada Lovelace",
	Reason:       "Approval",
	Location:     "Buenos Aires",
	Appearance: &pdfsign.Appearance{ // nil for an invisible signature
		Page: 1, // one-based
		Rect: pdfsign.Rect{X1: 300, Y1: 50, X2: 560, Y2: 130},
	},
})
if err != nil {
	log.Fatal(err)
}
reports, err := pdfsign.Verify(signed, pdfsign.VerifyOptions{Roots: roots})
```

`Sign` performs a full rewrite of the input with a reserved, zero-padded hex
`/Contents` placeholder and `/ByteRange` covering the whole output except the
`<...>` `/Contents` string. It supports RSA PKCS#1 v1.5 and ECDSA with SHA-256
(default), SHA-384 or SHA-512, emits a detached CMS `SignedData` with
`contentType`, `messageDigest`, `signingCertificateV2` (ESSCertIDv2) and
`signingTime` signed attributes, embeds the signer certificate plus any
supplied chain certificates, and writes `/Filter /Adobe.PPKLite`,
`/SubFilter /ETSI.CAdES.detached`, `/Type /Sig`, `/M`, `/Name`, `/Reason` and
`/Location`. Existing pages, content streams, annotations and AcroForm fields
are preserved; the new `/FT /Sig` field is appended to `/Fields` with
`/SigFlags 3`. Visible signatures add a widget annotation with `/Rect` and an
`/AP /N` Form XObject appearance stream without touching page content;
invisible signatures use a hidden widget on page 1 when the document has pages.

Typed errors refuse encrypted inputs (`ErrEncrypted`), documents that already
contain a signature (`ErrAlreadySigned`), invalid options (`ErrInvalidOptions`),
mismatched or unsupported signers/certificates (`ErrInvalidSigner`),
unsupported digests (`ErrUnsupportedDigest`), invalid pages (`ErrInvalidPage`)
and invalid rectangles (`ErrInvalidRect`). Expired certificates are not
rejected at signing time; verification reports their validity at the signing
time.

`Verify` works on arbitrary PDF bytes, including incremental revisions with
`/Prev` chains, and returns one `SignatureReport` per signature field, finding
nested and inherited AcroForm fields plus widget annotations. For each
signature it validates `/ByteRange` structure, coverage (`CoversWholeDocument`,
`TrailingChanges`) and that the gap matches the `/Contents` region; decodes the
CMS `SignedData`; matches the signer certificate; checks `contentType`,
`messageDigest` against the ByteRange bytes and `signingCertificateV2`; verifies
the RSA or ECDSA signature over the DER SET OF signed attributes; checks
certificate validity at the signing time (or now when absent); and verifies
chain trust using caller-provided `Roots`/`Intermediates` (embedded roots are
never trusted implicitly). Reports expose `SignatureValid`, `DigestValid`,
`SignedAttributesValid`, `CertValidAtSigningTime`, `ChainTrusted`, signer
subject/issuer/serial, signing time, digest algorithm, SubFilter, signature
metadata and structured `Warnings` (untrusted root, expired/not-yet-valid
certificate, trailing changes, no timestamp, revocation not checked, and
others). Malformed individual signatures produce a report with `Error` and
warnings instead of panicking; only document-level failures such as malformed
or encrypted PDFs return an error from `Verify`.

PAdES B-T/timestamps, DocMDP/certification signatures, incremental
countersigning, network OCSP/CRL revocation checking and network access are not
implemented. PAdES B-B signatures always report the absence of a verified
timestamp and unchecked revocation.

## Compatibility and known limits

- **Pure Go, stdlib only**: no CGo and no external dependencies.
- **PDF 1.7, classic xref output**: generated and edited files use classic
  cross-reference tables; reading supports xref streams, object streams and
  incremental updates. Linearization is not implemented.
- **Generation and editing**: `pdfgen` writes new PDFs; `pdfedit` reads and
  edits existing PDFs without external binaries or CGo. Encrypted PDFs using
  standard security handlers (RC4-40/128, AES-128 and AES-256) are supported.
- **PDF syntax coverage**: classic xref tables, xref streams, object streams,
  incremental updates, common stream filters and bounded repair recovery for
  damaged files. Editing rewrites documents with a classic xref table.
- **Catalog preservation limits**: merged/edited documents keep one catalog;
  structure trees are preserved only for safe identity page mappings; XFA and
  n-up form fields are dropped with warnings; merge keeps the first document's
  metadata, document-level actions, AcroForm attributes and OutputIntents when
  later documents conflict; integer-page link destinations in annotations are
  not offset across merged documents (named and page-reference destinations
  are remapped).
- **Text extraction**: content-order glyph extraction with approximate
  geometry for horizontal text; no reflow, line-breaking or page `/Rotate`
  transform is applied. Type3 fonts, vertical writing and non-Identity CMaps
  without a usable ToUnicode mapping are skipped with warnings. Extraction
  bounds decoded content, tokens, Form XObject depth and glyph count.
- **Core and TrueType fonts**: core fonts are limited to WinAnsiEncoding;
  embedded TrueType supports BMP UTF-8 with Identity-H subsetting. Complex
  shaping (Arabic/Indic ligatures), OpenType CFF outlines and variable fonts
  are not implemented.
- **Encryption**: Standard Security Handler revisions 2-6 with RC4-40,
  RC4-128, AES-128 and AES-256; public-key encryption is not implemented.
  Passwords use PDFDocEncoding-like single-byte conversion (Latin-1) with
  UTF-8 fallback for other runes.
- **Digital signatures**: `pdfsign` provides PAdES B-B detached CMS signing
  and verification with RSA/ECDSA and SHA-256/384/512. It refuses encrypted
  PDFs and documents that already contain a signature; PAdES B-T timestamps,
  DocMDP/certification, incremental countersigning and OCSP/CRL revocation
  checking are not implemented. Visible appearance text uses core Helvetica
  WinAnsi encoding.
- **Forms**: fields are created with initial values and appearance streams;
  form calculation scripts, validation scripts and XFDF/FDF import/export are
  not implemented.
- **Code128**: ASCII data only; other symbologies (EAN, Code39, QR, Data
  Matrix) are not implemented. Quiet zones are caller-provided space.
- **Gradients**: axial and radial shadings painted into the provided shape
  primitives; stroke gradients, mesh shadings and pattern fills are not
  implemented.
- **Images**: JPEG passthrough (DCTDecode), PNG/Go raster data, GIF first
  frame; SVG, WebP and JPEG 2000 are not implemented.
- **Tables**: text-only cell content (no images inside cells); styling is
  table-wide with per-column alignment and width.
- **Annotations**: appearance streams are generated for FreeText and Stamp;
  other annotation types rely on viewer-native rendering and standard
  properties.
- **Inspection and scrubbing**: XMP parsing covers the common `dc`, `pdf`,
  `xmp`/`xap` and `pdfaid` properties (element and attribute forms) with
  bounded raw/XML limits; arbitrary XMP schemas are preserved only in `Raw`.
  Scrub removes reachable metadata, scripts, annotations, attachments, form
  fields, thumbnails and unreachable objects; it does not redact visible page
  content, outlines, structure tree text, or metadata embedded inside image
  pixels. Page labels are preserved across scrub and remapped by page
  operations.
- **Redaction limits**: `pdfedit.Redact` redacts supported horizontal text,
  vector painting, shadings, Flate/raw/DCT images and Form XObjects; Type3,
  vertical text, unsupported CMaps, unmapped glyphs on text-target pages,
  malformed content, intersecting inline images (unless removed) and
  unsupported image codecs fail closed. Text matching uses a compact pure-Go
  NFKC table (Latin/Greek/Cyrillic canonical forms, Hangul, common
  compatibility mappings) rather than full Unicode normalization tables.
  Raster text is not recognized (no OCR), embedding font programs may retain
  glyph outlines, neutralized paths keep path-construction coordinates, and
  pattern/Type3 glyph content and arbitrary content outside page/Form streams
  are not interpreted. Verification checks extracted text and decoded string
  operands, geometry, sanitization and collected raw-byte sentinels; it cannot
  prove the absence of pixel-identical raster text.
- **Repair limits**: recovery scans plain indirect objects and object streams
  whose stream object is recoverable; compressed objects inside a corrupted or
  truncated object stream cannot be recovered, encrypted files without a
  recoverable trailer ID are refused, and page content streams that were
  physically truncated are dropped rather than reconstructed.

## Examples

Runnable programs live in `examples/`:

```sh
go run ./examples/basic /tmp/basic.pdf
go run ./examples/report /tmp/report.pdf
go run ./examples/complex /tmp/complex.pdf
go run ./examples/form /tmp/interactive.pdf   # user password: reader
go run ./examples/extract                     # generate PDF in memory and extract text
go run ./examples/inspect                     # inspect, label and scrub an in-memory PDF
go run ./examples/redact /tmp/redacted.pdf    # preview, redact, verify and inspect
go run ./examples/catalog                     # preserve catalog structures across extraction
go run ./examples/repair                      # repair a truncated PDF and print the report
go run ./examples/sign /tmp/signed.pdf        # sign, verify and optionally write a PDF
```

`examples/complex` generates a rich four-page document with gradients,
embedded TrueType fonts (falling back to core fonts when no system TTF is
available), PNG images with alpha, a paginated table, vector chart,
Code128 barcodes, annotations, AcroForm fields, links, bookmarks and an
embedded attachment.

`pdfgen/example_test.go` contains godoc examples (`ExampleNew`,
`ExampleDocument_Table`, `ExampleDocument_Code128`, `ExampleWithEncryption`);
`pdfedit/inspect_test.go` contains `ExampleDocument_Inspect` and
`ExampleDocument_SetPageLabels`; `pdfedit/redact_test.go` contains
`ExampleRedact`, `FuzzRedact` and `BenchmarkRedactMultiPage`;
`pdfsign/example_test.go` contains `ExampleSign`.

## Development

```sh
gofmt -l .                      # must print nothing
go vet ./...                    # must pass
go test ./... -count=1
go test -race ./...
go test ./... -bench . -run '^$'
```

Tests are organized by layer: domain types/options in `internal/core`, PDF
object primitives and encryption hooks in `internal/pdfobj`, fonts in
`internal/font`, images in `internal/image`, security algorithms in
`internal/security`, barcode encoding in `internal/barcode`, and public facade
contracts, examples, benchmarks and generated-PDF assertions in `pdfgen/`.
The test suite uses only the standard library. A small subset of Noto Sans
(SIL Open Font License, see `pdfgen/testdata/OFL-1.1.txt`) is included as
testdata for embedded-font tests.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Issues and pull requests are welcome;
keep the standard-library-only constraint and layer boundaries intact.

## License

MIT — see [LICENSE](LICENSE). Copyright (c) 2026 IvanDec0.
