// Package pdfgen is a standalone, pure-Go PDF 1.7 generation library with no
// dependencies outside the Go standard library.
//
// It is organized as a thin public facade over internal packages:
//   - internal/core: domain types, options, metadata and typed errors
//   - internal/pdfobj: low-level PDF objects, streams, xref and trailer
//   - internal/font: core font metrics/encoding and TrueType parsing/subsetting
//   - internal/image: JPEG/PNG/GIF decoding and PDF image XObjects
//   - internal/engine: pages, canvas state, drawing primitives, fonts, images
//
// A Document is an immediate-mode canvas with explicit output:
//
//	doc, err := pdfgen.New(
//	    pdfgen.WithPageFormat(pdfgen.PageA4),
//	    pdfgen.WithOrientation(pdfgen.Portrait),
//	)
//	if err != nil { return err }
//	if err := doc.SetFont("Helvetica", "", 12); err != nil { return err }
//	if err := doc.AddPage(); err != nil { return err }
//	doc.Text(20, 30, "Hello, PDF")
//	return doc.OutputFileAndClose("hello.pdf")
//
// Documents support standard page formats and custom sizes, units, margins,
// automatic page breaks, header/footer callbacks, page number aliases, core
// PDF fonts, embedded and subsetted TrueType UTF-8 fonts, cells and wrapped
// text, vector paths/shapes, clipping, alpha transparency, JPEG/PNG/GIF/Go
// images, links, bookmarks, metadata and deterministic output. A Document is
// not safe for concurrent use.
package pdfgen
