package pdfgen

import "github.com/IvanDec0/go-pdfgen/internal/core"

// Unit selects the measurement unit for page geometry and drawing calls.
type Unit = core.Unit

const (
	UnitPoint      Unit = core.UnitPoint
	UnitMillimeter Unit = core.UnitMillimeter
	UnitCentimeter Unit = core.UnitCentimeter
	UnitInch       Unit = core.UnitInch
)

// Orientation selects portrait or landscape pages.
type Orientation = core.Orientation

const (
	Portrait  Orientation = core.Portrait
	Landscape Orientation = core.Landscape
)

// PageFormat identifies a standard page size.
type PageFormat = core.PageFormat

const (
	PageA1      PageFormat = core.PageA1
	PageA2      PageFormat = core.PageA2
	PageA3      PageFormat = core.PageA3
	PageA4      PageFormat = core.PageA4
	PageA5      PageFormat = core.PageA5
	PageA6      PageFormat = core.PageA6
	PageLetter  PageFormat = core.PageLetter
	PageLegal   PageFormat = core.PageLegal
	PageTabloid PageFormat = core.PageTabloid
)

// PageSize is retained as a descriptive alias for PageFormat.
type PageSize = core.PageFormat

const (
	PageSizeA1      PageSize = core.PageA1
	PageSizeA2      PageSize = core.PageA2
	PageSizeA3      PageSize = core.PageA3
	PageSizeA4      PageSize = core.PageA4
	PageSizeA5      PageSize = core.PageA5
	PageSizeA6      PageSize = core.PageA6
	PageSizeLetter  PageSize = core.PageLetter
	PageSizeLegal   PageSize = core.PageLegal
	PageSizeTabloid PageSize = core.PageTabloid
)

// Size is a width/height pair in document units unless stated otherwise.
type Size = core.Size

// Point is a 2D coordinate pair in document units.
type Point = core.Point

// Color is an 8-bit RGB color.
type Color = core.Color

var (
	Black = core.Black
	White = core.White
)

// RGB builds a Color from 8-bit channels.
func RGB(r, g, b uint8) Color { return core.RGB(r, g, b) }

// Align controls cell text alignment.
type Align = core.Align

const (
	AlignLeft    Align = core.AlignLeft
	AlignCenter  Align = core.AlignCenter
	AlignRight   Align = core.AlignRight
	AlignJustify Align = core.AlignJustify
	AlignTop     Align = core.AlignTop
	AlignMiddle  Align = core.AlignMiddle
	AlignBottom  Align = core.AlignBottom
	AlignBase    Align = core.AlignBase
)

// Border selects cell border sides.
type Border = core.Border

const (
	BorderNone   Border = core.BorderNone
	BorderFull   Border = core.BorderFull
	BorderLeft   Border = core.BorderLeft
	BorderTop    Border = core.BorderTop
	BorderRight  Border = core.BorderRight
	BorderBottom Border = core.BorderBottom
)

// LineBreak controls cursor movement after a cell.
type LineBreak = core.LineBreak

const (
	LineBreakRight LineBreak = core.LineBreakRight
	LineBreakNext  LineBreak = core.LineBreakNext
	LineBreakBelow LineBreak = core.LineBreakBelow
)

// PaintStyle selects fill/stroke behavior for shapes and paths.
type PaintStyle = core.PaintStyle

const (
	PaintFill        PaintStyle = core.PaintFill
	PaintStroke      PaintStyle = core.PaintStroke
	PaintFillStroke  PaintStyle = core.PaintFillStroke
	PaintCloseStroke PaintStyle = core.PaintCloseStroke
	PaintFillEvenOdd PaintStyle = core.PaintFillEvenOdd
	PaintBoth        PaintStyle = core.PaintBoth
)

// LineCap selects the PDF line cap style.
type LineCap = core.LineCap

const (
	LineCapButt   LineCap = core.LineCapButt
	LineCapRound  LineCap = core.LineCapRound
	LineCapSquare LineCap = core.LineCapSquare
)

// LineJoin selects the PDF line join style.
type LineJoin = core.LineJoin

const (
	LineJoinMiter LineJoin = core.LineJoinMiter
	LineJoinRound LineJoin = core.LineJoinRound
	LineJoinBevel LineJoin = core.LineJoinBevel
)

// BlendMode names a PDF blend mode.
type BlendMode = core.BlendMode

const (
	BlendNormal     BlendMode = core.BlendNormal
	BlendMultiply   BlendMode = core.BlendMultiply
	BlendScreen     BlendMode = core.BlendScreen
	BlendOverlay    BlendMode = core.BlendOverlay
	BlendDarken     BlendMode = core.BlendDarken
	BlendLighten    BlendMode = core.BlendLighten
	BlendColorDodge BlendMode = core.BlendColorDodge
	BlendColorBurn  BlendMode = core.BlendColorBurn
	BlendHardLight  BlendMode = core.BlendHardLight
	BlendSoftLight  BlendMode = core.BlendSoftLight
	BlendDifference BlendMode = core.BlendDifference
	BlendExclusion  BlendMode = core.BlendExclusion
)

// ImageType names an image encoding accepted by RegisterImage.
type ImageType = core.ImageType

const (
	ImageTypeAuto ImageType = core.ImageTypeAuto
	ImageTypeJPEG ImageType = core.ImageTypeJPEG
	ImageTypePNG  ImageType = core.ImageTypePNG
	ImageTypeGIF  ImageType = core.ImageTypeGIF
)

// ImageOptions controls image parsing and placement.
type ImageOptions = core.ImageOptions

// CellOptions controls CellFormat.
type CellOptions = core.CellOptions

// MultiCellOptions controls MultiCell.
type MultiCellOptions = core.MultiCellOptions

// TableColumn configures one table column.
type TableColumn = core.TableColumn

// TableStyle configures table typography, fills and borders.
type TableStyle = core.TableStyle

// TableOptions controls Table.
type TableOptions = core.TableOptions

// DefaultTableStyle returns the default table appearance.
func DefaultTableStyle() TableStyle { return core.DefaultTableStyle() }

// AnnotationType names a supported PDF annotation subtype.
type AnnotationType = core.AnnotationType

const (
	AnnotationText           AnnotationType = core.AnnotationText
	AnnotationFreeText       AnnotationType = core.AnnotationFreeText
	AnnotationHighlight      AnnotationType = core.AnnotationHighlight
	AnnotationUnderline      AnnotationType = core.AnnotationUnderline
	AnnotationStrikeOut      AnnotationType = core.AnnotationStrikeOut
	AnnotationSquiggly       AnnotationType = core.AnnotationSquiggly
	AnnotationStamp          AnnotationType = core.AnnotationStamp
	AnnotationFileAttachment AnnotationType = core.AnnotationFileAttachment
	AnnotationSquare         AnnotationType = core.AnnotationSquare
	AnnotationCircle         AnnotationType = core.AnnotationCircle
)

// Annotation describes a page annotation placed with AddAnnotation.
type Annotation = core.Annotation

// Attachment describes a document-level embedded file.
type Attachment = core.Attachment

// GradientKind selects linear (axial) or radial gradient shading.
type GradientKind = core.GradientKind

const (
	GradientLinear GradientKind = core.GradientLinear
	GradientRadial GradientKind = core.GradientRadial
)

// GradientStop is a color stop in a gradient.
type GradientStop = core.GradientStop

// Gradient describes a linear or radial gradient shading.
type Gradient = core.Gradient

// BarcodeOptions configures Code128 barcode rendering.
type BarcodeOptions = core.BarcodeOptions

// FormFieldType selects an AcroForm field kind.
type FormFieldType = core.FormFieldType

const (
	FormFieldText     FormFieldType = core.FormFieldText
	FormFieldCheckbox FormFieldType = core.FormFieldCheckbox
	FormFieldRadio    FormFieldType = core.FormFieldRadio
	FormFieldDropdown FormFieldType = core.FormFieldDropdown
	FormFieldListBox  FormFieldType = core.FormFieldListBox
)

// FormField describes an interactive AcroForm field.
type FormField = core.FormField

// EncryptionAlgorithm selects the standard security handler cipher.
type EncryptionAlgorithm = core.EncryptionAlgorithm

const (
	EncryptionAES128  EncryptionAlgorithm = core.EncryptionAES128
	EncryptionRC4_128 EncryptionAlgorithm = core.EncryptionRC4_128
)

// Permissions controls what users may do with an encrypted PDF.
type Permissions = core.Permissions

// DefaultPermissions returns permissions allowing every operation.
func DefaultPermissions() Permissions { return core.DefaultPermissions() }

// EncryptionOptions configures standard PDF encryption.
type EncryptionOptions = core.EncryptionOptions

// FontDescriptor exposes font metrics in 1000-unit glyph space.
type FontDescriptor = core.FontDescriptor

// Metadata holds document info dictionary fields.
type Metadata = core.Metadata

// Margins contains left, top and right margins in document units.
type Margins = core.Margins

// Config is the configuration consumed by New.
type Config = core.Config

// Option customizes a Document during New.
type Option = core.Option

// TextRenderMode selects how text is painted.
type TextRenderMode = core.TextRenderMode

const (
	TextRenderFill           TextRenderMode = core.TextRenderFill
	TextRenderStroke         TextRenderMode = core.TextRenderStroke
	TextRenderFillStroke     TextRenderMode = core.TextRenderFillStroke
	TextRenderInvisible      TextRenderMode = core.TextRenderInvisible
	TextRenderFillClip       TextRenderMode = core.TextRenderFillClip
	TextRenderStrokeClip     TextRenderMode = core.TextRenderStrokeClip
	TextRenderFillStrokeClip TextRenderMode = core.TextRenderFillStrokeClip
	TextRenderClip           TextRenderMode = core.TextRenderClip
)

// PageLayout names the PDF viewer page layout preference.
type PageLayout = core.PageLayout

const (
	PageLayoutSinglePage     PageLayout = core.PageLayoutSinglePage
	PageLayoutOneColumn      PageLayout = core.PageLayoutOneColumn
	PageLayoutTwoColumnLeft  PageLayout = core.PageLayoutTwoColumnLeft
	PageLayoutTwoColumnRight PageLayout = core.PageLayoutTwoColumnRight
	PageLayoutTwoPageLeft    PageLayout = core.PageLayoutTwoPageLeft
	PageLayoutTwoPageRight   PageLayout = core.PageLayoutTwoPageRight
)

// PageMode names the PDF viewer initial page mode.
type PageMode = core.PageMode

const (
	PageModeUseNone        PageMode = core.PageModeUseNone
	PageModeUseOutlines    PageMode = core.PageModeUseOutlines
	PageModeUseThumbs      PageMode = core.PageModeUseThumbs
	PageModeFullScreen     PageMode = core.PageModeFullScreen
	PageModeUseOC          PageMode = core.PageModeUseOC
	PageModeUseAttachments PageMode = core.PageModeUseAttachments
)

// ViewerPreferences controls catalog viewer preferences.
type ViewerPreferences = core.ViewerPreferences

// ParsePageFormat resolves a standard page format name case-insensitively.
func ParsePageFormat(name string) (PageFormat, bool) { return core.ParsePageFormat(name) }

// StandardSize returns a standard page format's portrait dimensions in PDF
// points.
func StandardSize(format PageFormat) (Size, bool) { return core.StandardSize(format) }

// DefaultConfig returns library defaults.
func DefaultConfig() Config { return core.DefaultConfig() }

// WithUnit selects the document unit (default millimetres).
func WithUnit(unit Unit) Option { return core.WithUnit(unit) }

// WithOrientation selects the default orientation (default portrait).
func WithOrientation(orientation Orientation) Option {
	return core.WithOrientation(orientation)
}

// WithPageFormat selects a standard page format (default A4).
func WithPageFormat(format PageFormat) Option { return core.WithPageFormat(format) }

// WithCustomSize selects a custom portrait page size in the configured unit.
func WithCustomSize(width, height float64) Option {
	return core.WithCustomSize(width, height)
}

// WithMargins sets left, top and right margins in document units.
func WithMargins(left, top, right float64) Option {
	return core.WithMargins(left, top, right)
}

// WithAutoPageBreak enables or disables automatic page breaks.
func WithAutoPageBreak(enabled bool, bottomMargin float64) Option {
	return core.WithAutoPageBreak(enabled, bottomMargin)
}

// WithCompression enables or disables Flate compression (default enabled).
func WithCompression(enabled bool) Option { return core.WithCompression(enabled) }

// WithMetadata supplies initial document metadata.
func WithMetadata(meta Metadata) Option { return core.WithMetadata(meta) }

// WithDeterministicOutput fixes timestamps for reproducible output bytes.
func WithDeterministicOutput(enabled bool) Option {
	return core.WithDeterministicOutput(enabled)
}

// WithEncryption enables standard PDF encryption with the given passwords,
// algorithm and permissions.
func WithEncryption(opts EncryptionOptions) Option { return core.WithEncryption(opts) }
