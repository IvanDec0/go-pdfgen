package font

import "unicode/utf8"

// winAnsiSpecial maps Unicode code points that live in the 0x80..0x9F range of
// Windows-1252 (WinAnsiEncoding) to their byte values.
var winAnsiSpecial = map[rune]byte{
	'\u20AC': 0x80, '\u201A': 0x82, '\u0192': 0x83, '\u201E': 0x84,
	'\u2026': 0x85, '\u2020': 0x86, '\u2021': 0x87, '\u02C6': 0x88,
	'\u2030': 0x89, '\u0160': 0x8A, '\u2039': 0x8B, '\u0152': 0x8C,
	'\u017D': 0x8E, '\u2018': 0x91, '\u2019': 0x92, '\u201C': 0x93,
	'\u201D': 0x94, '\u2022': 0x95, '\u2013': 0x96, '\u2014': 0x97,
	'\u02DC': 0x98, '\u2122': 0x99, '\u0161': 0x9A, '\u203A': 0x9B,
	'\u0153': 0x9C, '\u017E': 0x9E, '\u0178': 0x9F,
}

// EncodeWinAnsi converts UTF-8 text to Windows-1252 bytes for PDF core fonts.
// Unsupported runes are replaced with '?'.
func EncodeWinAnsi(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			out = append(out, '?')
		case r >= 0x20 && r <= 0x7E:
			out = append(out, byte(r))
		case r >= 0xA0 && r <= 0xFF:
			out = append(out, byte(r))
		default:
			if b, ok := winAnsiSpecial[r]; ok {
				out = append(out, b)
			} else {
				out = append(out, '?')
			}
		}
	}
	return out
}

// WinAnsiRune returns the Unicode rune (used by tests and text extraction).
func WinAnsiRune(b byte) rune {
	if b < 0x80 || b >= 0xA0 {
		return rune(b)
	}
	for r, mapped := range winAnsiSpecial {
		if mapped == b {
			return r
		}
	}
	return utf8.RuneError
}
