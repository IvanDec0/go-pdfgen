package core

import "fmt"

// EncryptionAlgorithm selects the standard security handler cipher. The zero
// value defaults to AES-128.
type EncryptionAlgorithm string

const (
	// EncryptionAES128 uses PDF V4/R4 with AES-128 (AESV2 crypt filter).
	EncryptionAES128 EncryptionAlgorithm = "aes-128"
	// EncryptionRC4_128 uses PDF V2/R3 with 128-bit RC4 for legacy viewers.
	EncryptionRC4_128 EncryptionAlgorithm = "rc4-128"
)

// Permissions controls what users are allowed to do with an encrypted PDF.
// The zero value denies every permission; use DefaultPermissions to allow all.
type Permissions struct {
	Print            bool
	Modify           bool
	Copy             bool
	Annotate         bool
	FillForms        bool
	Accessibility    bool
	Assemble         bool
	HighQualityPrint bool
}

// DefaultPermissions returns permissions that allow every operation.
func DefaultPermissions() Permissions {
	return Permissions{
		Print: true, Modify: true, Copy: true, Annotate: true,
		FillForms: true, Accessibility: true, Assemble: true, HighQualityPrint: true,
	}
}

// EncryptionOptions configures standard PDF encryption. An empty Algorithm
// defaults to EncryptionAES128. A nil Permissions pointer allows all
// permissions; pass a pointer to a Permissions value to restrict them. If
// OwnerPassword is empty, UserPassword is used as the owner password.
type EncryptionOptions struct {
	UserPassword  string
	OwnerPassword string
	Algorithm     EncryptionAlgorithm
	Permissions   *Permissions
}

// Unit is the page measurement unit used by the document API. Font sizes are
// always points, independent of the document unit.
type Unit string

const (
	UnitPoint      Unit = "pt"
	UnitMillimeter Unit = "mm"
	UnitCentimeter Unit = "cm"
	UnitInch       Unit = "in"
)

// Scale returns the number of PDF points in one unit.
func (u Unit) Scale() (float64, bool) {
	switch u {
	case "", UnitMillimeter, "millimeter":
		return 72.0 / 25.4, true
	case UnitPoint, "point", "points":
		return 1, true
	case UnitCentimeter, "centimeter":
		return 72.0 / 2.54, true
	case UnitInch, "inch":
		return 72, true
	default:
		return 0, false
	}
}

// Orientation selects portrait or landscape orientation.
type Orientation string

const (
	Portrait  Orientation = "P"
	Landscape Orientation = "L"
)

// PageFormat names a standard PDF page size.
type PageFormat string

const (
	PageA1      PageFormat = "A1"
	PageA2      PageFormat = "A2"
	PageA3      PageFormat = "A3"
	PageA4      PageFormat = "A4"
	PageA5      PageFormat = "A5"
	PageA6      PageFormat = "A6"
	PageLetter  PageFormat = "Letter"
	PageLegal   PageFormat = "Legal"
	PageTabloid PageFormat = "Tabloid"
)

// standardSizesPoints holds standard PDF point dimensions. Values are
// portrait (width <= height).
var standardSizesPoints = map[PageFormat]Size{
	PageA1:      {1683.78, 2383.94},
	PageA2:      {1190.55, 1683.78},
	PageA3:      {841.89, 1190.55},
	PageA4:      {595.28, 841.89},
	PageA5:      {420.94, 595.28},
	PageA6:      {297.64, 420.94},
	PageLetter:  {612, 792},
	PageLegal:   {612, 1008},
	PageTabloid: {792, 1224},
}

// ParsePageFormat resolves a standard page format name case-insensitively.
func ParsePageFormat(name string) (PageFormat, bool) {
	switch normalizeUpper(name) {
	case "A1":
		return PageA1, true
	case "A2":
		return PageA2, true
	case "A3":
		return PageA3, true
	case "A4":
		return PageA4, true
	case "A5":
		return PageA5, true
	case "A6":
		return PageA6, true
	case "LETTER":
		return PageLetter, true
	case "LEGAL":
		return PageLegal, true
	case "TABLOID":
		return PageTabloid, true
	default:
		return "", false
	}
}

func normalizeUpper(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c != ' ' && c != '\t' && c != '\r' && c != '\n' {
			b = append(b, c)
		}
	}
	return string(b)
}

// StandardSize returns the portrait dimensions of a standard page format in
// PDF points.
func StandardSize(format PageFormat) (Size, bool) {
	if f, ok := ParsePageFormat(string(format)); ok {
		s, ok := standardSizesPoints[f]
		return s, ok
	}
	return Size{}, false
}

// Size is a width/height pair in the document unit unless stated otherwise.
type Size struct {
	Width  float64
	Height float64
}

// Point is a 2D coordinate pair in document units.
type Point struct {
	X, Y float64
}

// Color is an RGB color with 8-bit components.
type Color struct {
	R, G, B uint8
}

var (
	Black = Color{0, 0, 0}
	White = Color{255, 255, 255}
)

// RGB builds a Color from 8-bit components.
func RGB(r, g, b uint8) Color { return Color{R: r, G: g, B: b} }

// Hex returns the lowercase #rrggbb representation.
func (c Color) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Align controls horizontal/vertical cell text alignment using short codes:
// L/C/R/J for horizontal alignment and T/M/B/A for vertical alignment.
type Align string

const (
	AlignLeft    Align = "L"
	AlignCenter  Align = "C"
	AlignRight   Align = "R"
	AlignJustify Align = "J"
	AlignTop     Align = "T"
	AlignMiddle  Align = "M"
	AlignBottom  Align = "B"
	AlignBase    Align = "A"
)

// Border describes cell borders: "" none, "1" full, or a combination of L,T,R,B.
type Border string

const (
	BorderNone   Border = ""
	BorderFull   Border = "1"
	BorderLeft   Border = "L"
	BorderTop    Border = "T"
	BorderRight  Border = "R"
	BorderBottom Border = "B"
)

// LineBreak controls cursor movement after a cell.
type LineBreak int

const (
	LineBreakRight LineBreak = 0
	LineBreakNext  LineBreak = 1
	LineBreakBelow LineBreak = 2
)

// PaintStyle selects fill/stroke painting for shapes and paths.
type PaintStyle string

const (
	PaintFill        PaintStyle = "F"
	PaintStroke      PaintStyle = "D"
	PaintFillStroke  PaintStyle = "FD"
	PaintCloseStroke PaintStyle = "S"
	PaintFillEvenOdd PaintStyle = "f*"
	PaintStrokeClose PaintStyle = "s"
	PaintBoth        PaintStyle = "B"
)

// LineCap selects the PDF line cap style.
type LineCap int

const (
	LineCapButt   LineCap = 0
	LineCapRound  LineCap = 1
	LineCapSquare LineCap = 2
)

// LineJoin selects the PDF line join style.
type LineJoin int

const (
	LineJoinMiter LineJoin = 0
	LineJoinRound LineJoin = 1
	LineJoinBevel LineJoin = 2
)

// BlendMode names a PDF transparency blend mode.
type BlendMode string

const (
	BlendNormal     BlendMode = "Normal"
	BlendMultiply   BlendMode = "Multiply"
	BlendScreen     BlendMode = "Screen"
	BlendOverlay    BlendMode = "Overlay"
	BlendDarken     BlendMode = "Darken"
	BlendLighten    BlendMode = "Lighten"
	BlendColorDodge BlendMode = "ColorDodge"
	BlendColorBurn  BlendMode = "ColorBurn"
	BlendHardLight  BlendMode = "HardLight"
	BlendSoftLight  BlendMode = "SoftLight"
	BlendDifference BlendMode = "Difference"
	BlendExclusion  BlendMode = "Exclusion"
)

// ImageType names an image encoding understood by RegisterImage.
type ImageType string

const (
	ImageTypeAuto ImageType = ""
	ImageTypeJPEG ImageType = "jpg"
	ImageTypePNG  ImageType = "png"
	ImageTypeGIF  ImageType = "gif"
)

// ImageOptions controls image parsing and placement.
type ImageOptions struct {
	// ImageType is png, jpeg/jpg or gif. Empty infers from file extension for
	// files and magic bytes for readers.
	ImageType ImageType
	// ReadDPI reads PNG pHYs / JPEG JFIF density metadata.
	ReadDPI bool
	// AllowNegativePosition preserves negative x coordinates instead of
	// replacing them with the current cursor x.
	AllowNegativePosition bool
}

// CellOptions controls CellFormat.
type CellOptions struct {
	Border    Border
	Align     Align
	Fill      bool
	LineBreak LineBreak
	LinkURL   string
	LinkPage  int // internal page target; 0 means none
	LinkTop   float64
}

// MultiCellOptions controls MultiCell.
type MultiCellOptions struct {
	Border Border
	Align  Align
	Fill   bool
}

// GradientKind selects linear (axial) or radial gradient shading.
type GradientKind string

const (
	GradientLinear GradientKind = "linear"
	GradientRadial GradientKind = "radial"
)

// GradientStop is a color stop in a gradient. Offset is in [0, 1] and stops
// must be strictly increasing, starting at 0 and ending at 1.
type GradientStop struct {
	Offset float64
	Color  Color
}

// Gradient describes a PDF shading used by GradientRect,
// GradientRoundedRect, GradientCircle, GradientEllipse and GradientPolygon.
// For linear gradients X1,Y1 is the start point and X2,Y2 the end point. For
// radial gradients X1,Y1 is the inner circle center with radius R1 and X2,Y2
// the outer circle center with radius R2 (R2 > R1 >= 0). Coordinates and radii
// are in document units from the page's top-left corner. Extend controls
// whether the end colors continue beyond the gradient coordinates.
type Gradient struct {
	Kind   GradientKind
	X1, Y1 float64
	X2, Y2 float64
	R1, R2 float64
	Stops  []GradientStop
	Extend bool
}

// BarcodeOptions configures Code128 barcode rendering. Height is the bar
// height in document units and must be positive. Width is the overall symbol
// width; when zero, ModuleWidth sets the narrow bar width (default about
// 0.33 mm). Width takes precedence when both are set. ShowText draws the
// human-readable data centered below the bars using FontFamily/FontStyle and
// FontSize in points (default 10). Color and TextColor default to black. Quiet
// zones are not included in Width; leave roughly ten modules of clear space
// around the symbol for reliable scanning.
type BarcodeOptions struct {
	Width       float64
	Height      float64
	ModuleWidth float64
	ShowText    bool
	FontFamily  string
	FontStyle   string
	FontSize    float64
	Color       Color
	TextColor   Color
}

// FormFieldType selects an AcroForm field kind.
type FormFieldType string

const (
	FormFieldText     FormFieldType = "text"
	FormFieldCheckbox FormFieldType = "checkbox"
	FormFieldRadio    FormFieldType = "radio"
	FormFieldDropdown FormFieldType = "dropdown"
	FormFieldListBox  FormFieldType = "listbox"
)

// FormField describes an interactive AcroForm field. X, Y, Width and Height
// define the widget rectangle in document units from the page's top-left
// corner. Fields are added to the current page with AddFormField.
//
// Text fields store Value and optionally enable Multiline. Checkbox fields
// are checked when Checked is true and use Option as the export (on) state
// name, defaulting to "Yes". Radio fields with the same Name form one radio
// group; Option is the required export value for each button and Checked marks
// the selected button. Dropdown fields list Options and select Value, which
// must match one of them when non-empty.
//
// FontSize is in points (default 11). FillColor defaults to white,
// BorderColor to a neutral gray and TextColor to black. BorderWidth is in
// document units (default about 0.2 mm). ReadOnly and Required set the
// corresponding field flags.
type FormField struct {
	Name        string
	Type        FormFieldType
	X, Y        float64
	Width       float64
	Height      float64
	Value       string
	Checked     bool
	Option      string
	Options     []string
	Multiline   bool
	Multi       bool
	ReadOnly    bool
	Required    bool
	FontSize    float64
	TextColor   Color
	FillColor   Color
	BorderColor Color
	BorderWidth float64
}

// Attachment describes a file embedded at document level and exposed through
// the /EmbeddedFiles name tree. Name is required and must be unique.
type Attachment struct {
	Name        string
	Description string
	MIMEType    string
	Data        []byte
}

// AnnotationType names a supported PDF annotation subtype.
type AnnotationType string

const (
	AnnotationText           AnnotationType = "Text"
	AnnotationFreeText       AnnotationType = "FreeText"
	AnnotationHighlight      AnnotationType = "Highlight"
	AnnotationUnderline      AnnotationType = "Underline"
	AnnotationStrikeOut      AnnotationType = "StrikeOut"
	AnnotationSquiggly       AnnotationType = "Squiggly"
	AnnotationStamp          AnnotationType = "Stamp"
	AnnotationFileAttachment AnnotationType = "FileAttachment"
	AnnotationSquare         AnnotationType = "Square"
	AnnotationCircle         AnnotationType = "Circle"
)

// Annotation describes an annotation placed on a page. X, Y, Width and Height
// define the annotation rectangle in document units from the page's top-left
// corner. Type selects the PDF subtype and the applicable fields:
//
//   - Text (sticky note): Contents, Title, Subject, Icon (default "Comment"),
//     Color, Opacity and Open control the note and its icon.
//   - FreeText: Contents rendered with FontSize points (default 12), Color as
//     the text color and optional BorderWidth.
//   - Highlight/Underline/StrikeOut/Squiggly: color and opacity for the markup
//     over the rectangle (Color defaults to yellow).
//   - Stamp: Icon names the stamp (default "Draft"), Title/Subject and Color
//     (default red) style its generated appearance.
//   - FileAttachment: FileName and FileData embed a file; Icon selects the
//     attachment icon (default "Paperclip").
//   - Square/Circle: Color draws the border, InteriorColor fills the shape and
//     BorderWidth sets the border width in document units.
//
// Common fields: Title (/T author), Subject (/Subj), Contents and BorderWidth.
// Opacity is 0..1; zero means fully opaque.
type Annotation struct {
	Type     AnnotationType
	X, Y     float64
	Width    float64
	Height   float64
	Contents string
	Title    string
	Subject  string
	Icon     string
	Color    Color
	// InteriorColor fills Square and Circle annotations.
	InteriorColor Color
	// Opacity is the annotation opacity in [0, 1]; zero means opaque.
	Opacity float64
	// Open shows Text annotations expanded.
	Open bool
	// BorderWidth is the annotation border width in document units.
	BorderWidth float64
	// FontSize is the FreeText font size in points (default 12).
	FontSize float64
	// FileName and FileData describe the embedded file of a FileAttachment
	// annotation. FileName is required.
	FileName string
	FileData []byte
}

// TableColumn configures one table column. Width is in document units; a zero
// width shares the remaining table width evenly with the other auto columns.
// Align controls horizontal cell alignment (left when empty).
type TableColumn struct {
	Width float64
	Align Align
}

// TableStyle configures table typography, fills and borders. The zero value
// uses sensible defaults for colors, padding, borders and line height; start
// from DefaultTableStyle to customize selectively.
type TableStyle struct {
	// FontFamily selects the body font family. Empty keeps the current family.
	FontFamily string
	// FontStyle selects the body font style ("", "B", "I", "BI").
	FontStyle string
	// FontSize is the body font size in points. Zero keeps the current size.
	FontSize float64

	// HeaderFontFamily and HeaderFontStyle override the header font. Empty
	// values fall back to the body font family/style. HeaderFontSize zero
	// falls back to the body size.
	HeaderFontFamily string
	HeaderFontStyle  string
	HeaderFontSize   float64

	TextColor       Color
	HeaderTextColor Color

	// HeaderFill is the header background; zero selects a light default tint.
	// Set NoHeaderFill to draw the header without a background.
	HeaderFill   Color
	NoHeaderFill bool

	// RowFill is the body background; zero leaves it transparent.
	RowFill Color
	// Zebra paints alternate data rows (starting with the second row) using
	// ZebraFill (a light default tint when zero).
	Zebra     bool
	ZebraFill Color

	// BorderColor defaults to a neutral gray when zero. BorderWidth is in
	// document units (default about 0.2 mm). Border accepts the same values as
	// cell borders ("1" full grid, or combinations of L,T,R,B); an empty value
	// means a full grid. HideBorders disables all borders.
	BorderColor Color
	BorderWidth float64
	Border      Border
	HideBorders bool

	// Padding is the cell padding in document units on each side (default
	// about 1.5 mm). LineHeight is a multiple of the font size (default 1.25).
	// MinRowHeight is the minimum body/header row height in document units.
	Padding      float64
	LineHeight   float64
	MinRowHeight float64
}

// TableOptions controls Table.
type TableOptions struct {
	// Columns configures per-column widths and horizontal alignment. Missing
	// entries use auto width and left alignment.
	Columns []TableColumn
	// Style customizes table rendering; nil uses DefaultTableStyle.
	Style *TableStyle
	// Width is the total table width in document units. Zero uses the space
	// from the current cursor x to the right margin.
	Width float64
	// RepeatHeader redraws the header row at the top of every new page.
	RepeatHeader bool
}

// DefaultTableStyle returns the default table appearance: bold header with a
// light blue-gray fill, white body rows with subtle zebra striping and a
// neutral grid border.
func DefaultTableStyle() TableStyle {
	return TableStyle{
		TextColor:       Black,
		HeaderTextColor: Black,
		HeaderFill:      RGB(228, 236, 247),
		HeaderFontStyle: "B",
		RowFill:         White,
		Zebra:           true,
		ZebraFill:       RGB(246, 248, 251),
		BorderColor:     RGB(180, 190, 200),
		Border:          BorderFull,
	}
}

// FontDescriptor exposes PDF font metrics in 1000-unit glyph space.
type FontDescriptor struct {
	Ascent             int
	Descent            int
	CapHeight          int
	Flags              int
	ItalicAngle        int
	StemV              int
	MissingWidth       int
	UnderlinePosition  int
	UnderlineThickness int
	BBox               [4]int // XMin, YMin, XMax, YMax
}

// Metadata contains document info dictionary fields.
type Metadata struct {
	Title            string
	Author           string
	Subject          string
	Keywords         string
	Creator          string
	Producer         string
	CreationDate     string
	ModificationDate string
	// Language is an optional BCP-47 tag stored as /Lang in the catalog.
	Language string
	// Custom holds extra info dictionary entries written as text strings.
	Custom map[string]string
}

// TextRenderMode selects how text is painted (PDF Tr operator).
type TextRenderMode int

const (
	TextRenderFill TextRenderMode = iota
	TextRenderStroke
	TextRenderFillStroke
	TextRenderInvisible
	TextRenderFillClip
	TextRenderStrokeClip
	TextRenderFillStrokeClip
	TextRenderClip
)

// PageLayout names the PDF viewer page layout preference.
type PageLayout string

const (
	PageLayoutSinglePage     PageLayout = "SinglePage"
	PageLayoutOneColumn      PageLayout = "OneColumn"
	PageLayoutTwoColumnLeft  PageLayout = "TwoColumnLeft"
	PageLayoutTwoColumnRight PageLayout = "TwoColumnRight"
	PageLayoutTwoPageLeft    PageLayout = "TwoPageLeft"
	PageLayoutTwoPageRight   PageLayout = "TwoPageRight"
)

// PageMode names the PDF viewer initial page mode.
type PageMode string

const (
	PageModeUseNone        PageMode = "UseNone"
	PageModeUseOutlines    PageMode = "UseOutlines"
	PageModeUseThumbs      PageMode = "UseThumbs"
	PageModeFullScreen     PageMode = "FullScreen"
	PageModeUseOC          PageMode = "UseOC"
	PageModeUseAttachments PageMode = "UseAttachments"
)

// ViewerPreferences controls catalog viewer preferences. Zero values leave a
// preference unset (viewer default).
type ViewerPreferences struct {
	HideToolbar           bool
	HideMenubar           bool
	HideWindowUI          bool
	FitWindow             bool
	CenterWindow          bool
	DisplayDocTitle       bool
	NonFullScreenPageMode PageMode
}

// Config is the initial document configuration consumed by New.
type Config struct {
	Unit                Unit
	Orientation         Orientation
	PageFormat          PageFormat
	CustomSize          *Size // portrait dimensions in Unit; overrides PageFormat
	Margins             *Margins
	AutoPageBreak       *bool
	AutoPageBreakMargin *float64
	Compression         bool
	Metadata            Metadata
	Deterministic       bool
	Encryption          *EncryptionOptions
}

// Margins contains page margins in document units.
type Margins struct {
	Left, Top, Right float64
}

// DefaultConfig returns library defaults: A4 portrait, millimetres, 10 mm
// margins, auto page break at 20 mm and Flate compression enabled.
func DefaultConfig() Config {
	auto := true
	return Config{
		Unit:          UnitMillimeter,
		Orientation:   Portrait,
		PageFormat:    PageA4,
		AutoPageBreak: &auto,
		Compression:   true,
	}
}

// Option mutates Config during New.
type Option func(*Config)

// WithUnit sets the document measurement unit.
func WithUnit(unit Unit) Option { return func(c *Config) { c.Unit = unit } }

// WithOrientation sets the default page orientation.
func WithOrientation(orientation Orientation) Option {
	return func(c *Config) { c.Orientation = orientation }
}

// WithPageFormat selects a standard page size.
func WithPageFormat(format PageFormat) Option {
	return func(c *Config) { c.PageFormat = format; c.CustomSize = nil }
}

// WithCustomSize sets a custom portrait page size in the configured unit.
func WithCustomSize(width, height float64) Option {
	return func(c *Config) { c.CustomSize = &Size{Width: width, Height: height} }
}

// WithMargins sets left, top and right margins. The bottom margin is set by
// WithAutoPageBreak.
func WithMargins(left, top, right float64) Option {
	return func(c *Config) { c.Margins = &Margins{Left: left, Top: top, Right: right} }
}

// WithAutoPageBreak enables or disables automatic page breaks.
func WithAutoPageBreak(enabled bool, bottomMargin float64) Option {
	return func(c *Config) {
		c.AutoPageBreak = &enabled
		c.AutoPageBreakMargin = &bottomMargin
	}
}

// WithCompression toggles Flate compression of page/content streams.
func WithCompression(enabled bool) Option { return func(c *Config) { c.Compression = enabled } }

// WithMetadata sets initial document metadata.
func WithMetadata(meta Metadata) Option { return func(c *Config) { c.Metadata = meta } }

// WithDeterministicOutput fixes document timestamps for reproducible bytes
// when no explicit CreationDate/ModificationDate was provided.
func WithDeterministicOutput(enabled bool) Option {
	return func(c *Config) { c.Deterministic = enabled }
}

// WithEncryption enables standard PDF encryption with the given passwords,
// algorithm and permissions.
func WithEncryption(opts EncryptionOptions) Option {
	return func(c *Config) { c.Encryption = &opts }
}
