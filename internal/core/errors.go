package core

import "errors"

// Sentinel errors returned by the library. Use errors.Is to test them.
var (
	ErrClosed           = errors.New("pdfgen: document is closed")
	ErrInvalidOption    = errors.New("pdfgen: invalid option")
	ErrInvalidState     = errors.New("pdfgen: invalid document state")
	ErrInvalidPage      = errors.New("pdfgen: invalid page")
	ErrInvalidFont      = errors.New("pdfgen: invalid font")
	ErrFontNotFound     = errors.New("pdfgen: font not found")
	ErrInvalidImage     = errors.New("pdfgen: invalid image")
	ErrUnsupportedImage = errors.New("pdfgen: unsupported image type")
	ErrOutput           = errors.New("pdfgen: output failed")
)

// Error wraps an operation failure with the operation name and optional cause.
type Error struct {
	Op      string
	Message string
	Cause   error
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	switch {
	case e.Message == "" && e.Cause != nil:
		return "pdfgen: " + e.Op + ": " + e.Cause.Error()
	case e.Message != "" && e.Cause != nil:
		return "pdfgen: " + e.Op + ": " + e.Message + ": " + e.Cause.Error()
	case e.Message != "":
		return "pdfgen: " + e.Op + ": " + e.Message
	case e.Cause != nil:
		return "pdfgen: " + e.Op + ": " + e.Cause.Error()
	default:
		return "pdfgen: " + e.Op + " failed"
	}
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// NewError builds a typed Error.
func NewError(op, message string, cause error) *Error {
	return &Error{Op: op, Message: message, Cause: cause}
}
