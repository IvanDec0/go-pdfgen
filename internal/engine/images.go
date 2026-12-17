package engine

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	pdfImage "github.com/IvanDec0/go-pdfgen/internal/image"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func (d *Document) registerImageEntry(name string, img *pdfImage.Image) *imageEntry {
	if existing, ok := d.images[name]; ok {
		return existing
	}
	var entry *imageEntry
	for _, candidate := range d.imageOrder {
		if candidate.key == img.Key {
			entry = candidate
			break
		}
	}
	if entry == nil {
		entry = &imageEntry{
			key:          img.Key,
			resourceName: fmt.Sprintf("I%d", len(d.imageOrder)+1),
			data:         img,
		}
		d.imageOrder = append(d.imageOrder, entry)
	}
	d.images[name] = entry
	return entry
}

// RegisterImageOptionsReader registers an image from a reader under imgName.
// The image is embedded only if it is later placed on a page.
func (d *Document) RegisterImageOptionsReader(imgName string, opts core.ImageOptions, r io.Reader) error {
	if !d.ready("register image") {
		return d.err
	}
	imgName = strings.TrimSpace(imgName)
	if imgName == "" {
		return d.fail("register image", "image name is required", core.ErrInvalidImage)
	}
	if _, exists := d.images[imgName]; exists {
		return nil
	}
	if r == nil {
		return d.fail("register image", "nil image reader", core.ErrInvalidImage)
	}
	img, err := pdfImage.LoadReader(r, string(opts.ImageType), opts.ReadDPI)
	if err != nil {
		return d.failErr("register image", classifyImageError(err))
	}
	d.registerImageEntry(imgName, img)
	return nil
}

// RegisterImageBytes registers an image from raw encoded bytes.
func (d *Document) RegisterImageBytes(imgName string, data []byte, opts core.ImageOptions) error {
	return d.RegisterImageOptionsReader(imgName, opts, bytes.NewReader(data))
}

// RegisterImageFile registers an image from a file path, using the path as the
// resource name.
func (d *Document) RegisterImageFile(path string, opts core.ImageOptions) error {
	if !d.ready("register image file") {
		return d.err
	}
	path = strings.TrimSpace(path)
	if path == "" {
		return d.fail("register image file", "path is required", core.ErrInvalidImage)
	}
	if _, exists := d.images[path]; exists {
		return nil
	}
	if opts.ImageType == core.ImageTypeAuto {
		if optsByExt, ok := imageTypeFromPath(path); ok {
			opts.ImageType = optsByExt
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return d.failErr("register image file", fmt.Errorf("%w: %v", core.ErrInvalidImage, err))
	}
	defer f.Close()
	img, err := pdfImage.LoadReader(f, string(opts.ImageType), opts.ReadDPI)
	if err != nil {
		return d.failErr("register image file", classifyImageError(err))
	}
	d.registerImageEntry(path, img)
	return nil
}

func imageTypeFromPath(path string) (core.ImageType, bool) {
	idx := strings.LastIndex(path, ".")
	if idx < 0 || idx == len(path)-1 {
		return "", false
	}
	switch strings.ToLower(path[idx+1:]) {
	case "png":
		return core.ImageTypePNG, true
	case "jpg", "jpeg":
		return core.ImageTypeJPEG, true
	case "gif":
		return core.ImageTypeGIF, true
	default:
		return "", false
	}
}

func classifyImageError(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "unsupported") {
		return fmt.Errorf("%w: %v", core.ErrUnsupportedImage, err)
	}
	return fmt.Errorf("%w: %v", core.ErrInvalidImage, err)
}

// ImageOptions places an image (previously registered or a file path) on the
// current page. If w and h are zero the image is placed at 96 DPI; zero width
// or height preserves aspect ratio. If flow is true the cursor advances by the
// image height and a page break may occur first.
func (d *Document) ImageOptions(imgName string, x, y, w, h float64, flow bool, opts core.ImageOptions) error {
	if !d.ensurePage("image") {
		return d.err
	}
	entry, ok := d.images[imgName]
	if !ok {
		if _, statErr := os.Stat(imgName); statErr == nil {
			if err := d.RegisterImageFile(imgName, opts); err != nil {
				return err
			}
			entry = d.images[imgName]
		}
	}
	if entry == nil {
		return d.fail("image", fmt.Sprintf("image %q is not registered", imgName), core.ErrInvalidImage)
	}
	info := entry.data
	width, height := w, h
	if width == 0 && height == 0 {
		width, height = -96, -96
	}
	if width == -1 {
		width = -info.DPI
	}
	if height == -1 {
		height = -info.DPI
	}
	if width < 0 {
		width = -float64(info.Width) * 72 / width / d.k
	}
	if height < 0 {
		height = -float64(info.Height) * 72 / height / d.k
	}
	if width == 0 {
		width = height * float64(info.Width) / float64(info.Height)
	}
	if height == 0 {
		height = width * float64(info.Height) / float64(info.Width)
	}
	if width <= 0 || height <= 0 || math.IsNaN(width) || math.IsNaN(height) || math.IsInf(width, 0) || math.IsInf(height, 0) {
		return d.fail("image", "image dimensions must be positive finite", core.ErrInvalidOption)
	}
	if flow {
		if d.autoPageBreak && !d.inHeader && !d.inFooter && d.y+height > d.pageBreakTrigger {
			savedX := d.x
			if err := d.addPageSameSize(); err != nil {
				return err
			}
			d.x = savedX
		}
		y = d.y
		d.y += height
	}
	if x < 0 && !opts.AllowNegativePosition {
		x = d.x
	}
	entry.used = true
	p := d.current
	d.writeGS(p)
	p.writef("q %s 0 0 %s %s %s cm /%s Do Q",
		pdfobj.Num(width*d.k), pdfobj.Num(height*d.k), pdfobj.Num(x*d.k),
		pdfobj.Num(p.heightPt-(y+height)*d.k), entry.resourceName)
	return nil
}

// Image is a convenience wrapper around ImageOptions with default options.
func (d *Document) Image(imgName string, x, y, w, h float64, flow bool, opts ...core.ImageOptions) error {
	var imageOpts core.ImageOptions
	if len(opts) > 0 {
		imageOpts = opts[0]
	}
	return d.ImageOptions(imgName, x, y, w, h, flow, imageOpts)
}

// ImageInfo returns the pixel size and DPI of a registered image.
func (d *Document) ImageInfo(name string) (width, height int, dpi float64, ok bool) {
	if d == nil {
		return 0, 0, 0, false
	}
	entry, exists := d.images[name]
	if !exists || entry == nil || entry.data == nil {
		return 0, 0, 0, false
	}
	return entry.data.Width, entry.data.Height, entry.data.DPI, true
}
