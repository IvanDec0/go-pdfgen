package pdfgen

import "github.com/IvanDec0/go-pdfgen/internal/engine"

// Document is a mutable PDF document builder. It is not safe for concurrent
// use. Create one with New and call Output, OutputFileAndClose, SaveFile or
// Bytes to finalize it.
type Document = engine.Document

// New validates options and creates an empty document. Defaults are A4
// portrait, millimetres, 10 mm left/top/right margins, auto page break at
// 20 mm, compression enabled and zero metadata dates resolved at output.
func New(opts ...Option) (*Document, error) {
	cfg := DefaultConfig()
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	return engine.New(cfg)
}
