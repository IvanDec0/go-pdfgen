package font

import "strings"

// NormalizeStyle folds aliases and orders bold/italic flags consistently.
func NormalizeStyle(style string) string {
	style = strings.ToUpper(strings.TrimSpace(style))
	style = strings.ReplaceAll(style, "U", "")
	style = strings.ReplaceAll(style, "S", "")
	if strings.Contains(style, "B") && strings.Contains(style, "I") {
		return "BI"
	}
	if strings.Contains(style, "B") {
		return "B"
	}
	if strings.Contains(style, "I") {
		return "I"
	}
	return ""
}

// CoreFaceFor resolves a PDF core font family/style. Empty family is invalid.
func CoreFaceFor(family, style string) (CoreFace, bool) {
	f := strings.ToLower(strings.TrimSpace(family))
	if f == "arial" {
		f = "helvetica"
	}
	key := f + NormalizeStyle(style)
	face, ok := coreFaces[key]
	return face, ok
}

// IsCoreFamily reports whether family names a built-in PDF font family.
func IsCoreFamily(family string) bool {
	f := strings.ToLower(strings.TrimSpace(family))
	if f == "arial" {
		f = "helvetica"
	}
	return f == "courier" || f == "helvetica" || f == "times" || f == "symbol" || f == "zapfdingbats"
}

// CoreWidth returns the width of text in 1000-unit glyph space for a core face.
func (f CoreFace) Width(text string) int {
	encoded := EncodeWinAnsi(text)
	total := 0
	for _, b := range encoded {
		total += int(f.Widths[b])
	}
	return total
}

// CoreEncode encodes text for a core face. Symbolic core fonts are 1:1 byte
// encoded; text faces use Windows-1252.
func (f CoreFace) Encode(text string) []byte {
	if f.PDFName == "Symbol" || f.PDFName == "ZapfDingbats" {
		return []byte(text)
	}
	return EncodeWinAnsi(text)
}
