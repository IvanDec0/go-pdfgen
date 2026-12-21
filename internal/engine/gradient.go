package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

type shadingEntry struct {
	resourceName string
	body         string
}

func gradientColorArray(c core.Color) string {
	return fmt.Sprintf("[%.3f %.3f %.3f]", float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
}

func gradientFunction(stops []core.GradientStop) string {
	if len(stops) == 2 {
		return fmt.Sprintf("<< /FunctionType 2 /Domain [0 1] /C0 %s /C1 %s /N 1 >>",
			gradientColorArray(stops[0].Color), gradientColorArray(stops[1].Color))
	}
	var functions strings.Builder
	var bounds []string
	var encodes []string
	for i := 0; i < len(stops)-1; i++ {
		if i > 0 {
			functions.WriteByte(' ')
		}
		fmt.Fprintf(&functions, "<< /FunctionType 2 /Domain [0 1] /C0 %s /C1 %s /N 1 >>",
			gradientColorArray(stops[i].Color), gradientColorArray(stops[i+1].Color))
		encodes = append(encodes, "0 1")
	}
	for i := 1; i < len(stops)-1; i++ {
		bounds = append(bounds, pdfobj.Num(stops[i].Offset))
	}
	return fmt.Sprintf("<< /FunctionType 3 /Domain [0 1] /Functions [%s] /Bounds [%s] /Encode [%s] >>",
		functions.String(), strings.Join(bounds, " "), strings.Join(encodes, " "))
}

func validateGradient(g core.Gradient) error {
	kind := g.Kind
	if kind == "" {
		kind = core.GradientLinear
	}
	if kind != core.GradientLinear && kind != core.GradientRadial {
		return core.NewError("gradient", fmt.Sprintf("unsupported gradient kind %q", g.Kind), core.ErrInvalidOption)
	}
	if len(g.Stops) < 2 {
		return core.NewError("gradient", "gradient requires at least two stops", core.ErrInvalidOption)
	}
	prev := 0.0
	for i, stop := range g.Stops {
		if !finiteNumber(stop.Offset) || stop.Offset < 0 || stop.Offset > 1 {
			return core.NewError("gradient", "stop offsets must be finite and between 0 and 1", core.ErrInvalidOption)
		}
		if i == 0 && stop.Offset != 0 {
			return core.NewError("gradient", "first stop offset must be 0", core.ErrInvalidOption)
		}
		if i == len(g.Stops)-1 && stop.Offset != 1 {
			return core.NewError("gradient", "last stop offset must be 1", core.ErrInvalidOption)
		}
		if i > 0 && stop.Offset <= prev {
			return core.NewError("gradient", "stop offsets must be strictly increasing", core.ErrInvalidOption)
		}
		prev = stop.Offset
	}
	if !finiteNumber(g.X1) || !finiteNumber(g.Y1) || !finiteNumber(g.X2) || !finiteNumber(g.Y2) {
		return core.NewError("gradient", "gradient coordinates must be finite", core.ErrInvalidOption)
	}
	if kind == core.GradientLinear {
		if g.X1 == g.X2 && g.Y1 == g.Y2 {
			return core.NewError("gradient", "linear gradient endpoints must differ", core.ErrInvalidOption)
		}
		return nil
	}
	if !finiteNumber(g.R1) || !finiteNumber(g.R2) || g.R1 < 0 || g.R2 <= g.R1 {
		return core.NewError("gradient", "radial gradient requires 0 <= R1 < R2", core.ErrInvalidOption)
	}
	return nil
}

func (d *Document) gradientBody(g core.Gradient, p *page) (string, error) {
	if err := validateGradient(g); err != nil {
		return "", err
	}
	kind := g.Kind
	if kind == "" {
		kind = core.GradientLinear
	}
	x1 := g.X1 * d.k
	x2 := g.X2 * d.k
	y1 := p.heightPt - g.Y1*d.k
	y2 := p.heightPt - g.Y2*d.k
	extend := "false false"
	if g.Extend {
		extend = "true true"
	}
	function := gradientFunction(g.Stops)
	if kind == core.GradientLinear {
		return fmt.Sprintf("<< /ShadingType 2 /ColorSpace /DeviceRGB /Coords [%s %s %s %s] /Function %s /Extend [%s] >>",
			pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y2), function, extend), nil
	}
	return fmt.Sprintf("<< /ShadingType 3 /ColorSpace /DeviceRGB /Coords [%s %s %s %s %s %s] /Function %s /Extend [%s] >>",
		pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(g.R1*d.k),
		pdfobj.Num(x2), pdfobj.Num(y2), pdfobj.Num(g.R2*d.k), function, extend), nil
}

func (d *Document) registerShading(body string) string {
	if d.shadings == nil {
		d.shadings = make(map[string]*shadingEntry)
	}
	if entry, ok := d.shadings[body]; ok {
		return entry.resourceName
	}
	entry := &shadingEntry{
		resourceName: fmt.Sprintf("Sh%d", len(d.shadingOrder)+1),
		body:         body,
	}
	d.shadings[body] = entry
	d.shadingOrder = append(d.shadingOrder, entry)
	return entry.resourceName
}

func (d *Document) paintGradient(op string, g core.Gradient, buildClip func(p *page)) error {
	p := d.current
	body, err := d.gradientBody(g, p)
	if err != nil {
		return d.failErr(op, err)
	}
	name := d.registerShading(body)
	p.writef("q")
	d.writeGS(p)
	buildClip(p)
	p.writef("W n")
	p.writef("/%s sh", name)
	p.writef("Q")
	return nil
}

// GradientRect fills a rectangle with a linear or radial gradient. The cursor
// is not moved; invalid shapes or gradients record a typed sticky error.
func (d *Document) GradientRect(x, y, w, h float64, g core.Gradient) error {
	if !d.ensurePage("gradient rect") {
		return d.err
	}
	if !finiteNumber(x) || !finiteNumber(y) || !finiteNumber(w) || !finiteNumber(h) || w <= 0 || h <= 0 {
		return d.fail("gradient rect", "rectangle must have finite coordinates and positive size", core.ErrInvalidOption)
	}
	return d.paintGradient("gradient rect", g, func(p *page) {
		p.writef("%s %s %s %s re", pdfobj.Num(x*d.k), pdfobj.Num(p.heightPt-(y+h)*d.k), pdfobj.Num(w*d.k), pdfobj.Num(h*d.k))
	})
}

// GradientRoundedRect fills a rounded rectangle with a gradient. corners uses
// the same digits 1..4 as RoundedRect; empty rounds all corners.
func (d *Document) GradientRoundedRect(x, y, w, h, radius float64, corners string, g core.Gradient) error {
	if !d.ensurePage("gradient rounded rect") {
		return d.err
	}
	if !finiteNumber(x) || !finiteNumber(y) || !finiteNumber(w) || !finiteNumber(h) || w <= 0 || h <= 0 {
		return d.fail("gradient rounded rect", "rectangle must have finite coordinates and positive size", core.ErrInvalidOption)
	}
	if !finiteNumber(radius) || radius < 0 {
		return d.fail("gradient rounded rect", "radius must be finite and non-negative", core.ErrInvalidOption)
	}
	if radius <= 0 {
		return d.GradientRect(x, y, w, h, g)
	}
	return d.paintGradient("gradient rounded rect", g, func(p *page) {
		limit := math.Min(w, h) / 2
		r := radius
		if r > limit {
			r = limit
		}
		if corners == "" {
			corners = "1234"
		}
		start := func(px, py float64) {
			p.writef("%s %s m", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k))
		}
		line := func(px, py float64) {
			p.writef("%s %s l", pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k))
		}
		curve := func(c1x, c1y, c2x, c2y, px, py float64) {
			p.writef("%s %s %s %s %s %s c",
				pdfobj.Num(c1x*d.k), pdfobj.Num(p.heightPt-c1y*d.k),
				pdfobj.Num(c2x*d.k), pdfobj.Num(p.heightPt-c2y*d.k),
				pdfobj.Num(px*d.k), pdfobj.Num(p.heightPt-py*d.k))
		}
		const kk = 0.5522847498307936
		start(x, y+r)
		if strings.ContainsRune(corners, '1') {
			curve(x, y+r-kk*r, x+r-kk*r, y, x+r, y)
		} else {
			line(x, y)
			line(x+r, y)
		}
		line(x+w-r, y)
		if strings.ContainsRune(corners, '2') {
			curve(x+w-r+kk*r, y, x+w, y+r-kk*r, x+w, y+r)
		} else {
			line(x+w, y)
			line(x+w, y+r)
		}
		line(x+w, y+h-r)
		if strings.ContainsRune(corners, '3') {
			curve(x+w, y+h-r+kk*r, x+w-r+kk*r, y+h, x+w-r, y+h)
		} else {
			line(x+w, y+h)
			line(x+w-r, y+h)
		}
		line(x+r, y+h)
		if strings.ContainsRune(corners, '4') {
			curve(x+r-kk*r, y+h, x, y+h-r+kk*r, x, y+h-r)
		} else {
			line(x, y+h)
			line(x, y+h-r)
		}
		line(x, y+r)
		p.writef("h")
	})
}

// GradientEllipse fills a rotated ellipse with a gradient.
func (d *Document) GradientEllipse(x, y, rx, ry, degRotate float64, g core.Gradient) error {
	if !d.ensurePage("gradient ellipse") {
		return d.err
	}
	if !finiteNumber(x) || !finiteNumber(y) || !finiteNumber(rx) || !finiteNumber(ry) ||
		!finiteNumber(degRotate) || rx <= 0 || ry <= 0 {
		return d.fail("gradient ellipse", "ellipse must have finite center, non-negative rotation and positive radii", core.ErrInvalidOption)
	}
	return d.paintGradient("gradient ellipse", g, func(p *page) {
		const kk = 0.5522847498307936
		pts := [][2]float64{
			{x + rx, y},
			{x + rx, y + kk*ry}, {x + kk*rx, y + ry}, {x, y + ry},
			{x - kk*rx, y + ry}, {x - rx, y + kk*ry}, {x - rx, y},
			{x - rx, y - kk*ry}, {x - kk*rx, y - ry}, {x, y - ry},
			{x + kk*rx, y - ry}, {x + rx, y - kk*ry}, {x + rx, y},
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
			p.writef("%s %s %s %s %s %s c",
				pdfobj.Num(c1x), pdfobj.Num(c1y), pdfobj.Num(c2x), pdfobj.Num(c2y), pdfobj.Num(px), pdfobj.Num(py))
		}
		p.writef("h")
	})
}

// GradientCircle fills a circle with a gradient.
func (d *Document) GradientCircle(x, y, radius float64, g core.Gradient) error {
	return d.GradientEllipse(x, y, radius, radius, 0, g)
}

// GradientPolygon fills a closed polygon with a gradient.
func (d *Document) GradientPolygon(points []core.Point, g core.Gradient) error {
	if !d.ensurePage("gradient polygon") {
		return d.err
	}
	if len(points) < 3 {
		return d.fail("gradient polygon", "polygon requires at least three points", core.ErrInvalidOption)
	}
	for _, pt := range points {
		if !finiteNumber(pt.X) || !finiteNumber(pt.Y) {
			return d.fail("gradient polygon", "polygon points must be finite", core.ErrInvalidOption)
		}
	}
	return d.paintGradient("gradient polygon", g, func(p *page) {
		p.writef("%s %s m", pdfobj.Num(points[0].X*d.k), pdfobj.Num(p.heightPt-points[0].Y*d.k))
		for _, pt := range points[1:] {
			p.writef("%s %s l", pdfobj.Num(pt.X*d.k), pdfobj.Num(p.heightPt-pt.Y*d.k))
		}
		p.writef("h")
	})
}
