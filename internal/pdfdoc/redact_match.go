package pdfdoc

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

type redactGlyph struct {
	Text     string
	Quad     [4]Point
	Width    float64
	Size     float64
	Unmapped bool
}

func (g redactGlyph) bounds() Rect { return quadBounds(g.Quad) }

type normalizedGlyphText struct {
	text  string
	spans []glyphSourceSpan
}

func buildNormalizedGlyphText(glyphs []redactGlyph) normalizedGlyphText {
	texts := make([]string, len(glyphs))
	for i := range glyphs {
		texts[i] = glyphs[i].Text
	}
	text, spans := normalizeGlyphTexts(texts)
	return normalizedGlyphText{text: text, spans: spans}
}

type pageTextMatch struct {
	startByte, endByte   int
	startGlyph, endGlyph int
	text                 string
}

func glyphRangeForMatch(spans []glyphSourceSpan, startByte, endByte int) (int, int, bool) {
	if endByte <= startByte {
		return 0, 0, false
	}
	startGlyph, endGlyph := -1, 0
	for _, span := range spans {
		if span.endByte <= span.startByte {
			continue
		}
		if span.endByte <= startByte {
			continue
		}
		if span.startByte >= endByte {
			break
		}
		if startGlyph < 0 || span.loGlyph < startGlyph {
			startGlyph = span.loGlyph
		}
		if span.hiGlyph+1 > endGlyph {
			endGlyph = span.hiGlyph + 1
		}
	}
	if startGlyph < 0 || endGlyph <= startGlyph {
		return 0, 0, false
	}
	return startGlyph, endGlyph, true
}

func findTermMatches(glyphs []redactGlyph, termNorm string) []pageTextMatch {
	if termNorm == "" || len(glyphs) == 0 {
		return nil
	}
	norm := buildNormalizedGlyphText(glyphs)
	if !strings.Contains(norm.text, termNorm) {
		return nil
	}
	var matches []pageTextMatch
	offset := 0
	for offset <= len(norm.text)-len(termNorm) {
		index := strings.Index(norm.text[offset:], termNorm)
		if index < 0 {
			break
		}
		start := offset + index
		end := start + len(termNorm)
		if startGlyph, endGlyph, ok := glyphRangeForMatch(norm.spans, start, end); ok {
			matches = append(matches, pageTextMatch{
				startByte: start, endByte: end,
				startGlyph: startGlyph, endGlyph: endGlyph,
				text: norm.text[start:end],
			})
		}
		_, size := utf8.DecodeRuneInString(norm.text[start:])
		if size <= 0 {
			size = 1
		}
		offset = start + size
	}
	return matches
}

func findRegexMatches(glyphs []redactGlyph, re *regexp.Regexp) []pageTextMatch {
	if re == nil || len(glyphs) == 0 {
		return nil
	}
	norm := buildNormalizedGlyphText(glyphs)
	indices := re.FindAllStringIndex(norm.text, -1)
	if len(indices) == 0 {
		return nil
	}
	var matches []pageTextMatch
	for _, idx := range indices {
		if idx[1] <= idx[0] {
			continue
		}
		if startGlyph, endGlyph, ok := glyphRangeForMatch(norm.spans, idx[0], idx[1]); ok {
			matches = append(matches, pageTextMatch{
				startByte: idx[0], endByte: idx[1],
				startGlyph: startGlyph, endGlyph: endGlyph,
				text: norm.text[idx[0]:idx[1]],
			})
		}
	}
	return matches
}

func targetTextMatches(cfg *redactConfig, target compiledTarget, glyphs []redactGlyph) []pageTextMatch {
	switch target.kind {
	case redactTargetTerm:
		return findTermMatches(glyphs, target.termNorm)
	case redactTargetRegex:
		return findRegexMatches(glyphs, target.regex)
	default:
		return nil
	}
}

func matchesTextTargets(cfg *redactConfig, text string) bool {
	norm := normalizeNFKC(text)
	for _, target := range cfg.targets {
		switch target.kind {
		case redactTargetTerm:
			if strings.Contains(norm, target.termNorm) {
				return true
			}
		case redactTargetRegex:
			if target.regex.MatchString(norm) {
				return true
			}
		}
	}
	return false
}

func matchBounds(glyphs []redactGlyph, startGlyph, endGlyph int) Rect {
	if startGlyph < 0 || endGlyph > len(glyphs) || startGlyph >= endGlyph {
		return Rect{}
	}
	bounds := glyphs[startGlyph].bounds()
	for i := startGlyph + 1; i < endGlyph; i++ {
		b := glyphs[i].bounds()
		bounds.X1 = minFloat(bounds.X1, b.X1)
		bounds.Y1 = minFloat(bounds.Y1, b.Y1)
		bounds.X2 = maxFloat(bounds.X2, b.X2)
		bounds.Y2 = maxFloat(bounds.Y2, b.Y2)
	}
	return bounds
}
