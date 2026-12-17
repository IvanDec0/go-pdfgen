package pdfgen

import "github.com/IvanDec0/go-pdfgen/internal/core"

// Sentinel errors returned by the library. Use errors.Is to test them.
var (
	ErrClosed           = core.ErrClosed
	ErrInvalidOption    = core.ErrInvalidOption
	ErrInvalidState     = core.ErrInvalidState
	ErrInvalidPage      = core.ErrInvalidPage
	ErrInvalidFont      = core.ErrInvalidFont
	ErrFontNotFound     = core.ErrFontNotFound
	ErrInvalidImage     = core.ErrInvalidImage
	ErrUnsupportedImage = core.ErrUnsupportedImage
	ErrOutput           = core.ErrOutput
)

// Error wraps an operation failure with the operation name and optional cause.
type Error = core.Error
