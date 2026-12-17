package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func (p *page) writef(format string, args ...any) {
	fmt.Fprintf(&p.content, format, args...)
	p.content.WriteByte('\n')
}

func (d *Document) emitStrokeState(p *page) {
	d.writeGS(p)
	p.writef("%.3f %.3f %.3f RG", float64(d.drawColor.R)/255, float64(d.drawColor.G)/255, float64(d.drawColor.B)/255)
	p.writef("%s w", pdfobj.Num(d.lineWidth*d.k))
	p.writef("%d J", int(d.lineCap))
	p.writef("%d j", int(d.lineJoin))
	if len(d.dash) > 0 {
		parts := make([]string, len(d.dash))
		for i, v := range d.dash {
			parts[i] = pdfobj.Num(v * d.k)
		}
		p.writef("[%s] %s d", strings.Join(parts, " "), pdfobj.Num(d.dashPhase*d.k))
	} else {
		p.writef("[] 0 d")
	}
}

func (d *Document) emitFillState(p *page) {
	d.writeGS(p)
	p.writef("%.3f %.3f %.3f rg", float64(d.fillColor.R)/255, float64(d.fillColor.G)/255, float64(d.fillColor.B)/255)
}

func styleFlags(style core.PaintStyle) (fill, stroke bool, op string) {
	switch strings.ToUpper(strings.TrimSpace(string(style))) {
	case "F", "F*":
		if strings.Contains(string(style), "*") {
			return true, false, "f*"
		}
		return true, false, "f"
	case "FD", "DF", "B":
		return true, true, "B"
	case "B*":
		return true, true, "B*"
	case "D", "S", "":
		return false, true, "S"
	case "S*":
		return false, true, "s"
	case "B_LOWER":
		return true, true, "b"
	default:
		return false, true, "S"
	}
}

// Line strokes a straight segment between two points.
func (d *Document) Line(x1, y1, x2, y2 float64) {
	if !d.ensurePage("line") {
		return
	}
	p := d.current
	d.emitStrokeState(p)
	p.writef("%s %s m %s %s l S", pdfobj.Num(x1*d.k), pdfobj.Num(p.heightPt-y1*d.k),
		pdfobj.Num(x2*d.k), pdfobj.Num(p.heightPt-y2*d.k))
}

// Rect paints a rectangle. style is F (fill), D (stroke, default), FD/B
// (fill+stroke), or f*/B* variants.
func (d *Document) Rect(x, y, w, h float64, style core.PaintStyle) {
	if !d.ensurePage("rect") {
		return
	}
	fill, stroke, op := styleFlags(style)
	p := d.current
	if fill {
		d.emitFillState(p)
	}
	if stroke {
		d.emitStrokeState(p)
	}
	p.writef("%s %s %s %s re %s", pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-(y+h)*d.k), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k), op)
}

// RoundedRect draws a rectangle with rounded corners. corners may contain
// digits 1..4 (top-left, top-right, bottom-right, bottom-left); empty rounds
// all four.
func (d *Document) RoundedRect(x, y, w, h, radius float64, corners string, style core.PaintStyle) {
	if !d.ensurePage("rounded rect") {
		return
	}
	if radius <= 0 {
		d.Rect(x, y, w, h, style)
		return
	}
	limit := math.Min(w, h) / 2
	if radius > limit {
		radius = limit
	}
	if corners == "" {
		corners = "1234"
	}
	fill, stroke, op := styleFlags(style)
	p := d.current
	// Build clockwise starting at top-left, in user coordinates (y down).
	start := func(px, py float64) { p.writef("%s %s m", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k)) }
	line := func(px, py float64) { p.writef("%s %s l", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k)) }
	curve := func(c1x, c1y, c2x, c2y, px, py float64) {
		p.writef("%s %s %s %s %s %s c",
			pdfobj.Num(c1x*d.k), pdfobj.Num(p.heightPt-c1y*d.k),
			pdfobj.Num(c2x*d.k), pdfobj.Num(p.heightPt-c2y*d.k),
			pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k))
	}
	r := radius
	k := 0.5522847498307936
	start(x, y+r)
	if strings.ContainsRune(corners, '1') {
		curve(x, y+r-k*r, x+r-k*r, y, x+r, y)
	} else {
		line(x, y)
		line(x+r, y)
	}
	line(x+w-r, y)
	if strings.ContainsRune(corners, '2') {
		curve(x+w-r+k*r, y, x+w, y+r-k*r, x+w, y+r)
	} else {
		line(x+w, y)
		line(x+w, y+r)
	}
	line(x+w, y+h-r)
	if strings.ContainsRune(corners, '3') {
		curve(x+w, y+h-r+k*r, x+w-r+k*r, y+h, x+w-r, y+h)
	} else {
		line(x+w, y+h)
		line(x+w-r, y+h)
	}
	line(x+r, y+h)
	if strings.ContainsRune(corners, '4') {
		curve(x+r-k*r, y+h, x, y+h-r+k*r, x, y+h-r)
	} else {
		line(x, y+h)
		line(x, y+h-r)
	}
	line(x, y+r)
	p.writef("h")
	if fill {
		d.emitFillState(p)
	}
	if stroke {
		d.emitStrokeState(p)
	}
	p.writef("%s", op)
}

func transformPoint(x, y, cx, cy, angle float64) (float64, float64) {
	if angle == 0 {
		return x, y
	}
	rad := angle * math.Pi / 180
	cos, sin := math.Cos(rad), math.Sin(rad)
	dx, dy := x-cx, y-cy
	return cx + dx*cos - dy*sin, cy + dx*sin + dy*cos
}

// Ellipse draws a rotated ellipse. degRotate is in degrees.
func (d *Document) Ellipse(x, y, rx, ry, degRotate float64, style core.PaintStyle) {
	if !d.ensurePage("ellipse") {
		return
	}
	if rx <= 0 || ry <= 0 {
		return
	}
	p := d.current
	k := 0.5522847498307936
	pts := [][2]float64{
		{x + rx, y},
		{x + rx, y + k*ry}, {x + k*rx, y + ry}, {x, y + ry},
		{x - k*rx, y + ry}, {x - rx, y + k*ry}, {x - rx, y},
		{x - rx, y - k*ry}, {x - k*rx, y - ry}, {x, y - ry},
		{x + k*rx, y - ry}, {x + rx, y - k*ry}, {x + rx, y},
	}
	for i := range pts {
		pts[i][0], pts[i][1] = transformPoint(pts[i][0], pts[i][1], x, y, degRotate)
	}
	toPDF := func(pt [2]float64) (float64, float64) { return pt[0] * d.k, p.heightPt - pt[1]*d.k }
	sx, sy := toPDF(pts[0])
	p.writef("%s %s m", pdfobj.Num(sx), pdfobj.Num(sy))
	for i := 1; i < len(pts); i += 3 {
		c1x, c1y := toPDF(pts[i])
		c2x, c2y := toPDF(pts[i+1])
		px, py := toPDF(pts[i+2])
		p.writef("%s %s %s %s %s %s c", pdfobj.Num(c1x), pdfobj.Num(c1y), pdfobj.Num(c2x), pdfobj.Num(c2y), pdfobj.Num(px), pdfobj.Num(py))
	}
	p.writef("h")
	fill, stroke, op := styleFlags(style)
	if fill {
		d.emitFillState(p)
	}
	if stroke {
		d.emitStrokeState(p)
	}
	p.writef("%s", op)
}

// Circle draws a circle centered at (x, y).
func (d *Document) Circle(x, y, radius float64, style core.PaintStyle) {
	d.Ellipse(x, y, radius, radius, 0, style)
}

// Polygon connects points and paints the closed shape.
func (d *Document) Polygon(points []core.Point, style core.PaintStyle) {
	if len(points) < 2 || !d.ensurePage("polygon") {
		return
	}
	p := d.current
	first := points[0]
	p.writef("%s %s m", pdfobj.Num(first.X*d.k), pdfobj.Num(p.heightPt-first.Y*d.k))
	for _, pt := range points[1:] {
		p.writef("%s %s l", pdfobj.Num(pt.X*d.k), pdfobj.Num(p.heightPt-pt.Y*d.k))
	}
	p.writef("h")
	fill, stroke, op := styleFlags(style)
	if fill {
		d.emitFillState(p)
	}
	if stroke {
		d.emitStrokeState(p)
	}
	p.writef("%s", op)
}

// Path drawing primitives mirror the PDF path model for custom shapes.
func (d *Document) MoveTo(x, y float64) {
	if !d.ensurePage("move to") {
		return
	}
	p := d.current
	p.writef("%s %s m", pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-y*d.k))
	d.x, d.y = x, y
}

func (d *Document) LineTo(x, y float64) {
	if !d.ensurePage("line to") {
		return
	}
	p := d.current
	p.writef("%s %s l", pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-y*d.k))
	d.x, d.y = x, y
}

// CurveTo adds a quadratic Bézier segment using the current point as first
// control point (PDF v operator).
func (d *Document) CurveTo(cx, cy, x, y float64) {
	if !d.ensurePage("curve to") {
		return
	}
	p := d.current
	p.writef("%s %s %s %s v", pdfobj.Num(cx*d.k), pdfobj.Num(p.heightPt-cy*d.k),
		pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-y*d.k))
	d.x, d.y = x, y
}

// CurveBezierTo adds a cubic Bézier segment (PDF c operator).
func (d *Document) CurveBezierTo(cx1, cy1, cx2, cy2, x, y float64) {
	if !d.ensurePage("curve bezier to") {
		return
	}
	p := d.current
	p.writef("%s %s %s %s %s %s c",
		pdfobj.Num(cx1*d.k), pdfobj.Num(p.heightPt-cy1*d.k),
		pdfobj.Num(cx2*d.k), pdfobj.Num(p.heightPt-cy2*d.k),
		pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-y*d.k))
	d.x, d.y = x, y
}

func (d *Document) ClosePath() {
	if d.ensurePage("close path") {
		d.current.writef("h")
	}
}

// DrawPath paints the current path with the requested style.
func (d *Document) DrawPath(style core.PaintStyle) {
	if !d.ensurePage("draw path") {
		return
	}
	fill, stroke, op := styleFlags(style)
	if fill {
		d.emitFillState(d.current)
	}
	if stroke {
		d.emitStrokeState(d.current)
	}
	d.current.writef("%s", op)
}

func (d *Document) beginClipPath(build func()) {
	if !d.ensurePage("clip") {
		return
	}
	p := d.current
	p.writef("q")
	build()
	p.writef("W n")
	d.clipDepth++
}

// ClipRect begins a rectangular clipping region. It must be closed with
// ClipEnd before the page changes.
func (d *Document) ClipRect(x, y, w, h float64, outline bool) {
	if !d.ensurePage("clip rect") {
		return
	}
	if outline {
		d.Rect(x, y, w, h, core.PaintStroke)
	}
	d.beginClipPath(func() {
		p := d.current
		p.writef("%s %s %s %s re", pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-(y+h)*d.k), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
	})
}

// ClipRoundedRect begins a rounded-rectangle clipping region.
func (d *Document) ClipRoundedRect(x, y, w, h, radius float64, outline bool) {
	if !d.ensurePage("clip rounded rect") {
		return
	}
	if outline {
		d.RoundedRect(x, y, w, h, radius, "", core.PaintStroke)
	}
	d.beginClipPath(func() {
		// Rounded path builder is shared via temporary content buffer.
		p := d.current
		old := p.content.Len()
		_ = old
		limit := math.Min(w, h) / 2
		if radius <= 0 || radius > limit {
			radius = limit
		}
		r := radius
		kk := 0.5522847498307936
		start := func(px, py float64) { p.writef("%s %s m", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k)) }
		line := func(px, py float64) { p.writef("%s %s l", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k)) }
		curve := func(c1x, c1y, c2x, c2y, px, py float64) {
			p.writef("%s %s %s %s %s %s c", pdfobj.Num(c1x*d.k), pdfobj.Num(p.heightPt-c1y*d.k), pdfobj.Num(c2x*d.k), pdfobj.Num(p.heightPt-c2y*d.k), pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k))
		}
		start(x, y+r)
		curve(x, y+r-kk*r, x+r-kk*r, y, x+r, y)
		line(x+w-r, y)
		curve(x+w-r+kk*r, y, x+w, y+r-kk*r, x+w, y+r)
		line(x+w, y+h-r)
		curve(x+w, y+h-r+kk*r, x+w-r+kk*r, y+h, x+w-r, y+h)
		line(x+r, y+h)
		curve(x+r-kk*r, y+h, x, y+h-r+kk*r, x, y+h-r)
		line(x, y+r)
		p.writef("h")
	})
}

// ClipCircle begins a circular clipping region.
func (d *Document) ClipCircle(x, y, radius float64, outline bool) {
	d.ClipEllipse(x, y, radius, radius, 0, outline)
}

// ClipEllipse begins an ellipse clipping region.
func (d *Document) ClipEllipse(x, y, rx, ry, degRotate float64, outline bool) {
	if !d.ensurePage("clip ellipse") {
		return
	}
	if outline {
		d.Ellipse(x, y, rx, ry, degRotate, core.PaintStroke)
	}
	d.beginClipPath(func() {
		p := d.current
		k := 0.5522847498307936
		pts := [][2]float64{
			{x + rx, y},
			{x + rx, y + k*ry}, {x + k*rx, y + ry}, {x, y + ry},
			{x - k*rx, y + ry}, {x - rx, y + k*ry}, {x - rx, y},
			{x - rx, y - k*ry}, {x - k*rx, y - ry}, {x, y - ry},
			{x + k*rx, y - ry}, {x + rx, y - k*ry}, {x + rx, y},
		}
		for i := range pts {
			pts[i][0], pts[i][1] = transformPoint(pts[i][0], pts[i][1], x, y, degRotate)
		}
		toPDF := func(pt [2]float64) (float64, float64) { return pt[0] * d.k, p.heightPt - pt[1]*d.k }
		sx, sy := toPDF(pts[0])
		p.writef("%s %s m", pdfobj.Num(sx), pdfobj.Num(sy))
		for i := 1; i < len(pts); i += 3 {
			c1x, c1y := toPDF(pts[i])
			c2x, c2y := toPDF(pts[i+1])
			px, py := toPDF(pts[i+2])
			p.writef("%s %s %s %s %s %s c", pdfobj.Num(c1x), pdfobj.Num(c1y), pdfobj.Num(c2x), pdfobj.Num(c2y), pdfobj.Num(px), pdfobj.Num(py))
		}
		p.writef("h")
	})
}

// ClipPolygon begins a polygonal clipping region.
func (d *Document) ClipPolygon(points []core.Point, outline bool) {
	if len(points) < 3 || !d.ensurePage("clip polygon") {
		return
	}
	if outline {
		d.Polygon(points, core.PaintStroke)
	}
	d.beginClipPath(func() {
		p := d.current
		p.writef("%s %s m", pdfobj.Num(points[0].X*d.k), pdfobj.Num(p.heightPt-points[0].Y*d.k))
		for _, pt := range points[1:] {
			p.writef("%s %s l", pdfobj.Num(pt.X*d.k), pdfobj.Num(p.heightPt-pt.Y*d.k))
		}
		p.writef("h")
	})
}

// ClipEnd closes the most recent clipping region.
func (d *Document) ClipEnd() {
	if !d.ready("clip end") {
		return
	}
	if d.clipDepth <= 0 {
		d.fail("clip end", "no active clipping region", core.ErrInvalidState)
		return
	}
	d.current.writef("Q")
	d.clipDepth--
}

func (d *Document) addLink(x, y, w, h float64, url string, targetPage int, top float64) {
	if !d.ensurePage("link") || d.current == nil {
		return
	}
	if strings.TrimSpace(url) == "" && targetPage <= 0 {
		return
	}
	d.current.links = append(d.current.links, linkAnnotation{x: x, y: y, w: w, h: h, url: url, page: targetPage, top: top})
}

// LinkString adds an external URL link annotation over the rectangle.
func (d *Document) LinkString(x, y, w, h float64, url string) {
	d.addLink(x, y, w, h, url, 0, 0)
}

// LinkURL is a clearer alias for LinkString.
func (d *Document) LinkURL(x, y, w, h float64, url string) { d.LinkString(x, y, w, h, url) }

// LinkPage adds an internal link annotation jumping to page/top.
func (d *Document) LinkPage(x, y, w, h float64, page int, top float64) {
	if page < 1 {
		d.fail("link page", "target page must be >= 1", core.ErrInvalidPage)
		return
	}
	d.addLink(x, y, w, h, "", page, top)
}

// AddBookmark appends a flat outline entry. level is 0 or positive; levels are
// used to nest entries when serialized.
func (d *Document) AddBookmark(level int, title string, page int, top float64) {
	if d == nil || strings.TrimSpace(title) == "" {
		return
	}
	if page <= 0 {
		page = d.PageNo()
	}
	if page <= 0 || page > len(d.pages) {
		d.fail("bookmark", "bookmark page is out of range", core.ErrInvalidPage)
		return
	}
	if level < 0 {
		level = 0
	}
	d.outlines = append(d.outlines, outlineEntry{title: title, page: page, y: top})
}

// Bookmark appends a top-level outline entry.
func (d *Document) Bookmark(title string, page int, top float64) {
	d.AddBookmark(0, title, page, top)
}

// SetPageBox sets a page box ("trim", "crop", "bleed" or "art", with optional
// "box" suffix) for the current page and every following page. The rectangle
// is given in document units from the PDF bottom-left origin: x and y are the
// lower-left corner and w and h the box dimensions.
func (d *Document) SetPageBox(boxType string, x, y, w, h float64) {
	if !d.ready("set page box") {
		return
	}
	name, ok := normalizePageBoxType(boxType)
	if !ok {
		d.fail("set page box", fmt.Sprintf("%q is not a valid page box type", boxType), core.ErrInvalidOption)
		return
	}
	if !validBoxNumber(x) || !validBoxNumber(y) || !validBoxNumber(w) || !validBoxNumber(h) || w <= 0 || h <= 0 {
		d.fail("set page box", "page box dimensions must be positive finite values", core.ErrInvalidOption)
		return
	}
	box := [4]float64{x * d.k, y * d.k, (x + w) * d.k, (y + h) * d.k}
	d.defPageBoxes[name] = box
	if d.current != nil {
		if d.current.boxes == nil {
			d.current.boxes = make(map[string][4]float64)
		}
		d.current.boxes[name] = box
	}
}

// SetCropBox is a convenience wrapper for SetPageBox("crop", ...).
func (d *Document) SetCropBox(x, y, w, h float64) { d.SetPageBox("crop", x, y, w, h) }

func validBoxNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func normalizePageBoxType(t string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "trim", "trimbox":
		return "TrimBox", true
	case "crop", "cropbox":
		return "CropBox", true
	case "bleed", "bleedbox":
		return "BleedBox", true
	case "art", "artbox":
		return "ArtBox", true
	default:
		return "", false
	}
}
