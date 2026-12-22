package pdfdoc

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"regexp"
	"strings"

	pdfimage "github.com/IvanDec0/go-pdfgen/internal/image"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// ExtractedImage is an image XObject found in the document.
type ExtractedImage struct {
	Page             int
	Name             string
	Width            int
	Height           int
	Format           string
	ColorSpace       string
	BitsPerComponent int
	Data             []byte
}

// embedImage converts encoded image bytes into a PDF image XObject and returns
// its reference plus its pixel dimensions.
func (d *Document) embedImage(data []byte) (pdfcore.Ref, int, int, error) {
	img, err := pdfimage.LoadBytes(data, "", false)
	if err != nil {
		return pdfcore.Ref{}, 0, 0, err
	}
	dict := pdfcore.Dict{
		"Type":             pdfcore.Name("XObject"),
		"Subtype":          pdfcore.Name("Image"),
		"Width":            pdfcore.Int(img.Width),
		"Height":           pdfcore.Int(img.Height),
		"ColorSpace":       pdfcore.Name(img.ColorSpace),
		"BitsPerComponent": pdfcore.Int(img.BitsPerComponent),
		"Filter":           pdfcore.Name(img.Filter),
	}
	if img.Decode != "" {
		if parsed, err := pdfcore.ParseObject([]byte(img.Decode)); err == nil {
			dict["Decode"] = parsed
		}
	}
	if img.SMask != nil {
		maskDict := pdfcore.Dict{
			"Type":             pdfcore.Name("XObject"),
			"Subtype":          pdfcore.Name("Image"),
			"Width":            pdfcore.Int(img.SMask.Width),
			"Height":           pdfcore.Int(img.SMask.Height),
			"ColorSpace":       pdfcore.Name("DeviceGray"),
			"BitsPerComponent": pdfcore.Int(8),
			"Filter":           pdfcore.Name("FlateDecode"),
		}
		maskRef := d.file.AddObject(&pdfcore.Stream{Dict: maskDict, Data: img.SMask.Data})
		dict["SMask"] = maskRef
	}
	ref := d.file.AddObject(&pdfcore.Stream{Dict: dict, Data: img.Data})
	return ref, img.Width, img.Height, nil
}

var xobjectUsePattern = regexp.MustCompile(`/([^\s/<>\[\]()]+)\s+Do\b`)

func xobjectNamesInContent(content []byte) map[string]bool {
	used := make(map[string]bool)
	for _, match := range xobjectUsePattern.FindAllSubmatch(content, -1) {
		if len(match) > 1 {
			used[decodeResourceName(string(match[1]))] = true
		}
	}
	return used
}

func decodeResourceName(name string) string {
	if !strings.Contains(name, "#") {
		return name
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if name[i] == '#' && i+2 < len(name) {
			hi, ok1 := hexNibble(name[i+1])
			lo, ok2 := hexNibble(name[i+2])
			if ok1 && ok2 {
				b.WriteByte(hi<<4 | lo)
				i += 2
				continue
			}
		}
		b.WriteByte(name[i])
	}
	return b.String()
}

func hexNibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// ExtractImages returns every image XObject actually drawn by the document
// pages, including images nested inside Form XObjects.
func (d *Document) ExtractImages() ([]ExtractedImage, error) {
	var out []ExtractedImage
	for pageIndex, page := range d.pages {
		seen := make(map[int]bool)
		content, err := d.pageContent(page)
		if err != nil {
			return nil, err
		}
		used := xobjectNamesInContent(content)
		if err := d.collectImagesFromResources(page.Resources, pageIndex+1, seen, &out, 0, used); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *Document) collectImagesFromResources(resources pdfcore.Dict, page int, seen map[int]bool, out *[]ExtractedImage, depth int, used map[string]bool) error {
	if resources == nil || depth > 16 {
		return nil
	}
	xobjObj, ok := resources.Get("XObject")
	if !ok {
		return nil
	}
	resolved, err := d.file.Resolve(xobjObj)
	if err != nil {
		return err
	}
	xobjects, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil
	}
	// Deterministic order by name.
	names := make([]string, 0, len(xobjects))
	for name := range xobjects {
		names = append(names, name)
	}
	sortStrings(names)
	for _, name := range names {
		if depth == 0 && used != nil && !used[name] {
			continue
		}
		entry := xobjects[name]
		refNum := 0
		if ref, ok := entry.(pdfcore.Ref); ok {
			if seen[ref.Num] {
				continue
			}
			seen[ref.Num] = true
			refNum = ref.Num
		}
		streamObj, err := d.file.Resolve(entry)
		if err != nil {
			continue
		}
		stream, ok := streamObj.(*pdfcore.Stream)
		if !ok {
			continue
		}
		subtype, _ := stream.Dict.NameValue("Subtype")
		switch subtype {
		case "Image":
			extracted, err := d.extractImageStream(page, name, stream)
			if err != nil {
				continue
			}
			*out = append(*out, extracted)
		case "Form":
			if formResObj, ok := stream.Dict.Get("Resources"); ok {
				if resolvedRes, err := d.file.Resolve(formResObj); err == nil {
					if formRes, ok := resolvedRes.(pdfcore.Dict); ok {
						if err := d.collectImagesFromResources(formRes, page, seen, out, depth+1, nil); err != nil {
							return err
						}
					}
				}
			}
		}
		_ = refNum
	}
	return nil
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

func (d *Document) extractImageStream(page int, name string, stream *pdfcore.Stream) (ExtractedImage, error) {
	width, _ := stream.Dict.IntValue("Width")
	height, _ := stream.Dict.IntValue("Height")
	colorSpace, _ := stream.Dict.NameValue("ColorSpace")
	bpc, _ := stream.Dict.IntValue("BitsPerComponent")
	filter := ""
	if filterObj, ok := stream.Dict.Get("Filter"); ok {
		if resolved, err := d.file.Resolve(filterObj); err == nil {
			switch value := resolved.(type) {
			case pdfcore.Name:
				filter = string(value)
			case pdfcore.Array:
				if len(value) > 0 {
					if first, ok := value[0].(pdfcore.Name); ok {
						filter = string(first)
					}
				}
			}
		}
	}
	result := ExtractedImage{
		Page:             page,
		Name:             name,
		Width:            int(width),
		Height:           int(height),
		ColorSpace:       colorSpace,
		BitsPerComponent: int(bpc),
	}
	decoded, err := d.file.DecodeStream(stream)
	if err != nil {
		return result, err
	}
	switch filter {
	case "DCTDecode", "DCT":
		result.Format = "jpg"
		result.Data = decoded
		return result, nil
	case "JPXDecode":
		result.Format = "jp2"
		result.Data = decoded
		return result, nil
	}
	// Decode raw samples into a PNG so callers get a portable image.
	rgba, err := d.decodeImageSamples(stream, decoded, int(width), int(height), colorSpace, int(bpc))
	if err != nil {
		result.Format = "bin"
		result.Data = decoded
		return result, nil
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return result, err
	}
	result.Format = "png"
	result.Data = buf.Bytes()
	return result, nil
}

func (d *Document) decodeImageSamples(stream *pdfcore.Stream, data []byte, width, height int, colorSpace string, bpc int) (image.Image, error) {
	if width <= 0 || height <= 0 {
		return nil, errors.New("pdfdoc: invalid image dimensions")
	}
	var mask []byte
	if maskObj, ok := stream.Dict.Get("SMask"); ok {
		if resolved, err := d.file.Resolve(maskObj); err == nil {
			if maskStream, ok := resolved.(*pdfcore.Stream); ok {
				if decodedMask, err := d.file.DecodeStream(maskStream); err == nil {
					mask = decodedMask
				}
			}
		}
	}
	switch colorSpace {
	case "", "DeviceGray":
		if bpc != 8 {
			return nil, fmt.Errorf("unsupported grayscale depth %d", bpc)
		}
		if len(data) < width*height {
			return nil, errors.New("short grayscale image data")
		}
		img := image.NewNRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				gray := data[y*width+x]
				alpha := byte(255)
				if len(mask) > y*width+x {
					alpha = mask[y*width+x]
				}
				img.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: alpha})
			}
		}
		return img, nil
	case "DeviceRGB":
		if bpc != 8 {
			return nil, fmt.Errorf("unsupported RGB depth %d", bpc)
		}
		if len(data) < width*height*3 {
			return nil, errors.New("short RGB image data")
		}
		img := image.NewNRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				offset := (y*width + x) * 3
				alpha := byte(255)
				if len(mask) > y*width+x {
					alpha = mask[y*width+x]
				}
				img.SetNRGBA(x, y, color.NRGBA{R: data[offset], G: data[offset+1], B: data[offset+2], A: alpha})
			}
		}
		return img, nil
	case "DeviceCMYK":
		if bpc != 8 {
			return nil, fmt.Errorf("unsupported CMYK depth %d", bpc)
		}
		if len(data) < width*height*4 {
			return nil, errors.New("short CMYK image data")
		}
		img := image.NewNRGBA(image.Rect(0, 0, width, height))
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				offset := (y*width + x) * 4
				c, m, yy, k := data[offset], data[offset+1], data[offset+2], data[offset+3]
				r := byte((int(c) * int(k)) / 255)
				g := byte((int(m) * int(k)) / 255)
				b := byte((int(yy) * int(k)) / 255)
				alpha := byte(255)
				if len(mask) > y*width+x {
					alpha = mask[y*width+x]
				}
				img.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: alpha})
			}
		}
		return img, nil
	default:
		return nil, fmt.Errorf("unsupported color space %s", colorSpace)
	}
}
