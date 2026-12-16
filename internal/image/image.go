// Package image normalizes JPEG, PNG, GIF and Go images into PDF image XObject
// payloads. JPEG data is passed through with DCTDecode; raster formats are
// encoded as FlateDecode RGB/gray plus an optional alpha soft mask.
package image

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
)

// Mask is a grayscale alpha soft mask.
type Mask struct {
	Width, Height int
	Data          []byte // zlib-compressed 8-bit gray samples
}

// Image is a ready-to-write PDF image XObject.
type Image struct {
	Width            int
	Height           int
	DPI              float64
	ColorSpace       string // DeviceGray, DeviceRGB, DeviceCMYK
	BitsPerComponent int
	Filter           string // DCTDecode or FlateDecode
	Data             []byte // encoded stream bytes
	Decode           string // optional - e.g. CMYK Decode array
	SMask            *Mask
	Key              string
}

// LoadBytes inspects and encodes an image buffer. imageType may be empty to
// infer from the magic bytes; accepted values: png, jpeg, jpg, gif.
func LoadBytes(data []byte, imageType string, readDPI bool) (*Image, error) {
	if len(data) == 0 {
		return nil, errors.New("pdfgen: image: empty image data")
	}
	kind := normalizeImageType(imageType)
	if kind == "" {
		kind = sniffImageType(data)
	}
	var (
		img *Image
		err error
	)
	switch kind {
	case "jpg":
		img, err = loadJPEG(data, readDPI)
	case "png":
		img, err = loadPNG(data, readDPI)
	case "gif":
		img, err = loadGIF(data)
	default:
		return nil, fmt.Errorf("pdfgen: image: unsupported image type %q", imageType)
	}
	if err != nil {
		return nil, err
	}
	img.Key = imageKey(img)
	return img, nil
}

// LoadReader reads an image from r and encodes it. The reader is consumed.
func LoadReader(r io.Reader, imageType string, readDPI bool) (*Image, error) {
	if r == nil {
		return nil, errors.New("pdfgen: image: nil reader")
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("pdfgen: image: read: %w", err)
	}
	return LoadBytes(data, imageType, readDPI)
}

// FromImage converts a decoded Go image into a PDF XObject.
func FromImage(src image.Image, dpi float64) (*Image, error) {
	if src == nil {
		return nil, errors.New("pdfgen: image: nil image")
	}
	if dpi <= 0 {
		dpi = 72
	}
	bounds := src.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, errors.New("pdfgen: image: empty bounds")
	}
	if gray, ok := src.(*image.Gray); ok {
		raw := make([]byte, 0, bounds.Dx()*bounds.Dy())
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				raw = append(raw, gray.GrayAt(x, y).Y)
			}
		}
		img := &Image{Width: bounds.Dx(), Height: bounds.Dy(), DPI: dpi, ColorSpace: "DeviceGray", BitsPerComponent: 8, Filter: "FlateDecode", Data: deflate(raw)}
		img.Key = imageKey(img)
		return img, nil
	}
	width, height := bounds.Dx(), bounds.Dy()
	rgb := make([]byte, 0, width*height*3)
	alpha := make([]byte, 0, width*height)
	hasAlpha := false
	switch src := src.(type) {
	case *image.NRGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			row := src.Pix[(y-bounds.Min.Y)*src.Stride : (y-bounds.Min.Y)*src.Stride+width*4]
			for x := 0; x < width; x++ {
				p := row[x*4 : x*4+4]
				rgb = append(rgb, p[0], p[1], p[2])
				alpha = append(alpha, p[3])
				if p[3] != 0xFF {
					hasAlpha = true
				}
			}
		}
	case *image.RGBA:
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			row := src.Pix[(y-bounds.Min.Y)*src.Stride : (y-bounds.Min.Y)*src.Stride+width*4]
			for x := 0; x < width; x++ {
				p := row[x*4 : x*4+4]
				// RGBA is alpha-premultiplied; undo it for PDF samples.
				a := p[3]
				if a == 0 {
					rgb = append(rgb, 0, 0, 0)
				} else if a == 0xFF {
					rgb = append(rgb, p[0], p[1], p[2])
				} else {
					rgb = append(rgb, uint8(int(p[0])*255/int(a)), uint8(int(p[1])*255/int(a)), uint8(int(p[2])*255/int(a)))
				}
				alpha = append(alpha, a)
				if a != 0xFF {
					hasAlpha = true
				}
			}
		}
	default:
		canvas := image.NewNRGBA(bounds)
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				c := color.NRGBAModel.Convert(src.At(x, y)).(color.NRGBA)
				canvas.SetNRGBA(x, y, c)
				rgb = append(rgb, c.R, c.G, c.B)
				alpha = append(alpha, c.A)
				if c.A != 0xFF {
					hasAlpha = true
				}
			}
		}
	}
	out := &Image{
		Width: width, Height: height, DPI: dpi, ColorSpace: "DeviceRGB",
		BitsPerComponent: 8, Filter: "FlateDecode", Data: deflate(rgb),
	}
	if hasAlpha {
		out.SMask = &Mask{Width: width, Height: height, Data: deflate(alpha)}
	}
	out.Key = imageKey(out)
	return out, nil
}

func normalizeImageType(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "jpg", "jpeg":
		return "jpg"
	case "png":
		return "png"
	case "gif":
		return "gif"
	default:
		return ""
	}
}

func sniffImageType(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		return "jpg"
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}):
		return "png"
	case len(data) >= 6 && (bytes.Equal(data[:6], []byte("GIF87a")) || bytes.Equal(data[:6], []byte("GIF89a"))):
		return "gif"
	default:
		return ""
	}
}

func loadJPEG(data []byte, readDPI bool) (*Image, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pdfgen: image: decode JPEG: %w", err)
	}
	out := &Image{Width: cfg.Width, Height: cfg.Height, DPI: 72, BitsPerComponent: 8, Filter: "DCTDecode", Data: data}
	switch cfg.ColorModel {
	case color.GrayModel:
		out.ColorSpace = "DeviceGray"
	case color.YCbCrModel:
		out.ColorSpace = "DeviceRGB"
	case color.CMYKModel:
		out.ColorSpace = "DeviceCMYK"
		out.Decode = "[1 0 1 0 1 0 1 0]"
	default:
		return nil, fmt.Errorf("pdfgen: image: unsupported JPEG color model %T", cfg.ColorModel)
	}
	if readDPI {
		if dpi := jpegDPI(data); dpi > 0 {
			out.DPI = dpi
		}
	}
	return out, nil
}

func jpegDPI(data []byte) float64 {
	if len(data) < 20 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0
	}
	pos := 2
	for pos+4 <= len(data) {
		if data[pos] != 0xFF {
			break
		}
		marker := data[pos+1]
		if marker == 0xDA || marker == 0xD9 {
			break
		}
		length := int(binary.BigEndian.Uint16(data[pos+2 : pos+4]))
		if length < 2 || pos+2+length > len(data) {
			break
		}
		if marker == 0xE0 && length >= 16 && bytes.Equal(data[pos+4:pos+9], []byte("JFIF\x00")) {
			units := data[pos+11]
			x := int(binary.BigEndian.Uint16(data[pos+12 : pos+14]))
			if x > 0 {
				switch units {
				case 1:
					return float64(x)
				case 2:
					return float64(x) * 2.54
				}
			}
		}
		pos += 2 + length
	}
	return 0
}

func loadPNG(data []byte, readDPI bool) (*Image, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pdfgen: image: decode PNG: %w", err)
	}
	dpi := 72.0
	if readDPI {
		if parsed := pngDPI(data); parsed > 0 {
			dpi = parsed
		}
	}
	return FromImage(img, dpi)
}

func pngDPI(data []byte) float64 {
	if len(data) < 8 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1A, '\n'}) {
		return 0
	}
	pos := 8
	for pos+12 <= len(data) {
		length := int(binary.BigEndian.Uint32(data[pos : pos+4]))
		typ := string(data[pos+4 : pos+8])
		if length < 0 || pos+12+length > len(data) {
			break
		}
		chunk := data[pos+8 : pos+8+length]
		if typ == "pHYs" && len(chunk) >= 9 {
			x := binary.BigEndian.Uint32(chunk[0:4])
			y := binary.BigEndian.Uint32(chunk[4:8])
			unit := chunk[8]
			if x == y && x > 0 && unit == 1 {
				return float64(x) * 0.0254
			}
		}
		if typ == "IEND" {
			break
		}
		pos += 12 + length
	}
	return 0
}

func loadGIF(data []byte) (*Image, error) {
	img, err := gif.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("pdfgen: image: decode GIF: %w", err)
	}
	return FromImage(img, 72)
}

// Deflate returns zlib-compressed data. It is exported for image tests.
func Deflate(raw []byte) []byte { return deflate(raw) }

func deflate(raw []byte) []byte {
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	if err != nil {
		return raw
	}
	_, _ = w.Write(raw)
	_ = w.Close()
	return buf.Bytes()
}

func imageKey(img *Image) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%d:%s:%d:%s:%s:", img.Width, img.Height, img.ColorSpace, img.BitsPerComponent, img.Filter, img.Decode)
	h.Write(img.Data)
	if img.SMask != nil {
		fmt.Fprintf(h, ":%d:%d:", img.SMask.Width, img.SMask.Height)
		h.Write(img.SMask.Data)
	}
	return hex.EncodeToString(h.Sum(nil))
}
