package pdfdoc

import "math"

// normalizeRedactRect orders rectangle coordinates and rejects non-finite or
// empty rectangles.
func normalizeRedactRect(r Rect) (Rect, bool) {
	if !finiteFloat(r.X1) || !finiteFloat(r.Y1) || !finiteFloat(r.X2) || !finiteFloat(r.Y2) {
		return Rect{}, false
	}
	if r.X1 > r.X2 {
		r.X1, r.X2 = r.X2, r.X1
	}
	if r.Y1 > r.Y2 {
		r.Y1, r.Y2 = r.Y2, r.Y1
	}
	if !(r.X2 > r.X1) || !(r.Y2 > r.Y1) {
		return Rect{}, false
	}
	return r, true
}

func rectsIntersect(a, b Rect) bool {
	return a.X1 <= b.X2 && a.X2 >= b.X1 && a.Y1 <= b.Y2 && a.Y2 >= b.Y1
}

func rectContainsRect(outer, inner Rect) bool {
	return inner.X1 >= outer.X1 && inner.X2 <= outer.X2 && inner.Y1 >= outer.Y1 && inner.Y2 <= outer.Y2
}

func rectIntersect(a, b Rect) (Rect, bool) {
	r := Rect{
		X1: math.Max(a.X1, b.X1),
		Y1: math.Max(a.Y1, b.Y1),
		X2: math.Min(a.X2, b.X2),
		Y2: math.Min(a.Y2, b.Y2),
	}
	if r.X2 <= r.X1 || r.Y2 <= r.Y1 {
		return Rect{}, false
	}
	return r, true
}

func expandRect(r Rect, margin float64) Rect {
	return Rect{X1: r.X1 - margin, Y1: r.Y1 - margin, X2: r.X2 + margin, Y2: r.Y2 + margin}
}

func quadBounds(quad [4]Point) Rect {
	r := Rect{X1: quad[0].X, Y1: quad[0].Y, X2: quad[0].X, Y2: quad[0].Y}
	for _, p := range quad[1:] {
		r.X1 = math.Min(r.X1, p.X)
		r.Y1 = math.Min(r.Y1, p.Y)
		r.X2 = math.Max(r.X2, p.X)
		r.Y2 = math.Max(r.Y2, p.Y)
	}
	return r
}

func rectCorners(r Rect) [4]Point {
	return [4]Point{
		{X: r.X1, Y: r.Y1},
		{X: r.X2, Y: r.Y1},
		{X: r.X2, Y: r.Y2},
		{X: r.X1, Y: r.Y2},
	}
}

// quadIntersectsRect tests a convex glyph quad against an axis-aligned
// rectangle using the separating axis theorem.
func quadIntersectsRect(quad [4]Point, rect Rect) bool {
	if !rectsIntersect(quadBounds(quad), rect) {
		return false
	}
	poly := rectCorners(rect)
	return convexPolygonsIntersect(quad[:], poly[:])
}

func convexPolygonsIntersect(a, b []Point) bool {
	const eps = 1e-9
	for _, poly := range [][]Point{a, b} {
		n := len(poly)
		for i := 0; i < n; i++ {
			p1 := poly[i]
			p2 := poly[(i+1)%n]
			edgeX := p2.X - p1.X
			edgeY := p2.Y - p1.Y
			if math.Abs(edgeX) < eps && math.Abs(edgeY) < eps {
				continue
			}
			axisX := -edgeY
			axisY := edgeX
			minA, maxA := projectPolygon(a, axisX, axisY)
			minB, maxB := projectPolygon(b, axisX, axisY)
			if maxA <= minB+eps || maxB <= minA+eps {
				return false
			}
		}
	}
	return true
}

func projectPolygon(poly []Point, axisX, axisY float64) (float64, float64) {
	minV := poly[0].X*axisX + poly[0].Y*axisY
	maxV := minV
	for _, p := range poly[1:] {
		v := p.X*axisX + p.Y*axisY
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	return minV, maxV
}

func matrixScale(m matrix) float64 {
	s1 := math.Hypot(m.a, m.b)
	s2 := math.Hypot(m.c, m.d)
	if s1 > s2 {
		return s1
	}
	return s2
}

func invertMatrix(m matrix) (matrix, bool) {
	det := m.a*m.d - m.b*m.c
	if math.Abs(det) < 1e-12 || !finiteFloat(det) {
		return matrix{}, false
	}
	inv := matrix{
		a: m.d / det,
		b: -m.b / det,
		c: -m.c / det,
		d: m.a / det,
	}
	inv.e = -(inv.a*m.e + inv.c*m.f)
	inv.f = -(inv.b*m.e + inv.d*m.f)
	if !finiteMatrix(inv) {
		return matrix{}, false
	}
	return inv, true
}

func transformRectCorners(r Rect, m matrix) [4]Point {
	corners := rectCorners(r)
	for i := range corners {
		corners[i] = m.apply(corners[i])
	}
	return corners
}

func polygonBounds(poly []Point) Rect {
	r := Rect{X1: poly[0].X, Y1: poly[0].Y, X2: poly[0].X, Y2: poly[0].Y}
	for _, p := range poly[1:] {
		r.X1 = math.Min(r.X1, p.X)
		r.Y1 = math.Min(r.Y1, p.Y)
		r.X2 = math.Max(r.X2, p.X)
		r.Y2 = math.Max(r.Y2, p.Y)
	}
	return r
}

func finitePoint(p Point) bool { return finiteFloat(p.X) && finiteFloat(p.Y) }
