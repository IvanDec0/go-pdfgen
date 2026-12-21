package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/barcode"
	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

// Code128 renders a Code128 barcode with its top-left corner of the bars at
// (x, y) in document units. Width, Height, ModuleWidth and ShowText are
// controlled by opts. The cursor is not moved. Invalid data or options record
// a typed sticky error and return it.
func (d *Document) Code128(x, y float64, data string, opts core.BarcodeOptions) error {
	if !d.ensurePage("code128") {
		return d.err
	}
	if !finiteNumber(x) || !finiteNumber(y) {
		return d.fail("code128", "barcode position must be finite", core.ErrInvalidOption)
	}
	if !finiteNumber(opts.Height) || opts.Height <= 0 {
		return d.fail("code128", "barcode height must be positive and finite", core.ErrInvalidOption)
	}
	if !validFiniteNonNegative(opts.Width) {
		return d.fail("code128", "barcode width must be finite and non-negative", core.ErrInvalidOption)
	}
	if !validFiniteNonNegative(opts.ModuleWidth) {
		return d.fail("code128", "module width must be finite and non-negative", core.ErrInvalidOption)
	}
	if !finiteNumber(opts.FontSize) || opts.FontSize < 0 {
		return d.fail("code128", "font size must be finite and non-negative", core.ErrInvalidOption)
	}
	bits, err := barcode.EncodeCode128(data)
	if err != nil {
		return d.failErr("code128", fmt.Errorf("%w: %v", core.ErrInvalidOption, err))
	}
	modules := len(bits)
	var moduleWidth float64
	switch {
	case opts.Width > 0:
		moduleWidth = opts.Width / float64(modules)
	case opts.ModuleWidth > 0:
		moduleWidth = opts.ModuleWidth
	default:
		moduleWidth = millimetersToUser(0.33, d.k)
	}
	if moduleWidth <= 0 || !finiteNumber(moduleWidth) {
		return d.fail("code128", "module width must be positive and finite", core.ErrInvalidOption)
	}
	totalWidth := float64(modules) * moduleWidth

	var textFont *fontEntry
	var fontSizePt float64
	if opts.ShowText {
		family := strings.TrimSpace(opts.FontFamily)
		if family == "" {
			family = d.currentFamily
		}
		if family == "" {
			return d.fail("code128", "font family is required to render barcode text", core.ErrInvalidFont)
		}
		entry, fontErr := d.lookupFontEntry(family, opts.FontStyle)
		if fontErr != nil {
			return d.failErr("code128", fontErr)
		}
		textFont = entry
		fontSizePt = opts.FontSize
		if fontSizePt == 0 {
			fontSizePt = 10
		}
	}

	p := d.current
	d.writeGS(p)
	color := opts.Color
	p.writef("%.3f %.3f %.3f rg",
		float64(color.R)/255, float64(color.G)/255, float64(color.B)/255)
	emitBar := func(start, end int) {
		bx := (x + float64(start)*moduleWidth) * d.k
		by := p.heightPt - (y+opts.Height)*d.k
		bw := float64(end-start) * moduleWidth * d.k
		bh := opts.Height * d.k
		p.writef("%s %s %s %s re", pdfobj.Num(bx), pdfobj.Num(by), pdfobj.Num(bw), pdfobj.Num(bh))
	}
	runStart := -1
	for i, bar := range bits {
		if bar && runStart < 0 {
			runStart = i
		} else if !bar && runStart >= 0 {
			emitBar(runStart, i)
			runStart = -1
		}
	}
	if runStart >= 0 {
		emitBar(runStart, len(bits))
	}
	p.writef("f")

	if opts.ShowText {
		fontSizeUser := fontSizePt / d.k
		ascent := 0.75
		if textFont.desc.Ascent > 0 {
			ascent = float64(textFont.desc.Ascent) / 1000
			if ascent <= 0 || ascent > 2 {
				ascent = 0.75
			}
		}
		gap := millimetersToUser(1, d.k)
		baseline := y + opts.Height + gap + ascent*fontSizeUser
		textWidth := d.textWidthUser(data, textFont, fontSizePt, true)
		textX := x + (totalWidth-textWidth)/2
		if math.IsNaN(textX) || textX < x {
			textX = x
		}
		d.drawTextAt(p, textX, baseline, data, textFont, fontSizePt, opts.TextColor)
	}
	return nil
}
