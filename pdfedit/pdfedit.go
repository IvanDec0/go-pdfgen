// Package pdfedit reads and edits existing PDF documents: page operations,
// merge and split, imposition, stamps, annotations, bookmarks, attachments,
// metadata, forms, encryption, image extraction, positioned text extraction,
// document inspection, metadata scrubbing, content-level verified redaction,
// page labels, catalog preservation reports and bounded repair of damaged
// files.
//
// It shares the pure-Go PDF syntax layer with package pdfgen and adds no
// external dependencies.
package pdfedit

import (
	"errors"
	"io"
	"os"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/internal/pdfdoc"
)

// Document is an editable PDF document. It is not safe for concurrent use.
type Document = pdfdoc.Document

// PageInfo describes a page's geometry.
type PageInfo = pdfdoc.PageInfo

// Rect is a PDF rectangle in points.
type Rect = pdfdoc.Rect

// Point is a coordinate pair in PDF page user space (points, origin at the
// bottom-left of the page).
type Point = pdfdoc.Point

// Glyph is one decoded character or glyph in content order.
type Glyph = pdfdoc.Glyph

// PageText is the extraction result for one page.
type PageText = pdfdoc.PageText

// TextOptions configures Document.ExtractText and Document.ExtractPageText.
type TextOptions = pdfdoc.TextOptions

// TextWarningCode identifies a text extraction warning category.
type TextWarningCode = pdfdoc.TextWarningCode

// TextWarning is a structured warning produced during text extraction.
type TextWarning = pdfdoc.TextWarning

// Text extraction warning codes.
const (
	TextWarningType3Font           = pdfdoc.TextWarningType3Font
	TextWarningMissingToUnicode    = pdfdoc.TextWarningMissingToUnicode
	TextWarningInvalidToUnicode    = pdfdoc.TextWarningInvalidToUnicode
	TextWarningUnsupportedCMap     = pdfdoc.TextWarningUnsupportedCMap
	TextWarningUnsupportedEncoding = pdfdoc.TextWarningUnsupportedEncoding
	TextWarningUnsupportedFont     = pdfdoc.TextWarningUnsupportedFont
	TextWarningMissingFont         = pdfdoc.TextWarningMissingFont
	TextWarningVerticalWriting     = pdfdoc.TextWarningVerticalWriting
	TextWarningUnmappedGlyph       = pdfdoc.TextWarningUnmappedGlyph
	TextWarningMalformedContent    = pdfdoc.TextWarningMalformedContent
	TextWarningFormDepth           = pdfdoc.TextWarningFormDepth
	TextWarningFormCycle           = pdfdoc.TextWarningFormCycle
	TextWarningOptionalContent     = pdfdoc.TextWarningOptionalContent
)

// Metadata is the document information dictionary.
type Metadata = pdfdoc.Metadata

// XMPMetadata is the parsed view of a document XMP metadata packet.
type XMPMetadata = pdfdoc.XMPMetadata

// XMPWarningCode identifies an XMP parsing warning category.
type XMPWarningCode = pdfdoc.XMPWarningCode

// XMPWarning is a structured warning produced while reading XMP metadata.
type XMPWarning = pdfdoc.XMPWarning

// XMP warning codes.
const (
	XMPWarningMalformed = pdfdoc.XMPWarningMalformed
	XMPWarningTooLarge  = pdfdoc.XMPWarningTooLarge
	XMPWarningLimit     = pdfdoc.XMPWarningLimit
	XMPWarningDecode    = pdfdoc.XMPWarningDecode
)

// PageLabelRange describes a page label range for consecutive pages starting
// at the zero-based physical page index StartPage.
type PageLabelRange = pdfdoc.PageLabelRange

// Page label numbering styles.
const (
	PageLabelStyleDecimal    = pdfdoc.PageLabelStyleDecimal
	PageLabelStyleRomanUpper = pdfdoc.PageLabelStyleRomanUpper
	PageLabelStyleRomanLower = pdfdoc.PageLabelStyleRomanLower
	PageLabelStyleAlphaUpper = pdfdoc.PageLabelStyleAlphaUpper
	PageLabelStyleAlphaLower = pdfdoc.PageLabelStyleAlphaLower
)

// InfoEntry is one key/value pair from the document information dictionary.
type InfoEntry = pdfdoc.InfoEntry

// AnnotationTypeCount counts annotations of one subtype.
type AnnotationTypeCount = pdfdoc.AnnotationTypeCount

// PageAnnotationInfo summarizes annotations on one page.
type PageAnnotationInfo = pdfdoc.PageAnnotationInfo

// RiskFlag identifies a privacy-relevant property reported by Inspect.
type RiskFlag = pdfdoc.RiskFlag

// Risk flags reported by Inspect.
const (
	RiskFlagInfoMetadata      = pdfdoc.RiskFlagInfoMetadata
	RiskFlagXMPMetadata       = pdfdoc.RiskFlagXMPMetadata
	RiskFlagJavaScript        = pdfdoc.RiskFlagJavaScript
	RiskFlagOpenAction        = pdfdoc.RiskFlagOpenAction
	RiskFlagAdditionalActions = pdfdoc.RiskFlagAdditionalActions
	RiskFlagAnnotations       = pdfdoc.RiskFlagAnnotations
	RiskFlagAttachments       = pdfdoc.RiskFlagAttachments
	RiskFlagFormFields        = pdfdoc.RiskFlagFormFields
	RiskFlagThumbnails        = pdfdoc.RiskFlagThumbnails
)

// InspectionWarningCode identifies the section that produced an inspection
// warning.
type InspectionWarningCode = pdfdoc.InspectionWarningCode

// Inspection warning codes.
const (
	InspectionWarningInfo        = pdfdoc.InspectionWarningInfo
	InspectionWarningXMP         = pdfdoc.InspectionWarningXMP
	InspectionWarningPageLabels  = pdfdoc.InspectionWarningPageLabels
	InspectionWarningAnnotations = pdfdoc.InspectionWarningAnnotations
	InspectionWarningAttachments = pdfdoc.InspectionWarningAttachments
	InspectionWarningForms       = pdfdoc.InspectionWarningForms
	InspectionWarningActions     = pdfdoc.InspectionWarningActions
	InspectionWarningBookmarks   = pdfdoc.InspectionWarningBookmarks
)

// InspectionWarning is a recoverable problem encountered during inspection.
type InspectionWarning = pdfdoc.InspectionWarning

// InspectionReport is a read-only snapshot of document structure, metadata,
// resources and privacy-relevant properties returned by Document.Inspect.
type InspectionReport = pdfdoc.InspectionReport

// ScrubOptions controls which optional structures ScrubMetadata preserves.
// The zero value removes all supported metadata, scripts, annotations,
// attachments, form fields and thumbnails.
type ScrubOptions = pdfdoc.ScrubOptions

// ScrubReport summarizes what ScrubMetadata removed.
type ScrubReport = pdfdoc.ScrubReport

// OperationWarningCode identifies the catalog structure affected by a page
// operation warning.
type OperationWarningCode = pdfdoc.OperationWarningCode

// Page operation warning codes.
const (
	OperationWarningOutlines      = pdfdoc.OperationWarningOutlines
	OperationWarningDestinations  = pdfdoc.OperationWarningDestinations
	OperationWarningAttachments   = pdfdoc.OperationWarningAttachments
	OperationWarningForms         = pdfdoc.OperationWarningForms
	OperationWarningOutputIntents = pdfdoc.OperationWarningOutputIntents
	OperationWarningPageLabels    = pdfdoc.OperationWarningPageLabels
	OperationWarningStructure     = pdfdoc.OperationWarningStructure
	OperationWarningNames         = pdfdoc.OperationWarningNames
	OperationWarningActions       = pdfdoc.OperationWarningActions
	OperationWarningAnnotations   = pdfdoc.OperationWarningAnnotations
)

// OperationWarning describes a recoverable problem while carrying catalog
// structures across a page operation.
type OperationWarning = pdfdoc.OperationWarning

// OperationReport describes what catalog structures a page operation
// preserved or dropped and any structured warnings.
type OperationReport = pdfdoc.OperationReport

// RepairWarningCode identifies the category of a repair warning.
type RepairWarningCode = pdfdoc.RepairWarningCode

// Repair warning codes.
const (
	RepairWarningStartXRef      = pdfdoc.RepairWarningStartXRef
	RepairWarningXRef           = pdfdoc.RepairWarningXRef
	RepairWarningTrailer        = pdfdoc.RepairWarningTrailer
	RepairWarningCatalog        = pdfdoc.RepairWarningCatalog
	RepairWarningPageTree       = pdfdoc.RepairWarningPageTree
	RepairWarningStreamLength   = pdfdoc.RepairWarningStreamLength
	RepairWarningSkippedObjects = pdfdoc.RepairWarningSkippedObjects
	RepairWarningScanLimit      = pdfdoc.RepairWarningScanLimit
)

// RepairWarning is a recoverable problem encountered while repairing a PDF.
type RepairWarning = pdfdoc.RepairWarning

// RepairReport summarizes what WithRepair recovered from a damaged PDF.
type RepairReport = pdfdoc.RepairReport

// Bookmark is an outline entry.
type Bookmark = pdfdoc.Bookmark

// Attachment is an embedded file.
type Attachment = pdfdoc.Attachment

// AnnotationInfo is a read-only annotation projection.
type AnnotationInfo = pdfdoc.AnnotationInfo

// TextAnnotationOptions configures a text annotation.
type TextAnnotationOptions = pdfdoc.TextAnnotationOptions

// StampOptions configures stamping and watermarks.
type StampOptions = pdfdoc.StampOptions

// NUpOptions configures n-up imposition and booklets.
type NUpOptions = pdfdoc.NUpOptions

// FormField is one AcroForm field.
type FormField = pdfdoc.FormField

// ExtractedImage is an image XObject extracted from a document.
type ExtractedImage = pdfdoc.ExtractedImage

// SaveOptions controls serialization.
type SaveOptions = pdfdoc.SaveOptions

// EncryptionOptions configures encryption on save.
type EncryptionOptions = pdfdoc.EncryptionOptions

// Permissions mirrors the standard security handler permission bits.
type Permissions = pdfcore.Permissions

// ValidationIssue describes one structural validation problem.
type ValidationIssue = pdfdoc.ValidationIssue

// DocumentInfo summarizes the document metadata and structure.
type DocumentInfo = pdfdoc.DocumentInfo

// PageDimensions is a width/height pair in points.
type PageDimensions = pdfdoc.PageDimensions

// OutputIntent is a catalog output intent entry.
type OutputIntent = pdfdoc.OutputIntent

// FontInfo describes a font resource found in the document.
type FontInfo = pdfdoc.FontInfo

// FigureInfo describes a Figure structure element.
type FigureInfo = pdfdoc.FigureInfo

// Stamp modes.
const (
	StampModePageNumbers = pdfdoc.StampModePageNumbers
	StampModeBates       = pdfdoc.StampModeBates
	StampModeWatermark   = pdfdoc.StampModeWatermark
	StampModeImageStamp  = pdfdoc.StampModeImageStamp
)

// Form field types.
const (
	FormFieldTypeText     = pdfdoc.FormFieldTypeText
	FormFieldTypeCheckbox = pdfdoc.FormFieldTypeCheckbox
	FormFieldTypeRadio    = pdfdoc.FormFieldTypeRadio
	FormFieldTypeCombo    = pdfdoc.FormFieldTypeCombo
	FormFieldTypeList     = pdfdoc.FormFieldTypeList
)

// Errors returned by the package.
var (
	ErrInvalidPage         = pdfdoc.ErrInvalidPage
	ErrInvalidDocument     = pdfdoc.ErrInvalidDocument
	ErrUnsupported         = pdfdoc.ErrUnsupported
	ErrEncrypted           = pdfdoc.ErrEncrypted
	ErrWrongPassword       = pdfdoc.ErrWrongPassword
	ErrInvalidSelection    = pdfdoc.ErrInvalidSelection
	ErrSelectionOutOfRange = pdfdoc.ErrSelectionOutOfRange
	ErrAttachmentNotFound  = pdfdoc.ErrAttachmentNotFound
	ErrNoBookmark          = pdfdoc.ErrNoBookmark
	ErrTextLimit           = pdfdoc.ErrTextLimit
	ErrInvalidPageLabel    = pdfdoc.ErrInvalidPageLabel
	ErrScrubIncomplete     = pdfdoc.ErrScrubIncomplete
	ErrRepairNoPages       = pdfdoc.ErrRepairNoPages
	ErrRepairEncrypted     = pdfdoc.ErrRepairEncrypted
)

// ParseXMP parses an XMP metadata packet into its common fields and PDF/A
// claim while preserving the raw XML and reporting malformed or oversized
// input as structured warnings.
func ParseXMP(raw []byte) XMPMetadata { return pdfdoc.ParseXMP(raw) }

// DefaultPermissions returns permissions that allow every operation.
func DefaultPermissions() Permissions { return pdfcore.DefaultPermissions() }

// Options configures Open and OpenFile.
type Options struct {
	Password string
	Repair   bool
}

// Option mutates Options.
type Option func(*Options)

// WithPassword supplies the user or owner password for an encrypted PDF.
func WithPassword(password string) Option {
	return func(o *Options) { o.Password = password }
}

// WithRepair enables bounded recovery from damaged PDFs: truncated files,
// broken or missing startxref/xref tables, corrupt xref or object streams,
// incorrect stream /Length values and missing trailers. Recovery counts and
// warnings are exposed by Document.RepairReport; repaired documents with zero
// recoverable pages return ErrRepairNoPages.
func WithRepair(repair bool) Option {
	return func(o *Options) { o.Repair = repair }
}

func resolveOptions(opts []Option) Options {
	var options Options
	for _, opt := range opts {
		if opt != nil {
			opt(&options)
		}
	}
	return options
}

// Open parses a PDF document from memory.
func Open(data []byte, opts ...Option) (*Document, error) {
	options := resolveOptions(opts)
	return pdfdoc.Open(data, pdfdoc.OpenOptions{Password: options.Password, Repair: options.Repair})
}

// OpenReader reads and parses a PDF document from r.
func OpenReader(r io.Reader, opts ...Option) (*Document, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return Open(data, opts...)
}

// OpenFile opens a PDF document from disk.
func OpenFile(path string, opts ...Option) (*Document, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Open(data, opts...)
}

// New creates an empty PDF document.
func New() *Document { return pdfdoc.New() }

// Merge combines documents in order into a new document.
func Merge(docs []*Document) (*Document, error) { return pdfdoc.Merge(docs) }

// MergeWithReport behaves like Merge and also returns the structured operation
// report describing preserved and dropped catalog structures.
func MergeWithReport(docs []*Document) (*Document, OperationReport, error) {
	return pdfdoc.MergeWithReport(docs)
}

// MergeWithRanges merges documents using one page selection per input.
func MergeWithRanges(docs []*Document, ranges []string) (*Document, error) {
	return pdfdoc.MergeWithRanges(docs, ranges)
}

// MergeWithRangesWithReport behaves like MergeWithRanges and also returns the
// structured operation report.
func MergeWithRangesWithReport(docs []*Document, ranges []string) (*Document, OperationReport, error) {
	return pdfdoc.MergeWithRangesWithReport(docs, ranges)
}

// MergeFiles opens and merges PDF files. The first file's metadata is kept.
func MergeFiles(paths []string, opts ...Option) (*Document, error) {
	doc, _, err := MergeFilesWithReport(paths, opts...)
	return doc, err
}

// MergeFilesWithReport opens and merges PDF files and returns the operation
// report.
func MergeFilesWithReport(paths []string, opts ...Option) (*Document, OperationReport, error) {
	docs := make([]*Document, 0, len(paths))
	for _, path := range paths {
		doc, err := OpenFile(path, opts...)
		if err != nil {
			return nil, OperationReport{}, err
		}
		docs = append(docs, doc)
	}
	return pdfdoc.MergeWithReport(docs)
}

// ParsePageSelection resolves a page selection expression.
func ParsePageSelection(spec string, pageCount int) ([]int, error) {
	return pdfdoc.ParsePageSelection(spec, pageCount)
}

// ParsePageSelectionLenient clamps out-of-range pages instead of rejecting them.
func ParsePageSelectionLenient(spec string, pageCount int) ([]int, error) {
	return pdfdoc.ParsePageSelectionLenient(spec, pageCount)
}

// ParseReorderOrder parses a permutation of all page numbers.
func ParseReorderOrder(spec string, pageCount int) ([]int, error) {
	return pdfdoc.ParseReorderOrder(spec, pageCount)
}

// ParseSplitRanges parses comma-separated inclusive page ranges.
func ParseSplitRanges(spec string, pageCount int) ([][2]int, error) {
	return pdfdoc.ParseSplitRanges(spec, pageCount)
}

// NUpExpectedPageCount reports the output page count for an imposition run.
func NUpExpectedPageCount(pageCount, perSheet int, booklet bool) int {
	return pdfdoc.NUpExpectedPageCount(pageCount, perSheet, booklet)
}

// NUpPaperDimensions returns the point dimensions of a standard paper size.
func NUpPaperDimensions(paper, orientation string) (float64, float64, bool) {
	return pdfdoc.NUpPaperDimensions(paper, orientation)
}

// ParseFormJSONValues decodes a pdfcpu-compatible form JSON document.
func ParseFormJSONValues(raw []byte) (map[string]any, error) {
	return pdfdoc.ParseFormJSONValues(raw)
}

// ErrIsEncrypted reports whether err indicates an encrypted document.
func ErrIsEncrypted(err error) bool { return errors.Is(err, ErrEncrypted) }
