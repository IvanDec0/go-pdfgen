package pdfdoc

import (
	"strings"
	"unicode/utf8"
)

// Redaction text matching uses NFKC normalization. The standard library does
// not provide Unicode normalization tables, so this file carries a compact
// pure-Go implementation covering the canonical decompositions for Latin,
// Greek and Cyrillic accented letters plus the compatibility mappings most
// commonly found in PDF text (fullwidth forms, ligatures, typographic spaces,
// superscripts and subscripts). Hangul syllables are handled algorithmically.
// Unmapped characters pass through unchanged, which preserves exact matching
// for scripts without decomposition mappings.

var canonicalDecomposition = map[rune]string{
	// Latin-1 Supplement.
	0x00C0: "A\u0300", 0x00C1: "A\u0301", 0x00C2: "A\u0302", 0x00C3: "A\u0303",
	0x00C4: "A\u0308", 0x00C5: "A\u030A", 0x00C7: "C\u0327",
	0x00C8: "E\u0300", 0x00C9: "E\u0301", 0x00CA: "E\u0302", 0x00CB: "E\u0308",
	0x00CC: "I\u0300", 0x00CD: "I\u0301", 0x00CE: "I\u0302", 0x00CF: "I\u0308",
	0x00D1: "N\u0303",
	0x00D2: "O\u0300", 0x00D3: "O\u0301", 0x00D4: "O\u0302", 0x00D5: "O\u0303",
	0x00D6: "O\u0308",
	0x00D9: "U\u0300", 0x00DA: "U\u0301", 0x00DB: "U\u0302", 0x00DC: "U\u0308",
	0x00DD: "Y\u0301",
	0x00E0: "a\u0300", 0x00E1: "a\u0301", 0x00E2: "a\u0302", 0x00E3: "a\u0303",
	0x00E4: "a\u0308", 0x00E5: "a\u030A", 0x00E7: "c\u0327",
	0x00E8: "e\u0300", 0x00E9: "e\u0301", 0x00EA: "e\u0302", 0x00EB: "e\u0308",
	0x00EC: "i\u0300", 0x00ED: "i\u0301", 0x00EE: "i\u0302", 0x00EF: "i\u0308",
	0x00F1: "n\u0303",
	0x00F2: "o\u0300", 0x00F3: "o\u0301", 0x00F4: "o\u0302", 0x00F5: "o\u0303",
	0x00F6: "o\u0308",
	0x00F9: "u\u0300", 0x00FA: "u\u0301", 0x00FB: "u\u0302", 0x00FC: "u\u0308",
	0x00FD: "y\u0301", 0x00FF: "y\u0308",

	// Latin Extended-A.
	0x0100: "A\u0304", 0x0101: "a\u0304", 0x0102: "A\u0306", 0x0103: "a\u0306",
	0x0104: "A\u0328", 0x0105: "a\u0328", 0x0106: "C\u0301", 0x0107: "c\u0301",
	0x0108: "C\u0302", 0x0109: "c\u0302", 0x010A: "C\u0307", 0x010B: "c\u0307",
	0x010C: "C\u030C", 0x010D: "c\u030C", 0x010E: "D\u030C", 0x010F: "d\u030C",
	0x0112: "E\u0304", 0x0113: "e\u0304", 0x0114: "E\u0306", 0x0115: "e\u0306",
	0x0116: "E\u0307", 0x0117: "e\u0307", 0x0118: "E\u0328", 0x0119: "e\u0328",
	0x011A: "E\u030C", 0x011B: "e\u030C", 0x011C: "G\u0302", 0x011D: "g\u0302",
	0x011E: "G\u0306", 0x011F: "g\u0306", 0x0120: "G\u0307", 0x0121: "g\u0307",
	0x0122: "G\u0327", 0x0123: "g\u0327", 0x0124: "H\u0302", 0x0125: "h\u0302",
	0x0128: "I\u0303", 0x0129: "i\u0303", 0x012A: "I\u0304", 0x012B: "i\u0304",
	0x012C: "I\u0306", 0x012D: "i\u0306", 0x012E: "I\u0328", 0x012F: "i\u0328",
	0x0130: "I\u0307", 0x0134: "J\u0302", 0x0135: "j\u0302",
	0x0136: "K\u0327", 0x0137: "k\u0327", 0x0139: "L\u0301", 0x013A: "l\u0301",
	0x013B: "L\u0327", 0x013C: "l\u0327", 0x013D: "L\u030C", 0x013E: "l\u030C",
	0x0143: "N\u0301", 0x0144: "n\u0301", 0x0145: "N\u0327", 0x0146: "n\u0327",
	0x0147: "N\u030C", 0x0148: "n\u030C", 0x014C: "O\u0304", 0x014D: "o\u0304",
	0x014E: "O\u0306", 0x014F: "o\u0306", 0x0150: "O\u030B", 0x0151: "o\u030B",
	0x0154: "R\u0301", 0x0155: "r\u0301", 0x0156: "R\u0327", 0x0157: "r\u0327",
	0x0158: "R\u030C", 0x0159: "r\u030C", 0x015A: "S\u0301", 0x015B: "s\u0301",
	0x015C: "S\u0302", 0x015D: "s\u0302", 0x015E: "S\u0327", 0x015F: "s\u0327",
	0x0160: "S\u030C", 0x0161: "s\u030C", 0x0162: "T\u0327", 0x0163: "t\u0327",
	0x0164: "T\u030C", 0x0165: "t\u030C", 0x0168: "U\u0303", 0x0169: "u\u0303",
	0x016A: "U\u0304", 0x016B: "u\u0304", 0x016C: "U\u0306", 0x016D: "u\u0306",
	0x016E: "U\u030A", 0x016F: "u\u030A", 0x0170: "U\u030B", 0x0171: "u\u030B",
	0x0172: "U\u0328", 0x0173: "u\u0328", 0x0174: "W\u0302", 0x0175: "w\u0302",
	0x0176: "Y\u0302", 0x0177: "y\u0302", 0x0178: "Y\u0308",
	0x0179: "Z\u0301", 0x017A: "z\u0301", 0x017B: "Z\u0307", 0x017C: "z\u0307",
	0x017D: "Z\u030C", 0x017E: "z\u030C",

	// Greek.
	0x0386: "\u0391\u0301", 0x0388: "\u0395\u0301", 0x0389: "\u0397\u0301",
	0x038A: "\u0399\u0301", 0x038C: "\u039F\u0301", 0x038E: "\u03A5\u0301",
	0x038F: "\u03A9\u0301", 0x0390: "\u03B9\u0308\u0301",
	0x03AA: "\u0399\u0308", 0x03AB: "\u03A5\u0308",
	0x03AC: "\u03B1\u0301", 0x03AD: "\u03B5\u0301", 0x03AE: "\u03B7\u0301",
	0x03AF: "\u03B9\u0301", 0x03B0: "\u03C5\u0308\u0301",
	0x03CA: "\u03B9\u0308", 0x03CB: "\u03C5\u0308",
	0x03CC: "\u03BF\u0301", 0x03CD: "\u03C5\u0301", 0x03CE: "\u03C9\u0301",

	// Cyrillic.
	0x0401: "\u0415\u0308", 0x0451: "\u0435\u0308",
	0x0419: "\u0418\u0306", 0x0439: "\u0438\u0306",
	0x0457: "\u0456\u0308",

	// Compatibility singletons and spaces.
	0x00A0: " ", 0x00AD: "",
	0x00AA: "a", 0x00BA: "o",
	0x00B2: "2", 0x00B3: "3", 0x00B9: "1",
	0x00B5: "\u03BC",
	0x00BC: "1\u20444", 0x00BD: "1\u20442", 0x00BE: "3\u20444",
	0x2011: "\u2010", 0x2024: ".", 0x2025: "..", 0x2026: "...",
	0x3000: " ",
	0x2126: "\u03A9", 0x212A: "K", 0x212B: "A\u030A",

	// Ligatures.
	0xFB00: "ff", 0xFB01: "fi", 0xFB02: "fl", 0xFB03: "ffi",
	0xFB04: "ffl", 0xFB05: "st", 0xFB06: "st",
	0x017F: "s",

	// Superscripts and subscripts.
	0x2070: "0", 0x2071: "i", 0x2074: "4", 0x2075: "5", 0x2076: "6",
	0x2077: "7", 0x2078: "8", 0x2079: "9", 0x207A: "+", 0x207B: "-",
	0x207C: "=", 0x207D: "(", 0x207E: ")", 0x207F: "n",
	0x2080: "0", 0x2081: "1", 0x2082: "2", 0x2083: "3", 0x2084: "4",
	0x2085: "5", 0x2086: "6", 0x2087: "7", 0x2088: "8", 0x2089: "9",
	0x208A: "+", 0x208B: "-", 0x208C: "=", 0x208D: "(", 0x208E: ")",
}

var compatibilityDecomposition = map[rune]string{}

var compositionPairs map[[2]rune]rune

func init() {
	// Fullwidth ASCII forms U+FF01..U+FF5E map to ASCII 0x21..0x7E.
	for r := rune(0xFF01); r <= 0xFF5E; r++ {
		compatibilityDecomposition[r] = string(rune(r - 0xFF01 + 0x21))
	}
	// Fullwidth space and some common fullwidth symbols.
	compatibilityDecomposition[0xFF5F] = "\u2985"
	compatibilityDecomposition[0xFF60] = "\u2986"
	// Superscript/subscript letters, circled digits and Roman numerals are
	// useful for PDF text produced by office suites.
	compatLetters := map[rune]string{
		0x2090: "a", 0x2091: "e", 0x2092: "o", 0x2093: "x", 0x2094: "\u0259",
		0x2095: "h", 0x2096: "k", 0x2097: "l", 0x2098: "m", 0x2099: "n",
		0x209A: "p", 0x209B: "s", 0x209C: "t",
	}
	for r, s := range compatLetters {
		compatibilityDecomposition[r] = s
	}
	digits := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9"}
	for i, digit := range digits {
		compatibilityDecomposition[rune(0x2460+i)] = digit
		compatibilityDecomposition[rune(0x2474+i)] = "(" + digit + ")"
	}
	roman := []string{"I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII"}
	for i, r := range roman {
		compatibilityDecomposition[rune(0x2160+i)] = r
		lower := make([]rune, 0, len(r))
		for _, c := range r {
			lower = append(lower, c+('a'-'A'))
		}
		compatibilityDecomposition[rune(0x2170+i)] = string(lower)
	}
	// Multi-character compatibility entries from canonicalDecomposition.
	for r, s := range canonicalDecomposition {
		if r >= 0x00BC && r <= 0x00BE || r == 0x2024 || r == 0x2025 || r == 0x2026 ||
			r == 0xFB00 || r == 0xFB01 || r == 0xFB02 || r == 0xFB03 ||
			r == 0xFB04 || r == 0xFB05 || r == 0xFB06 || r == 0x017F ||
			r == 0x212B || r == 0x00A0 || r == 0x00AD {
			compatibilityDecomposition[r] = s
			delete(canonicalDecomposition, r)
		}
	}
	compositionPairs = make(map[[2]rune]rune)
	for r, s := range canonicalDecomposition {
		runes := []rune(s)
		if len(runes) == 2 {
			compositionPairs[[2]rune{runes[0], runes[1]}] = r
		}
	}
}

func isHangulSyllable(r rune) bool { return r >= 0xAC00 && r <= 0xD7A3 }

func decomposeRune(r rune, out []rune, depth int) []rune {
	if depth > 4 {
		return append(out, r)
	}
	if isHangulSyllable(r) {
		index := r - 0xAC00
		l := rune(0x1100 + index/588)
		v := rune(0x1161 + (index%588)/28)
		out = append(out, l, v)
		if t := index % 28; t != 0 {
			out = append(out, rune(0x11A7+t))
		}
		return out
	}
	if s, ok := canonicalDecomposition[r]; ok {
		for _, sub := range []rune(s) {
			out = decomposeRune(sub, out, depth+1)
		}
		return out
	}
	if s, ok := compatibilityDecomposition[r]; ok {
		for _, sub := range []rune(s) {
			out = decomposeRune(sub, out, depth+1)
		}
		return out
	}
	return append(out, r)
}

func combiningClass(r rune) int {
	switch {
	case r >= 0x0300 && r <= 0x0314:
		return 230
	case r == 0x0315:
		return 232
	case r >= 0x0316 && r <= 0x0319:
		return 220
	case r == 0x031A:
		return 232
	case r == 0x031B:
		return 216
	case r >= 0x031C && r <= 0x0320:
		return 220
	case r >= 0x0321 && r <= 0x0322:
		return 202
	case r >= 0x0323 && r <= 0x0326:
		return 220
	case r >= 0x0327 && r <= 0x0328:
		return 202
	case r >= 0x0329 && r <= 0x0333:
		return 220
	case r >= 0x0334 && r <= 0x0338:
		return 1
	case r >= 0x0339 && r <= 0x033C:
		return 220
	case r >= 0x033D && r <= 0x0344:
		return 230
	case r == 0x0345:
		return 240
	case r >= 0x0346 && r <= 0x034E:
		return 230
	case r >= 0x034F && r <= 0x0360:
		return 0
	case r >= 0x0361 && r <= 0x0362:
		return 234
	case r >= 0x0363 && r <= 0x036F:
		return 230
	case r >= 0x0591 && r <= 0x05BD, r == 0x05BF, r >= 0x05C1 && r <= 0x05C2:
		return 220
	case r >= 0x064B && r <= 0x065F:
		return 220
	case r >= 0x0670 && r <= 0x0670:
		return 35
	case r >= 0x0610 && r <= 0x061A:
		return 230
	case r >= 0x1AB0 && r <= 0x1AFF:
		return 230
	case r >= 0x1DC0 && r <= 0x1DFF:
		return 230
	case r >= 0x20D0 && r <= 0x20F0:
		return 230
	case r >= 0xFE20 && r <= 0xFE2F:
		return 230
	}
	return 0
}

func canonicalOrder(runes []rune) {
	// Stable insertion sort by combining class within sequences of non-starters.
	for i := 1; i < len(runes); i++ {
		class := combiningClass(runes[i])
		if class == 0 {
			continue
		}
		j := i
		for j > 0 {
			prevClass := combiningClass(runes[j-1])
			if prevClass == 0 || prevClass <= class {
				break
			}
			runes[j], runes[j-1] = runes[j-1], runes[j]
			j--
		}
	}
}

func composeHangul(first, second rune) (rune, bool) {
	if first >= 0x1100 && first <= 0x1112 && second >= 0x1161 && second <= 0x1175 {
		lIndex := first - 0x1100
		vIndex := second - 0x1161
		return 0xAC00 + lIndex*588 + vIndex*28, true
	}
	if first >= 0xAC00 && first <= 0xD7A3 && (first-0xAC00)%28 == 0 && second >= 0x11A8 && second <= 0x11C2 {
		tIndex := second - 0x11A7
		return first + tIndex, true
	}
	return 0, false
}

func composeRunes(runes []rune) []rune {
	if len(runes) == 0 {
		return runes
	}
	out := make([]rune, 0, len(runes))
	starterPos := -1
	lastClass := 0
	for _, r := range runes {
		class := combiningClass(r)
		if starterPos >= 0 && (lastClass < class || lastClass == 0) {
			if composed, ok := compositionPairs[[2]rune{out[starterPos], r}]; ok {
				out[starterPos] = composed
				continue
			}
			if composed, ok := composeHangul(out[starterPos], r); ok {
				out[starterPos] = composed
				continue
			}
		}
		if class == 0 {
			starterPos = len(out)
			lastClass = 0
		} else {
			lastClass = class
		}
		out = append(out, r)
	}
	return out
}

type mappedRune struct {
	r  rune
	lo int // inclusive source glyph index
	hi int // inclusive source glyph index
}

type glyphSourceSpan struct {
	startByte int
	endByte   int
	loGlyph   int
	hiGlyph   int
}

func decomposeMapped(r rune, glyph int, out []mappedRune, depth int) []mappedRune {
	if depth > 4 {
		return append(out, mappedRune{r: r, lo: glyph, hi: glyph})
	}
	if isHangulSyllable(r) {
		index := r - 0xAC00
		l := rune(0x1100 + index/588)
		v := rune(0x1161 + (index%588)/28)
		out = append(out, mappedRune{r: l, lo: glyph, hi: glyph}, mappedRune{r: v, lo: glyph, hi: glyph})
		if t := index % 28; t != 0 {
			out = append(out, mappedRune{r: rune(0x11A7 + t), lo: glyph, hi: glyph})
		}
		return out
	}
	if s, ok := canonicalDecomposition[r]; ok {
		for _, sub := range []rune(s) {
			out = decomposeMapped(sub, glyph, out, depth+1)
		}
		return out
	}
	if s, ok := compatibilityDecomposition[r]; ok {
		for _, sub := range []rune(s) {
			out = decomposeMapped(sub, glyph, out, depth+1)
		}
		return out
	}
	return append(out, mappedRune{r: r, lo: glyph, hi: glyph})
}

func canonicalOrderMapped(runes []mappedRune) {
	for i := 1; i < len(runes); i++ {
		class := combiningClass(runes[i].r)
		if class == 0 {
			continue
		}
		j := i
		for j > 0 {
			prevClass := combiningClass(runes[j-1].r)
			if prevClass == 0 || prevClass <= class {
				break
			}
			runes[j], runes[j-1] = runes[j-1], runes[j]
			j--
		}
	}
}

func composeMapped(runes []mappedRune) []mappedRune {
	if len(runes) == 0 {
		return runes
	}
	out := make([]mappedRune, 0, len(runes))
	starterPos := -1
	lastClass := 0
	for _, item := range runes {
		class := combiningClass(item.r)
		if starterPos >= 0 && (lastClass < class || lastClass == 0) {
			if composed, ok := compositionPairs[[2]rune{out[starterPos].r, item.r}]; ok {
				out[starterPos].r = composed
				if item.lo < out[starterPos].lo {
					out[starterPos].lo = item.lo
				}
				if item.hi > out[starterPos].hi {
					out[starterPos].hi = item.hi
				}
				continue
			}
			if composed, ok := composeHangul(out[starterPos].r, item.r); ok {
				out[starterPos].r = composed
				if item.lo < out[starterPos].lo {
					out[starterPos].lo = item.lo
				}
				if item.hi > out[starterPos].hi {
					out[starterPos].hi = item.hi
				}
				continue
			}
		}
		if class == 0 {
			starterPos = len(out)
			lastClass = 0
		} else {
			lastClass = class
		}
		out = append(out, item)
	}
	return out
}

// normalizeGlyphTexts normalizes the concatenation of per-glyph texts and
// returns byte spans mapping normalized text back to source glyph ranges.
// Composition can merge a base glyph and a following combining-mark glyph;
// the resulting span covers both glyphs.
func normalizeGlyphTexts(texts []string) (string, []glyphSourceSpan) {
	combined := make([]mappedRune, 0, len(texts))
	for glyphIndex, text := range texts {
		for _, r := range text {
			combined = decomposeMapped(r, glyphIndex, combined, 0)
		}
	}
	if len(combined) == 0 {
		return "", nil
	}
	canonicalOrderMapped(combined)
	composed := composeMapped(combined)
	var b strings.Builder
	spans := make([]glyphSourceSpan, 0, len(composed))
	for _, item := range composed {
		start := b.Len()
		b.WriteRune(item.r)
		spans = append(spans, glyphSourceSpan{
			startByte: start, endByte: b.Len(), loGlyph: item.lo, hiGlyph: item.hi,
		})
	}
	return b.String(), spans
}

// normalizeNFKC returns the NFKC-normalized form of s using the compact
// normalization tables in this package.
func normalizeNFKC(s string) string {
	if s == "" {
		return ""
	}
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	decomposed := make([]rune, 0, len(s))
	for _, r := range s {
		decomposed = decomposeRune(r, decomposed, 0)
	}
	canonicalOrder(decomposed)
	composed := composeRunes(decomposed)
	return string(composed)
}
