package pdfdoc

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type imageColorKind int

const (
	imageGray imageColorKind = iota
	imageRGB
	imageCMYK
	imageIndexed
)

type imageColorInfo struct {
	kind       imageColorKind
	components int
}

type pixelRect struct {
	X0, Y0, X1, Y1 int // top-left origin, X1/Y1 exclusive
}

func resolveImageColorSpace(doc *Document, dict pdfcore.Dict) (imageColorInfo, error) {
	obj, ok := dict.Get("ColorSpace")
	if !ok {
		return imageColorInfo{}, fmt.Errorf("%w: image has no ColorSpace", ErrRedactUnsupported)
	}
	resolved := doc.resolveObject(obj)
	switch value := resolved.(type) {
	case pdfcore.Name:
		switch string(value) {
		case "DeviceGray", "G":
			return imageColorInfo{kind: imageGray, components: 1}, nil
		case "DeviceRGB", "RGB":
			return imageColorInfo{kind: imageRGB, components: 3}, nil
		case "DeviceCMYK", "CMYK":
			return imageColorInfo{kind: imageCMYK, components: 4}, nil
		}
	case pdfcore.Array:
		if len(value) >= 1 {
			first := doc.resolveObject(value[0])
			if name, ok := first.(pdfcore.Name); ok && (name == "Indexed" || name == "I") {
				return imageColorInfo{kind: imageIndexed, components: 1}, nil
			}
		}
	}
	return imageColorInfo{}, fmt.Errorf("%w: unsupported image ColorSpace", ErrRedactUnsupported)
}

func resolveImageFilters(doc *Document, stream *pdfcore.Stream) ([]string, error) {
	obj, ok := stream.Dict.Get("Filter")
	if !ok {
		if alias, ok := stream.Dict.Get("F"); ok {
			obj = alias
		} else {
			return nil, nil
		}
	}
	resolved := doc.resolveObject(obj)
	if resolved == nil || pdfcore.IsNull(resolved) {
		return nil, nil
	}
	var names []string
	switch value := resolved.(type) {
	case pdfcore.Name:
		names = []string{string(value)}
	case pdfcore.Array:
		for _, item := range value {
			item = doc.resolveObject(item)
			name, ok := item.(pdfcore.Name)
			if !ok {
				return nil, fmt.Errorf("%w: invalid image Filter entry", ErrRedactUnsupported)
			}
			names = append(names, string(name))
		}
	default:
		return nil, fmt.Errorf("%w: invalid image Filter entry", ErrRedactUnsupported)
	}
	return names, nil
}

type imageCodec int

const (
	codecRaw imageCodec = iota
	codecFlate
	codecDCT
)

func classifyImageCodec(filters []string) (imageCodec, error) {
	if len(filters) == 0 {
		return codecRaw, nil
	}
	if len(filters) != 1 {
		return 0, fmt.Errorf("%w: unsupported image filter pipeline", ErrRedactUnsupported)
	}
	switch filters[0] {
	case "FlateDecode", "Fl":
		return codecFlate, nil
	case "DCTDecode", "DCT":
		return codecDCT, nil
	default:
		return 0, fmt.Errorf("%w: unsupported image filter %q", ErrRedactUnsupported, filters[0])
	}
}

func resolveImageDim(doc *Document, dict pdfcore.Dict, key string) (int, error) {
	obj, ok := dict.Get(key)
	if !ok {
		return 0, fmt.Errorf("%w: image is missing %s", ErrRedactUnsupported, key)
	}
	resolved := doc.resolveObject(obj)
	value, ok := pdfcore.IsInteger(resolved)
	if !ok || value <= 0 || value > 1<<30 {
		return 0, fmt.Errorf("%w: image has invalid %s", ErrRedactUnsupported, key)
	}
	return int(value), nil
}

func resolveImageBPC(doc *Document, dict pdfcore.Dict) (int, error) {
	obj, ok := dict.Get("BitsPerComponent")
	if !ok {
		return 0, fmt.Errorf("%w: image is missing BitsPerComponent", ErrRedactUnsupported)
	}
	resolved := doc.resolveObject(obj)
	value, ok := pdfcore.IsInteger(resolved)
	if !ok || value != 1 && value != 2 && value != 4 && value != 8 {
		return 0, fmt.Errorf("%w: unsupported BitsPerComponent", ErrRedactUnsupported)
	}
	return int(value), nil
}

func imageIsMask(doc *Document, dict pdfcore.Dict) bool {
	obj, ok := dict.Get("ImageMask")
	if !ok {
		return false
	}
	resolved := doc.resolveObject(obj)
	b, ok := resolved.(pdfcore.Bool)
	return ok && bool(b)
}

// imagePixelRects maps page-space target rects into top-left-origin pixel
// rectangles of an image drawn through ctm.
func (w *walkState) imagePixelRects(stream *pdfcore.Stream, st *redactState, width, height int) ([]pixelRect, bool, error) {
	inv, ok := invertMatrix(st.ctm)
	if !ok {
		return nil, false, fmt.Errorf("%w: image transform is singular", ErrRedactUnsupported)
	}
	if width <= 0 || height <= 0 {
		return nil, false, fmt.Errorf("%w: invalid image dimensions", ErrRedactUnsupported)
	}
	if int64(width)*int64(height) > int64(w.eng.cfg.maxImagePixels) {
		return nil, false, fmt.Errorf("%w: image %dx%d exceeds pixel limit %d", ErrRedactLimit, width, height, w.eng.cfg.maxImagePixels)
	}
	var rects []pixelRect
	for _, target := range w.plan.rects {
		corners := rectCorners(target)
		minU, minV := math.Inf(1), math.Inf(1)
		maxU, maxV := math.Inf(-1), math.Inf(-1)
		for _, corner := range corners {
			unit := inv.apply(corner)
			if !finitePoint(unit) {
				return nil, false, fmt.Errorf("%w: image transform is not invertible", ErrRedactUnsupported)
			}
			minU = math.Min(minU, unit.X)
			maxU = math.Max(maxU, unit.X)
			minV = math.Min(minV, unit.Y)
			maxV = math.Max(maxV, unit.Y)
		}
		minU = math.Max(0, minU)
		minV = math.Max(0, minV)
		maxU = math.Min(1, maxU)
		maxV = math.Min(1, maxV)
		if maxU <= minU || maxV <= minV {
			continue
		}
		x0 := int(math.Floor(minU * float64(width)))
		x1 := int(math.Ceil(maxU * float64(width)))
		y0 := int(math.Floor((1 - maxV) * float64(height)))
		y1 := int(math.Ceil((1 - minV) * float64(height)))
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 > width {
			x1 = width
		}
		if y1 > height {
			y1 = height
		}
		if x1 > x0 && y1 > y0 {
			rects = append(rects, pixelRect{X0: x0, Y0: y0, X1: x1, Y1: y1})
		}
	}
	full := false
	if len(rects) == 1 {
		r := rects[0]
		full = r.X0 == 0 && r.Y0 == 0 && r.X1 == width && r.Y1 == height
	}
	return rects, full, nil
}

func rectCoversImageQuad(rect Rect, quad [4]Point) bool {
	for _, p := range quad {
		if p.X < rect.X1-1e-9 || p.X > rect.X2+1e-9 || p.Y < rect.Y1-1e-9 || p.Y > rect.Y2+1e-9 {
			return false
		}
	}
	return true
}

func (w *walkState) handleImageRewrite(op pdfcontent.Operation, name string, stream *pdfcore.Stream, st *redactState, out *streamRewrite) error {
	if w.plan == nil || len(w.plan.rects) == 0 {
		out.usedX[name] = true
		return nil
	}
	quad, ok := st.unitSquareQuad()
	if !ok {
		return fmt.Errorf("%w: page %d image %q has an invalid transform", ErrRedactUnsupported, w.pageNum, name)
	}
	intersects := false
	for _, rect := range w.plan.rects {
		if quadIntersectsRect(quad, rect) {
			intersects = true
			break
		}
	}
	if !intersects {
		out.usedX[name] = true
		return nil
	}
	for _, rect := range w.plan.rects {
		if rectCoversImageQuad(rect, quad) {
			out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
			out.pruneX = true
			if w.eng.report != nil {
				w.eng.report.ImagesRemoved++
			}
			return nil
		}
	}
	width, err := resolveImageDim(w.eng.doc, stream.Dict, "Width")
	if err != nil {
		return w.imageFailure(op, name, out, err)
	}
	height, err := resolveImageDim(w.eng.doc, stream.Dict, "Height")
	if err != nil {
		return w.imageFailure(op, name, out, err)
	}
	pixelRects, full, err := w.imagePixelRects(stream, st, width, height)
	if err != nil {
		return w.imageFailure(op, name, out, err)
	}
	if full {
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
		out.pruneX = true
		if w.eng.report != nil {
			w.eng.report.ImagesRemoved++
		}
		return nil
	}
	newStream, reencoded, err := w.blankImageStream(stream, width, height, pixelRects)
	if err != nil {
		return w.imageFailure(op, name, out, err)
	}
	newRef := w.eng.doc.file.AddObject(newStream)
	newName, err := out.res.addXObject(newRef, "RedactIm")
	if err != nil {
		return fmt.Errorf("%w: allocate image resource: %v", ErrRedactUnsupported, err)
	}
	out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: []byte("/" + newName + " Do")})
	out.usedX[newName] = true
	out.pruneX = true
	if w.eng.report != nil {
		w.eng.report.ImagesBlanked++
		if reencoded {
			w.eng.report.ImagesReencoded++
			w.reportWarning(RedactWarningImageReencoded, fmt.Sprintf("DCT image re-encoded at quality %d", w.eng.cfg.jpegQuality))
		}
	}
	return nil
}

func (w *walkState) imageFailure(op pdfcontent.Operation, name string, out *streamRewrite, err error) error {
	if w.eng.cfg.removeUnsupImages && errors.Is(err, ErrRedactUnsupported) {
		out.edits = append(out.edits, pdfcontent.Edit{Span: op.Span, Replacement: nil})
		out.pruneX = true
		if w.eng.report != nil {
			w.eng.report.ImagesRemoved++
		}
		w.reportWarning(RedactWarningUnsupportedImageRemoved, "image removed because it could not be blanked safely: "+err.Error())
		return nil
	}
	return fmt.Errorf("page %d image %q: %w", w.pageNum, name, err)
}

func (w *walkState) blankImageStream(stream *pdfcore.Stream, width, height int, rects []pixelRect) (*pdfcore.Stream, bool, error) {
	doc := w.eng.doc
	filters, err := resolveImageFilters(doc, stream)
	if err != nil {
		return nil, false, err
	}
	codec, err := classifyImageCodec(filters)
	if err != nil {
		return nil, false, err
	}
	if obj, ok := stream.Dict.Get("Mask"); ok && !pdfcore.IsNull(doc.resolveObject(obj)) {
		return nil, false, fmt.Errorf("%w: image uses a /Mask entry", ErrRedactUnsupported)
	}
	maskStream, err := resolveSMaskStream(doc, stream)
	if err != nil {
		return nil, false, err
	}
	if imageIsMask(doc, stream.Dict) {
		if codec == codecDCT {
			return nil, false, fmt.Errorf("%w: stencil image mask uses DCTDecode", ErrRedactUnsupported)
		}
		if codec != codecRaw && codec != codecFlate {
			return nil, false, fmt.Errorf("%w: unsupported stencil image mask codec", ErrRedactUnsupported)
		}
		if bpcObj, ok := stream.Dict.Get("BitsPerComponent"); ok {
			resolved := doc.resolveObject(bpcObj)
			if value, ok := pdfcore.IsInteger(resolved); !ok || value != 1 {
				return nil, false, fmt.Errorf("%w: stencil image mask BitsPerComponent must be 1", ErrRedactUnsupported)
			}
		}
		data, err := w.decodeImageBytes(stream, codec, w.eng.cfg.maxImageBytes)
		if err != nil {
			return nil, false, err
		}
		rowBytes := (width + 7) / 8
		total := rowBytes * height
		if total > w.eng.cfg.maxImageBytes {
			return nil, false, fmt.Errorf("%w: image data exceeds byte limit", ErrRedactLimit)
		}
		if len(data) < total {
			return nil, false, fmt.Errorf("%w: short stencil image data", ErrRedactUnsupported)
		}
		samples := append([]byte(nil), data[:total]...)
		for _, r := range rects {
			for y := r.Y0; y < r.Y1; y++ {
				for x := r.X0; x < r.X1; x++ {
					bit := y*width + x
					samples[bit/8] &^= 1 << uint(7-bit%8)
				}
			}
		}
		newDict := cloneImageStreamDict(stream.Dict)
		newDict["Filter"] = pdfcore.Name("FlateDecode")
		return &pdfcore.Stream{Dict: newDict, Data: deflate(samples)}, false, nil
	}
	colorInfo, err := resolveImageColorSpace(doc, stream.Dict)
	if err != nil {
		return nil, false, err
	}
	bpc, err := resolveImageBPC(doc, stream.Dict)
	if err != nil {
		return nil, false, err
	}
	if codec == codecDCT {
		return w.blankDCTImage(stream, width, height, rects, maskStream)
	}
	data, err := w.decodeImageBytes(stream, codec, w.eng.cfg.maxImageBytes)
	if err != nil {
		return nil, false, err
	}
	rowBytes := (width*colorInfo.components*bpc + 7) / 8
	total := rowBytes * height
	if total > w.eng.cfg.maxImageBytes {
		return nil, false, fmt.Errorf("%w: image samples exceed byte limit", ErrRedactLimit)
	}
	if len(data) < total {
		return nil, false, fmt.Errorf("%w: short image sample data", ErrRedactUnsupported)
	}
	samples := append([]byte(nil), data[:total]...)
	blankValue := uint32((1 << uint(bpc)) - 1)
	if colorInfo.kind == imageCMYK || colorInfo.kind == imageIndexed {
		blankValue = 0
	}
	for _, r := range rects {
		for y := r.Y0; y < r.Y1; y++ {
			blankSamples(samples, rowBytes, bpc, width, colorInfo.components, y, r.X0, r.X1, blankValue)
		}
	}
	newDict := cloneImageStreamDict(stream.Dict)
	newDict["Filter"] = pdfcore.Name("FlateDecode")
	if maskStream != nil {
		newMask, err := w.blankSMask(maskStream, width, height, rects)
		if err != nil {
			return nil, false, err
		}
		newDict["SMask"] = doc.file.AddObject(newMask)
	}
	return &pdfcore.Stream{Dict: newDict, Data: deflate(samples)}, false, nil
}

func cloneImageStreamDict(dict pdfcore.Dict) pdfcore.Dict {
	cloned := dict.Clone()
	for _, key := range []string{"Filter", "DecodeParms", "DP", "Length", "F", "FFilter", "FDecodeParms"} {
		delete(cloned, key)
	}
	return cloned
}

func (w *walkState) decodeImageBytes(stream *pdfcore.Stream, codec imageCodec, limit int) ([]byte, error) {
	if codec == codecRaw {
		if len(stream.Data) > limit {
			return nil, fmt.Errorf("%w: image data exceeds byte limit", ErrRedactLimit)
		}
		return append([]byte(nil), stream.Data...), nil
	}
	data, err := w.eng.doc.file.DecodeStreamLimit(stream, limit)
	if err != nil {
		if errors.Is(err, pdfcore.ErrStreamLimit) {
			return nil, fmt.Errorf("%w: decoded image exceeds byte limit", ErrRedactLimit)
		}
		return nil, fmt.Errorf("%w: decode image: %v", ErrRedactUnsupported, err)
	}
	if len(data) > limit {
		return nil, fmt.Errorf("%w: decoded image exceeds byte limit", ErrRedactLimit)
	}
	return data, nil
}

func resolveSMaskStream(doc *Document, stream *pdfcore.Stream) (*pdfcore.Stream, error) {
	obj, ok := stream.Dict.Get("SMask")
	if !ok {
		return nil, nil
	}
	if pdfcore.IsNull(obj) {
		return nil, nil
	}
	resolved, err := doc.file.Resolve(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve SMask: %v", ErrRedactUnsupported, err)
	}
	mask, ok := resolved.(*pdfcore.Stream)
	if !ok {
		return nil, fmt.Errorf("%w: SMask is not a stream", ErrRedactUnsupported)
	}
	return mask, nil
}

func (w *walkState) blankSMask(mask *pdfcore.Stream, width, height int, rects []pixelRect) (*pdfcore.Stream, error) {
	doc := w.eng.doc
	filters, err := resolveImageFilters(doc, mask)
	if err != nil {
		return nil, err
	}
	codec, err := classifyImageCodec(filters)
	if err != nil {
		return nil, err
	}
	if codec == codecDCT {
		return nil, fmt.Errorf("%w: DCT SMask is not supported", ErrRedactUnsupported)
	}
	if csObj, ok := mask.Dict.Get("ColorSpace"); ok {
		resolved := doc.resolveObject(csObj)
		if name, ok := resolved.(pdfcore.Name); ok {
			if name != "DeviceGray" && name != "G" {
				return nil, fmt.Errorf("%w: SMask ColorSpace must be DeviceGray", ErrRedactUnsupported)
			}
		} else {
			return nil, fmt.Errorf("%w: unsupported SMask ColorSpace", ErrRedactUnsupported)
		}
	}
	maskWidth, err := resolveImageDim(doc, mask.Dict, "Width")
	if err != nil {
		return nil, err
	}
	maskHeight, err := resolveImageDim(doc, mask.Dict, "Height")
	if err != nil {
		return nil, err
	}
	if maskWidth != width || maskHeight != height {
		return nil, fmt.Errorf("%w: SMask dimensions do not match image", ErrRedactUnsupported)
	}
	bpc, err := resolveImageBPC(doc, mask.Dict)
	if err != nil {
		return nil, err
	}
	if bpc != 8 {
		return nil, fmt.Errorf("%w: SMask BitsPerComponent must be 8", ErrRedactUnsupported)
	}
	data, err := w.decodeImageBytes(mask, codec, w.eng.cfg.maxImageBytes)
	if err != nil {
		return nil, err
	}
	total := width * height
	if total > w.eng.cfg.maxImageBytes {
		return nil, fmt.Errorf("%w: SMask exceeds byte limit", ErrRedactLimit)
	}
	if len(data) < total {
		return nil, fmt.Errorf("%w: short SMask data", ErrRedactUnsupported)
	}
	samples := append([]byte(nil), data[:total]...)
	for _, r := range rects {
		for y := r.Y0; y < r.Y1; y++ {
			for x := r.X0; x < r.X1; x++ {
				samples[y*width+x] = 0
			}
		}
	}
	newDict := cloneImageStreamDict(mask.Dict)
	newDict["Filter"] = pdfcore.Name("FlateDecode")
	return &pdfcore.Stream{Dict: newDict, Data: deflate(samples)}, nil
}

func expandPixelRects(rects []pixelRect, margin, width, height int) []pixelRect {
	out := make([]pixelRect, len(rects))
	for i, r := range rects {
		out[i] = pixelRect{X0: r.X0 - margin, Y0: r.Y0 - margin, X1: r.X1 + margin, Y1: r.Y1 + margin}
		if out[i].X0 < 0 {
			out[i].X0 = 0
		}
		if out[i].Y0 < 0 {
			out[i].Y0 = 0
		}
		if out[i].X1 > width {
			out[i].X1 = width
		}
		if out[i].Y1 > height {
			out[i].Y1 = height
		}
	}
	return out
}

func (w *walkState) blankDCTImage(stream *pdfcore.Stream, width, height int, rects []pixelRect, maskStream *pdfcore.Stream) (*pdfcore.Stream, bool, error) {
	doc := w.eng.doc
	data, err := w.decodeImageBytes(stream, codecDCT, w.eng.cfg.maxImageBytes)
	if err != nil {
		return nil, false, err
	}
	decoded, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("%w: decode JPEG: %v", ErrRedactUnsupported, err)
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != width || bounds.Dy() != height {
		return nil, false, fmt.Errorf("%w: JPEG dimensions do not match image dictionary", ErrRedactUnsupported)
	}
	expanded := expandPixelRects(rects, 2, width, height)
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), decoded, bounds.Min, draw.Src)
	white := image.NewUniform(color.RGBA{R: 255, G: 255, B: 255, A: 255})
	for _, r := range expanded {
		draw.Draw(canvas, image.Rect(r.X0, r.Y0, r.X1, r.Y1), white, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: w.eng.cfg.jpegQuality}); err != nil {
		return nil, false, fmt.Errorf("%w: encode JPEG: %v", ErrRedactUnsupported, err)
	}
	newDict := cloneImageStreamDict(stream.Dict)
	delete(newDict, "Decode")
	delete(newDict, "DecodeParms")
	delete(newDict, "DP")
	delete(newDict, "ColorTransform")
	delete(newDict, "Intent")
	newDict["Filter"] = pdfcore.Name("DCTDecode")
	newDict["ColorSpace"] = pdfcore.Name("DeviceRGB")
	newDict["BitsPerComponent"] = pdfcore.Int(8)
	newDict["Width"] = pdfcore.Int(width)
	newDict["Height"] = pdfcore.Int(height)
	delete(newDict, "ImageMask")
	if maskStream != nil {
		newMask, err := w.blankSMask(maskStream, width, height, expanded)
		if err != nil {
			return nil, false, err
		}
		newDict["SMask"] = doc.file.AddObject(newMask)
	}
	return &pdfcore.Stream{Dict: newDict, Data: buf.Bytes()}, true, nil
}

// blankSamples sets packed samples for columns [x0,x1) of row y.
func blankSamples(data []byte, rowBytes, bpc, width, components, y, x0, x1 int, value uint32) {
	for x := x0; x < x1; x++ {
		for comp := 0; comp < components; comp++ {
			sample := x*components + comp
			bit := sample * bpc
			byteIndex := y*rowBytes + bit/8
			shift := uint(8 - bpc - (bit % 8))
			mask := uint32(((1 << uint(bpc)) - 1) << shift)
			data[byteIndex] = byte((uint32(data[byteIndex]) &^ mask) | (value<<shift)&mask)
		}
	}
}

func (w *walkState) handleImageVerify(op pdfcontent.Operation, name string, stream *pdfcore.Stream, st *redactState) error {
	if w.plan == nil || len(w.plan.rects) == 0 {
		return nil
	}
	quad, ok := st.unitSquareQuad()
	if !ok {
		w.addVerifyIssue("page %d image %q has an invalid transform", w.pageNum, name)
		return nil
	}
	intersects := false
	for _, rect := range w.plan.rects {
		if quadIntersectsRect(quad, rect) {
			intersects = true
			break
		}
	}
	if !intersects {
		return nil
	}
	for _, rect := range w.plan.rects {
		if rectCoversImageQuad(rect, quad) {
			w.addVerifyIssue("page %d fully covered image %q remains", w.pageNum, name)
			return nil
		}
	}
	width, err := resolveImageDim(w.eng.doc, stream.Dict, "Width")
	if err != nil {
		w.addVerifyIssue("page %d image %q: %v", w.pageNum, name, err)
		return nil
	}
	height, err := resolveImageDim(w.eng.doc, stream.Dict, "Height")
	if err != nil {
		w.addVerifyIssue("page %d image %q: %v", w.pageNum, name, err)
		return nil
	}
	pixelRects, _, err := w.imagePixelRects(stream, st, width, height)
	if err != nil {
		w.addVerifyIssue("page %d image %q: %v", w.pageNum, name, err)
		return nil
	}
	if len(pixelRects) == 0 {
		// Target rects intersect image bounds only marginally; treat as
		// cleared.
		return nil
	}
	if err := w.verifyImagePixels(stream, width, height, pixelRects); err != nil {
		w.addVerifyIssue("page %d image %q: %v", w.pageNum, name, err)
	}
	return nil
}

func (w *walkState) verifyImagePixels(stream *pdfcore.Stream, width, height int, rects []pixelRect) error {
	doc := w.eng.doc
	filters, err := resolveImageFilters(doc, stream)
	if err != nil {
		return err
	}
	codec, err := classifyImageCodec(filters)
	if err != nil {
		return err
	}
	if imageIsMask(doc, stream.Dict) {
		data, err := w.decodeImageBytes(stream, codec, w.eng.cfg.maxImageBytes)
		if err != nil {
			return err
		}
		rowBytes := (width + 7) / 8
		if len(data) < rowBytes*height {
			return fmt.Errorf("%w: short stencil image data", ErrRedactUnsupported)
		}
		for _, r := range rects {
			for y := r.Y0; y < r.Y1; y++ {
				for x := r.X0; x < r.X1; x++ {
					bit := y*width + x
					if data[bit/8]&(1<<uint(7-bit%8)) != 0 {
						return fmt.Errorf("stencil mask pixel (%d,%d) is not blank", x, y)
					}
				}
			}
		}
		return nil
	}
	colorInfo, err := resolveImageColorSpace(doc, stream.Dict)
	if err != nil {
		return err
	}
	if codec == codecDCT {
		data, err := w.decodeImageBytes(stream, codec, w.eng.cfg.maxImageBytes)
		if err != nil {
			return err
		}
		decoded, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			return fmt.Errorf("%w: decode JPEG: %v", ErrRedactUnsupported, err)
		}
		bounds := decoded.Bounds()
		if bounds.Dx() != width || bounds.Dy() != height {
			return fmt.Errorf("%w: JPEG dimensions changed", ErrRedactUnsupported)
		}
		for _, r := range rects {
			for y := r.Y0; y < r.Y1; y++ {
				for x := r.X0; x < r.X1; x++ {
					c := color.NRGBAModel.Convert(decoded.At(bounds.Min.X+x, bounds.Min.Y+y)).(color.NRGBA)
					if c.R < 220 || c.G < 220 || c.B < 220 {
						return fmt.Errorf("JPEG pixel (%d,%d) is not blank", x, y)
					}
				}
			}
		}
		return nil
	}
	bpc, err := resolveImageBPC(doc, stream.Dict)
	if err != nil {
		return err
	}
	data, err := w.decodeImageBytes(stream, codec, w.eng.cfg.maxImageBytes)
	if err != nil {
		return err
	}
	rowBytes := (width*colorInfo.components*bpc + 7) / 8
	total := rowBytes * height
	if len(data) < total {
		return fmt.Errorf("%w: short image sample data", ErrRedactUnsupported)
	}
	expected := uint32((1 << uint(bpc)) - 1)
	if colorInfo.kind == imageCMYK || colorInfo.kind == imageIndexed {
		expected = 0
	}
	for _, r := range rects {
		for y := r.Y0; y < r.Y1; y++ {
			for x := r.X0; x < r.X1; x++ {
				for comp := 0; comp < colorInfo.components; comp++ {
					sample := x*colorInfo.components + comp
					bit := sample * bpc
					byteIndex := y*rowBytes + bit/8
					shift := uint(8 - bpc - (bit % 8))
					value := uint32(data[byteIndex]>>shift) & uint32((1<<uint(bpc))-1)
					if value != expected {
						return fmt.Errorf("image pixel (%d,%d) is not blank", x, y)
					}
				}
			}
		}
	}
	maskStream, err := resolveSMaskStream(doc, stream)
	if err != nil {
		return err
	}
	if maskStream != nil {
		if err := w.verifySMaskBlank(maskStream, width, height, rects); err != nil {
			return err
		}
	}
	return nil
}

func (w *walkState) verifySMaskBlank(mask *pdfcore.Stream, width, height int, rects []pixelRect) error {
	doc := w.eng.doc
	filters, err := resolveImageFilters(doc, mask)
	if err != nil {
		return err
	}
	codec, err := classifyImageCodec(filters)
	if err != nil {
		return err
	}
	data, err := w.decodeImageBytes(mask, codec, w.eng.cfg.maxImageBytes)
	if err != nil {
		return err
	}
	if len(data) < width*height {
		return fmt.Errorf("%w: short SMask data", ErrRedactUnsupported)
	}
	for _, r := range rects {
		for y := r.Y0; y < r.Y1; y++ {
			for x := r.X0; x < r.X1; x++ {
				if data[y*width+x] != 0 {
					return fmt.Errorf("SMask pixel (%d,%d) is not blank", x, y)
				}
			}
		}
	}
	return nil
}
