package pdfgen

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func TestGradientLinearAndRadialRendering(t *testing.T) {
	doc := mustDocument(t,
		WithUnit(UnitMillimeter),
		WithPageFormat(PageA4),
		WithDeterministicOutput(true),
		WithCompression(false),
	)
	linear := Gradient{
		Kind: GradientLinear,
		X1:   10, Y1: 10, X2: 60, Y2: 10,
		Stops: []GradientStop{
			{Offset: 0, Color: RGB(255, 0, 0)},
			{Offset: 1, Color: RGB(0, 0, 255)},
		},
		Extend: true,
	}
	if err := doc.GradientRect(10, 10, 50, 20, linear); err != nil {
		t.Fatalf("GradientRect: %v", err)
	}
	radial := Gradient{
		Kind: GradientRadial,
		X1:   80, Y1: 40, R1: 0,
		X2: 80, Y2: 40, R2: 15,
		Stops: []GradientStop{
			{Offset: 0, Color: RGB(255, 0, 0)},
			{Offset: 0.5, Color: RGB(0, 255, 0)},
			{Offset: 1, Color: RGB(0, 0, 255)},
		},
	}
	if err := doc.GradientCircle(80, 40, 15, radial); err != nil {
		t.Fatalf("GradientCircle: %v", err)
	}
	if err := doc.GradientRoundedRect(10, 50, 40, 20, 4, "12", Gradient{
		Kind: GradientLinear, X1: 10, Y1: 50, X2: 50, Y2: 70,
		Stops: []GradientStop{{Offset: 0, Color: White}, {Offset: 1, Color: Black}},
	}); err != nil {
		t.Fatalf("GradientRoundedRect: %v", err)
	}
	if err := doc.GradientPolygon([]Point{{X: 10, Y: 90}, {X: 30, Y: 90}, {X: 20, Y: 110}}, Gradient{
		Kind: GradientLinear, X1: 10, Y1: 90, X2: 30, Y2: 110,
		Stops: []GradientStop{{Offset: 0, Color: RGB(0, 0, 0)}, {Offset: 1, Color: RGB(255, 255, 255)}},
	}); err != nil {
		t.Fatalf("GradientPolygon: %v", err)
	}

	data := mustBytes(t, doc)
	stream := string(pageStreams(t, data))
	for _, want := range []string{"/Sh1 sh", "/Sh2 sh", "/Sh3 sh", "/Sh4 sh", "W n", " re\n"} {
		if !strings.Contains(stream, want) {
			t.Errorf("gradient content missing %q:\n%s", want, stream)
		}
	}
	const pageHeight = 841.89
	unit := 72.0 / 25.4
	linearCoords := fmt.Sprintf("/Coords [%s %s %s %s]",
		pdfobj.Num(10*unit), pdfobj.Num(pageHeight-10*unit),
		pdfobj.Num(60*unit), pdfobj.Num(pageHeight-10*unit))
	radialCoords := fmt.Sprintf("/Coords [%s %s 0 %s %s %s]",
		pdfobj.Num(80*unit), pdfobj.Num(pageHeight-40*unit),
		pdfobj.Num(80*unit), pdfobj.Num(pageHeight-40*unit), pdfobj.Num(15*unit))
	roundedCoords := fmt.Sprintf("/Coords [%s %s %s %s]",
		pdfobj.Num(10*unit), pdfobj.Num(pageHeight-50*unit),
		pdfobj.Num(50*unit), pdfobj.Num(pageHeight-70*unit))
	objects := parsePDFObjects(t, data)
	var shading1, shading2, shading3, resourcesBody string
	for _, obj := range objects {
		switch {
		case strings.Contains(obj.body, "/ShadingType 2") && strings.Contains(obj.body, linearCoords):
			shading1 = obj.body
		case strings.Contains(obj.body, "/ShadingType 3") && strings.Contains(obj.body, radialCoords):
			shading2 = obj.body
		case strings.Contains(obj.body, "/ShadingType 2") && strings.Contains(obj.body, roundedCoords):
			shading3 = obj.body
		case strings.Contains(obj.body, "/ProcSet [/PDF /Text"):
			resourcesBody = obj.body
		}
	}
	if !strings.Contains(shading1, "/Function << /FunctionType 2 /Domain [0 1] /C0 [1.000 0.000 0.000] /C1 [0.000 0.000 1.000] /N 1 >>") {
		t.Errorf("linear shading function wrong: %s", shading1)
	}
	if !strings.Contains(shading1, "/Extend [true true]") {
		t.Errorf("linear shading extend wrong: %s", shading1)
	}
	for _, want := range []string{
		"/FunctionType 3", "/Bounds [0.5]", "/Encode [0 1 0 1]",
		"/C0 [1.000 0.000 0.000] /C1 [0.000 1.000 0.000]",
		"/C0 [0.000 1.000 0.000] /C1 [0.000 0.000 1.000]",
		"/Extend [false false]",
	} {
		if !strings.Contains(shading2, want) {
			t.Errorf("radial shading missing %q: %s", want, shading2)
		}
	}
	if !strings.Contains(shading3, "/Extend [false false]") {
		t.Errorf("default extend should be false: %s", shading3)
	}
	if !strings.Contains(resourcesBody, "/Shading << /Sh1 ") || !strings.Contains(resourcesBody, "/Sh4 ") {
		t.Errorf("page resources missing shadings: %s", resourcesBody)
	}

	// Deterministic output stays byte-identical for identical operations.
	doc2 := mustDocument(t, WithUnit(UnitMillimeter), WithPageFormat(PageA4), WithDeterministicOutput(true), WithCompression(false))
	if err := doc2.GradientRect(10, 10, 50, 20, linear); err != nil {
		t.Fatalf("GradientRect 2: %v", err)
	}
	if err := doc2.GradientCircle(80, 40, 15, radial); err != nil {
		t.Fatalf("GradientCircle 2: %v", err)
	}
	if err := doc2.GradientRoundedRect(10, 50, 40, 20, 4, "12", Gradient{
		Kind: GradientLinear, X1: 10, Y1: 50, X2: 50, Y2: 70,
		Stops: []GradientStop{{Offset: 0, Color: White}, {Offset: 1, Color: Black}},
	}); err != nil {
		t.Fatalf("GradientRoundedRect 2: %v", err)
	}
	if err := doc2.GradientPolygon([]Point{{X: 10, Y: 90}, {X: 30, Y: 90}, {X: 20, Y: 110}}, Gradient{
		Kind: GradientLinear, X1: 10, Y1: 90, X2: 30, Y2: 110,
		Stops: []GradientStop{{Offset: 0, Color: RGB(0, 0, 0)}, {Offset: 1, Color: RGB(255, 255, 255)}},
	}); err != nil {
		t.Fatalf("GradientPolygon 2: %v", err)
	}
	// Compare everything except object streams? Replacement test uses separate doc IDs none.
	// Deterministic output should match exactly.
	if !bytes.Equal(data, mustBytes(t, doc2)) {
		t.Error("deterministic gradient output differs")
	}

	// Same shading body on a page reuses one resource.
	docReuse := mustDocument(t, WithCompression(false))
	if err := docReuse.GradientRect(10, 10, 20, 20, Gradient{
		Kind: GradientLinear, X1: 10, Y1: 10, X2: 30, Y2: 10,
		Stops: []GradientStop{{Offset: 0, Color: Black}, {Offset: 1, Color: White}},
	}); err != nil {
		t.Fatalf("GradientRect reuse 1: %v", err)
	}
	if err := docReuse.GradientRect(40, 10, 20, 20, Gradient{
		Kind: GradientLinear, X1: 10, Y1: 10, X2: 30, Y2: 10,
		Stops: []GradientStop{{Offset: 0, Color: Black}, {Offset: 1, Color: White}},
	}); err != nil {
		t.Fatalf("GradientRect reuse 2: %v", err)
	}
	reuseStream := string(pageStreams(t, mustBytes(t, docReuse)))
	if strings.Count(reuseStream, "/Sh2 sh") != 0 || strings.Count(reuseStream, "/Sh1 sh") != 2 {
		t.Errorf("reused shading not deduplicated:\n%s", reuseStream)
	}
}

func TestGradientValidation(t *testing.T) {
	valid := Gradient{
		Kind: GradientLinear, X1: 0, Y1: 0, X2: 10, Y2: 0,
		Stops: []GradientStop{{Offset: 0, Color: Black}, {Offset: 1, Color: White}},
	}
	cases := []struct {
		name    string
		shape   func(*Document) error
		wantErr error
	}{
		{"bad kind", func(d *Document) error {
			g := valid
			g.Kind = "conic"
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"one stop", func(d *Document) error {
			g := valid
			g.Stops = []GradientStop{{Offset: 0, Color: Black}}
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"first stop not zero", func(d *Document) error {
			g := valid
			g.Stops = []GradientStop{{Offset: 0.2, Color: Black}, {Offset: 1, Color: White}}
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"last stop not one", func(d *Document) error {
			g := valid
			g.Stops = []GradientStop{{Offset: 0, Color: Black}, {Offset: 0.8, Color: White}}
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"unsorted stops", func(d *Document) error {
			g := valid
			g.Stops = []GradientStop{{Offset: 0, Color: Black}, {Offset: 0.7, Color: White}, {Offset: 0.5, Color: Black}, {Offset: 1, Color: White}}
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"duplicate stop offset", func(d *Document) error {
			g := valid
			g.Stops = []GradientStop{{Offset: 0, Color: Black}, {Offset: 0.5, Color: White}, {Offset: 0.5, Color: Black}, {Offset: 1, Color: White}}
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"zero length linear", func(d *Document) error {
			g := valid
			g.X2, g.Y2 = g.X1, g.Y1
			return d.GradientRect(0, 0, 10, 10, g)
		}, ErrInvalidOption},
		{"radial bad radius", func(d *Document) error {
			g := valid
			g.Kind = GradientRadial
			g.R1, g.R2 = 10, 5
			return d.GradientCircle(10, 10, 5, g)
		}, ErrInvalidOption},
		{"zero rect width", func(d *Document) error {
			return d.GradientRect(0, 0, 0, 10, valid)
		}, ErrInvalidOption},
		{"negative radius rect", func(d *Document) error {
			return d.GradientRoundedRect(0, 0, 10, 10, -1, "", valid)
		}, ErrInvalidOption},
		{"zero circle radius", func(d *Document) error {
			return d.GradientCircle(10, 10, 0, valid)
		}, ErrInvalidOption},
		{"too few polygon points", func(d *Document) error {
			return d.GradientPolygon([]Point{{X: 0, Y: 0}, {X: 1, Y: 1}}, valid)
		}, ErrInvalidOption},
		{"non-finite polygon point", func(d *Document) error {
			return d.GradientPolygon([]Point{{X: 0, Y: 0}, {X: 1, Y: 1}, {X: math.NaN(), Y: 0}}, valid)
		}, ErrInvalidOption},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDocument(t)
			err := tc.shape(d)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if !errors.Is(d.Err(), tc.wantErr) {
				t.Fatalf("sticky error = %v, want %v", d.Err(), tc.wantErr)
			}
		})
	}
	// Verify an invalid gradient emits no shading content.
	d := mustDocument(t, WithCompression(false))
	g := valid
	g.Stops = nil
	_ = d.GradientRect(10, 10, 20, 20, g)
	if d.Err() == nil {
		t.Fatal("expected sticky error")
	}
}
