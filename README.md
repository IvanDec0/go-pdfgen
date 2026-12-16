# pdfgen

A standalone, pure-Go PDF 1.7 document generation library with zero
dependencies outside the Go standard library. It has no dependencies on
FileForge or any other application package.

## Package layout

The implementation is split into internal packages with a strict dependency
direction (`core <- pdfobj/font/image <- engine <- public pdfgen`):

- `pdfgen/` — public facade only: `api.go`, `types.go`, `errors.go`, `doc.go`.
  `Document` is re-exported from the engine, and options, enums, domain types,
  sentinel errors and constructor options live here.
- `pdfgen/internal/core/` — pure Go domain model: units, orientation, standard
  page formats, colors, alignments, borders, paint styles, image/cell/multicell
  options, metadata, configuration and typed errors. No I/O or PDF writing.
- `pdfgen/internal/pdfobj/` — low-level PDF object writer: indirect object
  reservation, dictionaries and streams, Flate compression, xref table,
  trailer, PDF name/string/hex/UTF-16 text formatting.
- `pdfgen/internal/font/` — standard core font metrics and WinAnsi encoding,
  TrueType parsing (head, hhea, maxp, hmtx, cmap formats 4/12, name, OS/2,
  post, loca, glyf) and subset generation preserving glyph IDs.
- `pdfgen/internal/image/` — JPEG/PNG/GIF and Go `image.Image` normalization to
  PDF image XObjects: JPEG passthrough (`DCTDecode`), raster Flate (`DeviceRGB`
  or `DeviceGray`) plus optional alpha soft masks, JFIF/pHYs DPI parsing.
- `pdfgen/internal/engine/` — document orchestration: pages and custom sizes,
  graphics state, fonts, text/cells/multicell wrapping, vector drawing and
  clipping, image placement, links, bookmarks, metadata, headers/footers,
  aliases and final PDF serialization.

To copy the directory into another module at `yourmodule/pdfgen`, move
`pdfgen/` there and update the `fileforge-desktop/pdfgen/internal/...` import
prefix in the internal files to `yourmodule/pdfgen/internal/...`; there are no
external module dependencies. If the package later becomes its own module, add
a `go.mod` inside `pdfgen/` and update that same prefix once.

## Features

- Standard page formats (A1–A6, Letter, Legal, Tabloid) and custom sizes,
  portrait/landscape, per-page format overrides, exact PDF point dimensions.
- Measurement units: points, millimetres, centimetres and inches.
- Margins, cell margin, automatic page breaks with configurable bottom margin,
  explicit `AddPage` / `AddPageFormat`, cursor helpers (`Ln`, `SetXY`, `SetX`,
  `SetY`, `GetXY`), page size/page number/page count accessors.
- Standard PDF core fonts (Helvetica, Times, Courier, Symbol, ZapfDingbats;
  regular/bold/italic/bold-italic) with embedded metrics, `GetStringWidth`,
  `GetFontDesc`, `GetFontSize`, WinAnsi text encoding and metadata.
- Embedded TrueType UTF-8 fonts from bytes, readers or files
  (`AddUTF8FontFromBytes`, `AddUTF8FontReader`, `AddUTF8FontFile`), including
  TTC collections (first font face): real metrics for measurement/wrapping,
  `HasGlyph` coverage checks for fallback chains, automatic glyph subsetting
  with preserved glyph IDs, Type0/CIDFontType2 Identity-H embedding,
  CIDToGIDMap, ToUnicode CMap and `/W` widths. Text measures and renders UTF-8
  including accented and non-ASCII characters in the BMP.
- Text primitives: `Text`, `Cell`, `CellFormat` with borders, fill, alignment
  and cursor line breaks; `MultiCell` with word/character wrapping,
  justification, per-line borders and automatic page breaks; cell links.
- Vector drawing: lines, rectangles, rounded rectangles, circles, ellipses with
  rotation, polygons, incremental path builder (`MoveTo`, `LineTo`, `CurveTo`,
  `CurveBezierTo`, `ClosePath`, `DrawPath`), fill/stroke/even-odd styles.
- Clipping regions: rectangles, rounded rectangles, circles, ellipses and
  polygons with optional outline, balanced with `ClipEnd`.
- Graphics state: draw/fill/text colors, line width, cap, join, dash patterns,
  alpha fill/stroke with PDF blend modes (`SetAlpha`).
- Images: register from bytes, readers or files; infer type from magic bytes or
  extension; aspect-preserving sizing, 96 DPI default, DPI metadata with
  `ReadDPI`, `-1` DPI sizing, flow mode with automatic page breaks, negative
  position control and image deduplication by content key. PNG/Go alpha is
  written as an `/SMask`.
- Links and navigation: external URL annotations, internal page link
  annotations, nested bookmarks/outlines, page rotation and crop/trim/bleed/art
  page boxes.
- Headers and footers via callbacks with state save/restore and optional home
  mode; page-count aliases (`AliasNbPages`) and arbitrary content aliases
  (`RegisterAlias`) substituted at output time.
- Metadata: title, author, subject, keywords, creator, producer, creation and
  modification dates, document language. Non-ASCII metadata is emitted as
  UTF-16BE text strings with BOM.
- Deterministic output: `WithDeterministicOutput(true)` fixes timestamps so
  identical operations produce identical bytes.
- Explicit typed errors with sticky first-error semantics
  (`ErrInvalidOption`, `ErrInvalidState`, `ErrInvalidPage`, `ErrInvalidFont`,
  `ErrFontNotFound`, `ErrInvalidImage`, `ErrUnsupportedImage`, `ErrClosed`,
  `ErrOutput`) compatible with `errors.Is` / `errors.As`.
- Built-in Flate compression of content and non-passthrough streams, optional
  `SetCompression(false)` for uncompressed streams.

## Requirements

- Go 1.22 or newer (uses standard library only; no CGo, no external modules).

## Usage

### Create and write a document

```go
doc, err := pdfgen.New(
    pdfgen.WithUnit(pdfgen.UnitMillimeter),
    pdfgen.WithPageFormat(pdfgen.PageA4),
    pdfgen.WithOrientation(pdfgen.Portrait),
    pdfgen.WithMargins(15, 15, 15),
    pdfgen.WithAutoPageBreak(true, 18),
)
if err != nil {
    return err
}
doc.SetTitle("Quarterly report")
doc.SetCreator("Example")
if err := doc.SetFont("Helvetica", "", 12); err != nil {
    return err
}
if err := doc.AddPage(); err != nil {
    return err
}
doc.Text(20, 30, "Hello, PDF")
doc.CellFormat(60, 8, "Cell", pdfgen.CellOptions{
    Border:    pdfgen.BorderFull,
    Align:     pdfgen.AlignCenter,
    Fill:      true,
    LineBreak: pdfgen.LineBreakNext,
})
doc.MultiCell(80, 6, "Long paragraph text wraps automatically.", pdfgen.MultiCellOptions{
    Border: pdfgen.BorderFull,
    Align:  pdfgen.AlignJustify,
})
return doc.OutputFileAndClose("report.pdf")
```

`Bytes()` returns the finalized PDF as a `[]byte`, `Output(io.Writer)` writes
to any writer, and `OutputFileAndClose(path)` / `SaveFile(path)` write a file.
Calling `Bytes()` more than once returns the same cached bytes. After
finalization, mutating operations return `ErrClosed`.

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

Fonts are subset at output time to the glyphs actually measured and drawn, with
digits always retained for page-count aliases. Style strings are `""`, `"B"`,
`"I"`, `"BI"` (and `"U"` / `"S"` modifiers are accepted when selecting core
fonts where applicable). Registering the same family/style twice is a no-op.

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
`ImageOptions`. A zero width/height places the image at 96 DPI; a zero width or
height preserves the aspect ratio; `-1` uses the image's embedded DPI; a
negative dimension (other than `-1`) treats its absolute value as the desired
DPI. `flow=true` draws at the current cursor and advances by the image height,
breaking pages as needed. `AllowNegativePosition` preserves negative `x` values
used for clipped/cover image layouts.

### Shapes, clipping and transparency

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
doc.Polygon([]pdfgen.Point{{20, 80}, {40, 90}, {30, 100}}, pdfgen.PaintFillStroke)

doc.SetAlpha(0.5, 0.25, pdfgen.BlendMultiply)
doc.ClipRect(80, 60, 30, 20, false)
doc.Text(82, 72, "clipped text")
doc.ClipEnd()
```

Every clipping region opened with `ClipRect`, `ClipRoundedRect`, `ClipCircle`,
`ClipEllipse` or `ClipPolygon` must be closed with `ClipEnd` before adding
pages or finalizing; an unbalanced clip is reported as `ErrInvalidState`.

### Links, bookmarks, page boxes and metadata

```go
doc.LinkString(20, 30, 100, 8, "https://example.com")
doc.LinkPage(20, 40, 100, 8, 2, 0)
doc.AddBookmark(0, "Introduction", 1, 0)
doc.AddBookmark(1, "Details", 2, 10)
doc.SetPageBox("crop", 10, 10, 100, 150)
doc.SetPageRotation(90)
doc.SetLanguage("es-AR")
```

`AddBookmark(level, title, page, top)` builds nested outlines by level.
`SetPageBox` supports `trim`, `crop`, `bleed` and `art` (optionally suffixed
with `box`) and applies to the current and following pages. `SetCropBox` is a
convenience wrapper.

### Headers, footers and page count aliases

```go
doc.AliasNbPages("{nb}")
doc.SetHeaderFuncMode(func() {
    doc.SetFont("Helvetica", "", 9)
    doc.SetXY(15, 5)
    doc.CellFormat(0, 6, "Header", pdfgen.CellOptions{Align: pdfgen.AlignCenter})
}, true)
doc.SetFooterFunc(func() {
    doc.SetFont("Helvetica", "", 9)
    doc.SetXY(15, -10)
    doc.Cell(0, 6, fmt.Sprintf("Page %d of {nb}", doc.PageNo()))
})
```

Headers run on each new page, footers on page changes and at finalization.
Their drawing state (colors, line style, font) is saved and restored. With
`homeMode=true`, the cursor returns to the left/top margin after the header.

### Deterministic output

```go
doc, err := pdfgen.New(
    pdfgen.WithPageFormat(pdfgen.PageA4),
    pdfgen.WithDeterministicOutput(true),
)
```

With deterministic output enabled and no explicit dates, creation and
modification timestamps are fixed so repeated generation of the same content
produces byte-identical PDFs. `SetCreationDate` and `SetModificationDate`
override timestamps explicitly.

## Option reference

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

Enums and types are re-exported: `Color`/`RGB`/`Black`/`White`, `Align`,
`Border`, `LineBreak`, `PaintStyle`, `LineCap`, `LineJoin`, `BlendMode`,
`ImageType`, `ImageOptions`, `CellOptions`, `MultiCellOptions`,
`FontDescriptor`, `Metadata`, `Margins`, `Size`, `Point`, `Config`.

## Tests and benchmarks

```sh
go test ./pdfgen/...
go test -race ./pdfgen/...
go test ./pdfgen -bench . -run '^$'
```

The test suite is standalone and uses only the standard library. It validates
PDF xref/trailer consistency, page formats/units, metadata and deterministic
output, core-font WinAnsi text and cell/multicell wrapping, auto page breaks,
headers/footers/aliases, embedded TrueType subsetting and UTF-16 text,
PNG/JPEG/GIF/alpha images with deduplication and placement transforms, shapes,
paths, clipping, alpha ExtGState, links, bookmarks, page boxes/rotation, error
semantics and concurrent independent document generation. A small subset of
Noto Sans (SIL Open Font License, see `testdata/OFL-1.1.txt`) is included as
testdata for embedded-font tests.
