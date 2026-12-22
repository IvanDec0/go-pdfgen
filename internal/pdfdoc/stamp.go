package pdfdoc

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	pdffont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Stamp modes.
const (
	StampModePageNumbers = "pageNumbers"
	StampModeBates       = "bates"
	StampModeWatermark   = "watermark"
	StampModeImageStamp  = "imageStamp"
)

// StampOptions configures one stamping pass.
type StampOptions struct {
	Mode          string
	PageSelection string

	Anchor   string
	FontSize float64
	Color    string
	Opacity  float64
	Margin   float64

	// Page numbers
	TextFormat  string
	StartNumber int

	// Bates numbering
	Prefix    string
	Suffix    string
	Separator string
	Padding   int

	// Watermark / image stamp
	Text      string
	ImageData []byte
	Rotation  float64
	Diagonal  bool
	Repeat    bool
	OnTop     bool

	// Image stamp normalized placement
	X     float64
	Y     float64
	Scale float64
}

// Stamp applies one stamping request and returns the number of stamped pages.
// firstNumber is the Bates sequence start for the first selected page; when it
// is zero, opts.StartNumber is used.
func (d *Document) Stamp(opts StampOptions, firstNumber int) (int, error) {
	if opts.Mode == "" {
		return 0, errors.New("pdfdoc: stamp mode is required")
	}
	if opts.FontSize <= 0 {
		opts.FontSize = 12
	}
	if opts.Opacity <= 0 {
		opts.Opacity = 1
	}
	if opts.Opacity > 1 || math.IsNaN(opts.Opacity) {
		return 0, errors.New("pdfdoc: stamp opacity must be between 0 and 1")
	}
	color, err := parseHexColor(opts.Color)
	if err != nil {
		return 0, err
	}
	anchor, err := parseAnchor(opts.Anchor)
	if err != nil {
		return 0, err
	}
	pages, err := ParsePageSelection(opts.PageSelection, d.PageCount())
	if err != nil {
		return 0, err
	}
	if len(pages) == 0 {
		return 0, nil
	}
	pageCount := d.PageCount()

	switch opts.Mode {
	case StampModePageNumbers, StampModeBates, StampModeWatermark, StampModeImageStamp:
	default:
		return 0, fmt.Errorf("pdfdoc: unsupported stamp mode %q", opts.Mode)
	}

	if opts.Mode == StampModePageNumbers {
		if opts.TextFormat == "" {
			return 0, errors.New("pdfdoc: stamp text format is required")
		}
		if opts.StartNumber < 1 {
			opts.StartNumber = 1
		}
	}
	if opts.Mode == StampModeBates {
		if opts.Padding <= 0 {
			opts.Padding = 6
		}
		if opts.Separator == "" {
			opts.Separator = "-"
		}
		if opts.StartNumber < 1 {
			opts.StartNumber = 1
		}
	}
	if opts.Mode == StampModeWatermark && len(opts.ImageData) == 0 && strings.TrimSpace(opts.Text) == "" {
		return 0, errors.New("pdfdoc: watermark requires text or image data")
	}
	if opts.Mode == StampModeImageStamp && len(opts.ImageData) == 0 {
		return 0, errors.New("pdfdoc: image stamp requires image data")
	}

	sequence := firstNumber
	if sequence < 1 {
		sequence = opts.StartNumber
	}

	for index, pageNumber := range pages {
		page, err := d.Page(pageNumber)
		if err != nil {
			return 0, err
		}
		number := opts.StartNumber + index
		if opts.Mode == StampModeBates {
			number = sequence + index
		}
		var content string
		switch opts.Mode {
		case StampModePageNumbers:
			text := stampPageNumberText(opts.TextFormat, number, pageCount)
			content, err = d.textStampContent(page, text, anchor, color, opts, 0)
		case StampModeBates:
			text := stampBatesText(opts, number)
			content, err = d.textStampContent(page, text, anchor, color, opts, 0)
		case StampModeWatermark:
			if len(opts.ImageData) > 0 {
				content, err = d.imageStampContent(page, opts.ImageData, color, opts, true)
			} else {
				content, err = d.textWatermarkContent(page, opts.Text, color, opts)
			}
		case StampModeImageStamp:
			content, err = d.imageStampContent(page, opts.ImageData, color, opts, false)
		}
		if err != nil {
			return 0, err
		}
		if content == "" {
			continue
		}
		content = "/Artifact BMC\n" + content + "\nEMC\n"
		if err := d.appendContent(page, []byte(content), opts.OnTop); err != nil {
			return 0, err
		}
	}
	return len(pages), nil
}

func stampPageNumberText(format string, number, pageCount int) string {
	text := strings.ReplaceAll(format, "%p", strconv.Itoa(number))
	return strings.ReplaceAll(text, "%P", strconv.Itoa(pageCount))
}

func stampBatesText(opts StampOptions, number int) string {
	padded := strconv.Itoa(number)
	if len(padded) < opts.Padding {
		padded = strings.Repeat("0", opts.Padding-len(padded)) + padded
	}
	var builder strings.Builder
	if opts.Prefix != "" {
		builder.WriteString(opts.Prefix)
		builder.WriteString(opts.Separator)
	}
	builder.WriteString(padded)
	if opts.Suffix != "" {
		builder.WriteString(opts.Separator)
		builder.WriteString(opts.Suffix)
	}
	return builder.String()
}

type anchorKind int

const (
	anchorTopLeft anchorKind = iota
	anchorTopCenter
	anchorTopRight
	anchorLeft
	anchorCenter
	anchorRight
	anchorBottomLeft
	anchorBottomCenter
	anchorBottomRight
)

func parseAnchor(value string) (anchorKind, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	normalized = strings.ReplaceAll(normalized, "-", "")
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, " ", "")
	switch normalized {
	case "", "c", "center", "centre", "middle":
		return anchorCenter, nil
	case "tl", "topleft":
		return anchorTopLeft, nil
	case "tc", "top", "topcenter", "topcentre":
		return anchorTopCenter, nil
	case "tr", "topright":
		return anchorTopRight, nil
	case "l", "left":
		return anchorLeft, nil
	case "r", "right":
		return anchorRight, nil
	case "bl", "bottomleft":
		return anchorBottomLeft, nil
	case "bc", "bottom", "bottomcenter", "bottomcentre":
		return anchorBottomCenter, nil
	case "br", "bottomright":
		return anchorBottomRight, nil
	default:
		return anchorCenter, fmt.Errorf("pdfdoc: invalid anchor %q", value)
	}
}

func parseHexColor(value string) ([3]float64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return [3]float64{0, 0, 0}, nil
	}
	switch strings.ToLower(value) {
	case "black":
		return [3]float64{0, 0, 0}, nil
	case "white":
		return [3]float64{1, 1, 1}, nil
	case "red":
		return [3]float64{1, 0, 0}, nil
	case "green":
		return [3]float64{0, 0.5, 0}, nil
	case "blue":
		return [3]float64{0, 0, 1}, nil
	case "gray", "grey":
		return [3]float64{0.5, 0.5, 0.5}, nil
	}
	if !strings.HasPrefix(value, "#") {
		return [3]float64{}, fmt.Errorf("pdfdoc: invalid color %q", value)
	}
	hexPart := value[1:]
	if len(hexPart) == 3 {
		hexPart = string([]byte{hexPart[0], hexPart[0], hexPart[1], hexPart[1], hexPart[2], hexPart[2]})
	}
	if len(hexPart) != 6 {
		return [3]float64{}, fmt.Errorf("pdfdoc: invalid color %q", value)
	}
	parsePair := func(text string) (float64, error) {
		v, err := strconv.ParseUint(text, 16, 8)
		if err != nil {
			return 0, err
		}
		return float64(v) / 255, nil
	}
	r, err1 := parsePair(hexPart[0:2])
	g, err2 := parsePair(hexPart[2:4])
	b, err3 := parsePair(hexPart[4:6])
	if err1 != nil || err2 != nil || err3 != nil {
		return [3]float64{}, fmt.Errorf("pdfdoc: invalid color %q", value)
	}
	return [3]float64{r, g, b}, nil
}

func textWidth(text string, fontSize float64) float64 {
	if face, ok := pdffont.CoreFaceFor("Helvetica", ""); ok {
		return float64(face.Width(text)) / 1000 * fontSize
	}
	return float64(len(text)) * fontSize * 0.5
}

func stampDisplaySpace(page *Page) (Rect, string, string) {
	box := page.MediaBox
	x0, y0 := minFloat(box.X1, box.X2), minFloat(box.Y1, box.Y2)
	width, height := box.Width(), box.Height()
	switch normalizeRotation(page.Rotation) {
	case 90:
		matrix := fmt.Sprintf("0 1 -1 0 %s %s cm\n", pdfcore.FormatReal(x0+width), pdfcore.FormatReal(y0))
		return Rect{X1: 0, Y1: 0, X2: height, Y2: width}, "q " + matrix, "Q\n"
	case 180:
		matrix := fmt.Sprintf("-1 0 0 -1 %s %s cm\n", pdfcore.FormatReal(x0+width), pdfcore.FormatReal(y0+height))
		return Rect{X1: 0, Y1: 0, X2: width, Y2: height}, "q " + matrix, "Q\n"
	case 270:
		matrix := fmt.Sprintf("0 -1 1 0 %s %s cm\n", pdfcore.FormatReal(x0), pdfcore.FormatReal(y0+height))
		return Rect{X1: 0, Y1: 0, X2: height, Y2: width}, "q " + matrix, "Q\n"
	default:
		return Rect{X1: x0, Y1: y0, X2: x0 + width, Y2: y0 + height}, "", ""
	}
}

func (d *Document) textStampContent(page *Page, text string, anchor anchorKind, color [3]float64, opts StampOptions, rotation float64) (string, error) {
	fontName, err := d.addTextFont(page, "Helvetica")
	if err != nil {
		return "", err
	}
	box, wrap, unwrap := stampDisplaySpace(page)
	x0, y0 := minFloat(box.X1, box.X2), minFloat(box.Y1, box.Y2)
	width, height := box.Width(), box.Height()
	fontSize := opts.FontSize
	textW := textWidth(text, fontSize)
	margin := opts.Margin

	var x, y float64
	switch anchor {
	case anchorTopLeft:
		x = x0 + margin
		y = y0 + height - fontSize - margin
	case anchorTopCenter:
		x = x0 + (width-textW)/2
		y = y0 + height - fontSize - margin
	case anchorTopRight:
		x = x0 + width - textW - margin
		y = y0 + height - fontSize - margin
	case anchorLeft:
		x = x0 + margin
		y = y0 + (height-fontSize)/2
	case anchorCenter:
		x = x0 + (width-textW)/2
		y = y0 + (height-fontSize)/2
	case anchorRight:
		x = x0 + width - textW - margin
		y = y0 + (height-fontSize)/2
	case anchorBottomLeft:
		x = x0 + margin
		y = y0 + margin
	case anchorBottomCenter:
		x = x0 + (width-textW)/2
		y = y0 + margin
	case anchorBottomRight:
		x = x0 + width - textW - margin
		y = y0 + margin
	}
	gs := ""
	if opts.Opacity < 1 {
		name, err := d.addExtGState(page, opts.Opacity)
		if err != nil {
			return "", err
		}
		gs = "/" + name + " gs "
	}
	if rotation == 0 {
		return wrap + fmt.Sprintf("q %s%s %s %s rg BT /%s %s Tf %s %s Td %s Tj ET Q\n",
			gs,
			pdfcore.FormatReal(color[0]), pdfcore.FormatReal(color[1]), pdfcore.FormatReal(color[2]),
			fontName, pdfcore.FormatReal(fontSize),
			pdfcore.FormatReal(x), pdfcore.FormatReal(y),
			pdfLiteralString(text)) + unwrap, nil
	}
	radians := rotation * math.Pi / 180
	cos, sin := math.Cos(radians), math.Sin(radians)
	return wrap + fmt.Sprintf("q %s %s %s %s rg %s %s %s %s %s %s cm BT /%s %s Tf 1 0 0 1 0 0 Tm %s Tj ET Q\n",
		gs,
		pdfcore.FormatReal(color[0]), pdfcore.FormatReal(color[1]), pdfcore.FormatReal(color[2]),
		pdfcore.FormatReal(cos), pdfcore.FormatReal(sin), pdfcore.FormatReal(-sin), pdfcore.FormatReal(cos),
		pdfcore.FormatReal(x), pdfcore.FormatReal(y),
		fontName, pdfcore.FormatReal(fontSize),
		pdfLiteralString(text)) + unwrap, nil
}

func (d *Document) textWatermarkContent(page *Page, text string, color [3]float64, opts StampOptions) (string, error) {
	fontName, err := d.addTextFont(page, "Helvetica")
	if err != nil {
		return "", err
	}
	box, wrap, unwrap := stampDisplaySpace(page)
	x0, y0 := minFloat(box.X1, box.X2), minFloat(box.Y1, box.Y2)
	width, height := box.Width(), box.Height()
	fontSize := opts.FontSize
	// Scale the text to roughly half the page width when it would overflow.
	textW := textWidth(text, fontSize)
	if target := width * 0.5; textW > target && textW > 0 {
		fontSize *= target / textW
		textW = textWidth(text, fontSize)
	}
	gs := ""
	if opts.Opacity < 1 {
		name, err := d.addExtGState(page, opts.Opacity)
		if err != nil {
			return "", err
		}
		gs = "/" + name + " gs "
	}
	colorCmd := fmt.Sprintf("%s %s %s rg", pdfcore.FormatReal(color[0]), pdfcore.FormatReal(color[1]), pdfcore.FormatReal(color[2]))
	if opts.Repeat {
		var b strings.Builder
		for row := 0; row < 3; row++ {
			for col := 0; col < 3; col++ {
				cx := x0 + (float64(col)+0.5)/3*width - textW/2
				cy := y0 + (float64(row)+0.5)/3*height - fontSize*0.35
				b.WriteString(fmt.Sprintf("q %s%s BT /%s %s Tf %s %s Td %s Tj ET Q\n",
					gs, colorCmd, fontName, pdfcore.FormatReal(fontSize),
					pdfcore.FormatReal(cx), pdfcore.FormatReal(cy), pdfLiteralString(text)))
			}
		}
		return wrap + b.String() + unwrap, nil
	}
	rotation := opts.Rotation
	if opts.Diagonal {
		rotation = math.Atan2(height, width) * 180 / math.Pi
	}
	cx := x0 + width/2
	cy := y0 + height/2
	radians := rotation * math.Pi / 180
	cos, sin := math.Cos(radians), math.Sin(radians)
	return wrap + fmt.Sprintf("q %s%s %s %s %s %s %s %s cm 1 0 0 1 %s %s cm BT /%s %s Tf 1 0 0 1 0 0 Tm %s Tj ET Q\n",
		gs, colorCmd,
		pdfcore.FormatReal(cos), pdfcore.FormatReal(sin), pdfcore.FormatReal(-sin), pdfcore.FormatReal(cos),
		pdfcore.FormatReal(cx), pdfcore.FormatReal(cy),
		pdfcore.FormatReal(-textW/2), pdfcore.FormatReal(-fontSize*0.35),
		fontName, pdfcore.FormatReal(fontSize),
		pdfLiteralString(text)) + unwrap, nil
}

func (d *Document) imageStampContent(page *Page, imageData []byte, _ [3]float64, opts StampOptions, watermark bool) (string, error) {
	ref, imgW, imgH, err := d.embedImage(imageData)
	if err != nil {
		return "", err
	}
	name, err := d.addXObject(page, ref, "Im")
	if err != nil {
		return "", err
	}
	gs := ""
	if opts.Opacity < 1 {
		gsName, err := d.addExtGState(page, opts.Opacity)
		if err != nil {
			return "", err
		}
		gs = "/" + gsName + " gs "
	}
	box, wrap, unwrap := stampDisplaySpace(page)
	x0, y0 := minFloat(box.X1, box.X2), minFloat(box.Y1, box.Y2)
	width, height := box.Width(), box.Height()
	if imgW <= 0 || imgH <= 0 {
		return "", errors.New("pdfdoc: invalid image dimensions")
	}
	if !watermark {
		scale := opts.Scale
		if scale <= 0 {
			scale = 0.25
		}
		drawW := scale * width
		drawH := drawW * float64(imgH) / float64(imgW)
		x := x0 + opts.X*width
		y := y0 + opts.Y*height
		return wrap + fmt.Sprintf("q %s%s 0 0 %s %s %s cm /%s Do Q\n",
			gs, pdfcore.FormatReal(drawW), pdfcore.FormatReal(drawH),
			pdfcore.FormatReal(x), pdfcore.FormatReal(y), name) + unwrap, nil
	}
	drawW := width * 0.5
	drawH := drawW * float64(imgH) / float64(imgW)
	if drawH > height*0.8 {
		drawH = height * 0.8
		drawW = drawH * float64(imgW) / float64(imgH)
	}
	rotation := opts.Rotation
	if opts.Diagonal {
		rotation = math.Atan2(height, width) * 180 / math.Pi
	}
	cx := x0 + width/2
	cy := y0 + height/2
	radians := rotation * math.Pi / 180
	cos, sin := math.Cos(radians), math.Sin(radians)
	return wrap + fmt.Sprintf("q %s %s %s %s %s %s %s cm 1 0 0 1 %s %s cm %s 0 0 %s 0 0 cm /%s Do Q\n",
		gs,
		pdfcore.FormatReal(cos), pdfcore.FormatReal(sin), pdfcore.FormatReal(-sin), pdfcore.FormatReal(cos),
		pdfcore.FormatReal(cx), pdfcore.FormatReal(cy),
		pdfcore.FormatReal(-drawW/2), pdfcore.FormatReal(-drawH/2),
		pdfcore.FormatReal(drawW), pdfcore.FormatReal(drawH),
		name) + unwrap, nil
}
