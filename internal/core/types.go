package core

import "fmt"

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
