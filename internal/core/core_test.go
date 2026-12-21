package core

import "testing"

func TestUnitsAndPageFormats(t *testing.T) {
	for _, tc := range []struct {
		unit Unit
		pt   float64
	}{
		{UnitPoint, 1}, {UnitMillimeter, 72.0 / 25.4}, {UnitCentimeter, 72.0 / 2.54}, {UnitInch, 72},
	} {
		scale, ok := tc.unit.Scale()
		if !ok || scale != tc.pt {
			t.Errorf("%q.Scale() = %v, %v; want %v", tc.unit, scale, ok, tc.pt)
		}
	}
	if _, ok := Unit("px").Scale(); ok {
		t.Error("unsupported unit resolved")
	}

	for _, name := range []string{"a4", "A4", " letter ", "legal", "tabloid"} {
		format, ok := ParsePageFormat(name)
		if !ok {
			t.Errorf("ParsePageFormat(%q) failed", name)
		}
		if size, ok := StandardSize(format); !ok || size.Width <= 0 || size.Height <= 0 {
			t.Errorf("StandardSize(%q) = %+v, %v", format, size, ok)
		}
	}
	if _, ok := ParsePageFormat("B5"); ok {
		t.Error("unknown page format accepted")
	}
	if _, ok := StandardSize(PageFormat("unknown")); ok {
		t.Error("unknown page format size resolved")
	}
	for _, format := range []PageFormat{PageA1, PageA2, PageA3, PageA4, PageA5, PageA6, PageLetter, PageLegal, PageTabloid} {
		size, ok := StandardSize(format)
		if !ok || size.Width > size.Height {
			t.Errorf("portrait standard size %q = %+v, %v", format, size, ok)
		}
	}
}

func TestColorsAndDefaults(t *testing.T) {
	if got := RGB(1, 2, 3).Hex(); got != "#010203" {
		t.Errorf("Color.Hex() = %q", got)
	}
	if Black != (Color{}) || White != (Color{255, 255, 255}) {
		t.Errorf("basic colors = %+v / %+v", Black, White)
	}
	cfg := DefaultConfig()
	if cfg.Unit != UnitMillimeter || cfg.Orientation != Portrait || cfg.PageFormat != PageA4 ||
		cfg.AutoPageBreak == nil || !*cfg.AutoPageBreak || !cfg.Compression {
		t.Errorf("DefaultConfig() = %+v", cfg)
	}
	cfg = DefaultConfig()
	WithUnit(UnitInch)(&cfg)
	WithOrientation(Landscape)(&cfg)
	WithPageFormat(PageLetter)(&cfg)
	WithCustomSize(100, 200)(&cfg)
	WithMargins(1, 2, 3)(&cfg)
	WithAutoPageBreak(false, 15)(&cfg)
	WithCompression(false)(&cfg)
	WithDeterministicOutput(true)(&cfg)
	WithMetadata(Metadata{Title: "T", Language: "es"})(&cfg)
	if cfg.Unit != UnitInch || cfg.Orientation != Landscape || cfg.PageFormat != PageLetter ||
		cfg.CustomSize == nil || cfg.CustomSize.Width != 100 || cfg.CustomSize.Height != 200 ||
		cfg.Margins == nil || cfg.Margins.Left != 1 || cfg.Margins.Top != 2 || cfg.Margins.Right != 3 ||
		cfg.AutoPageBreak == nil || *cfg.AutoPageBreak || cfg.AutoPageBreakMargin == nil || *cfg.AutoPageBreakMargin != 15 ||
		cfg.Compression || !cfg.Deterministic || cfg.Metadata.Title != "T" || cfg.Metadata.Language != "es" {
		t.Errorf("options produced %+v", cfg)
	}
	// WithPageFormat clears a custom size again.
	WithPageFormat(PageA4)(&cfg)
	if cfg.CustomSize != nil {
		t.Error("WithPageFormat must clear CustomSize")
	}
}
