package pdfdoc

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

const (
	maxCMapEntries = 1 << 20
	maxCMapTokens  = 1 << 20
	maxCMapDepth   = 32
)

type codeKey struct {
	length int
	value  uint32
}

type codeSpaceRange struct {
	length int
	lo, hi uint32
}

type bfRange struct {
	length  int
	lo, hi  uint32
	dst     string
	array   []string
	isArray bool
}

// toUnicodeCMap is a parsed ToUnicode CMap. It keeps ranges compact instead of
// expanding large bfrange mappings.
type toUnicodeCMap struct {
	codespaces []codeSpaceRange
	lengths    []int
	bfchar     map[codeKey]string
	bfranges   []bfRange
}

func parseToUnicodeCMap(data []byte) (*toUnicodeCMap, error) {
	lexer := pdfcontent.NewLexer(data, pdfcontent.Options{MaxTokens: maxCMapTokens, MaxDepth: maxCMapDepth})
	cm := &toUnicodeCMap{bfchar: make(map[codeKey]string)}
	const (
		modeNone = iota
		modeCodespace
		modeBfchar
		modeBfrange
	)
	mode := modeNone
	var pending []pdfcore.Object
	entries := 0
	lengthSeen := make(map[int]bool)

	consume := func() error {
		for {
			switch mode {
			case modeCodespace:
				if len(pending) < 2 {
					return nil
				}
				loObj, hiObj := pending[0], pending[1]
				pending = pending[2:]
				loLen, lo, ok := parseCMapCode(loObj)
				if !ok {
					return fmt.Errorf("pdfdoc: ToUnicode codespacerange low is not a valid code")
				}
				hiLen, hi, ok := parseCMapCode(hiObj)
				if !ok || hiLen != loLen || hi < lo {
					return fmt.Errorf("pdfdoc: ToUnicode codespacerange is invalid")
				}
				cm.codespaces = append(cm.codespaces, codeSpaceRange{length: loLen, lo: lo, hi: hi})
				lengthSeen[loLen] = true
			case modeBfchar:
				if len(pending) < 2 {
					return nil
				}
				srcObj, dstObj := pending[0], pending[1]
				pending = pending[2:]
				srcLen, src, ok := parseCMapCode(srcObj)
				if !ok {
					return fmt.Errorf("pdfdoc: ToUnicode bfchar source is not a valid code")
				}
				dst, ok := parseCMapDestination(dstObj)
				if !ok {
					return fmt.Errorf("pdfdoc: ToUnicode bfchar destination is not a string")
				}
				entries++
				if entries > maxCMapEntries {
					return fmt.Errorf("pdfdoc: ToUnicode CMap has too many entries")
				}
				cm.bfchar[codeKey{length: srcLen, value: src}] = dst
				lengthSeen[srcLen] = true
			case modeBfrange:
				if len(pending) < 3 {
					return nil
				}
				loObj, hiObj, dstObj := pending[0], pending[1], pending[2]
				pending = pending[3:]
				loLen, lo, ok := parseCMapCode(loObj)
				if !ok {
					return fmt.Errorf("pdfdoc: ToUnicode bfrange low is not a valid code")
				}
				hiLen, hi, ok := parseCMapCode(hiObj)
				if !ok || hiLen != loLen || hi < lo {
					return fmt.Errorf("pdfdoc: ToUnicode bfrange is invalid")
				}
				r := bfRange{length: loLen, lo: lo, hi: hi}
				switch dst := dstObj.(type) {
				case pdfcore.String:
					r.dst = decodeUTF16BE(dst.Value)
					if r.dst == "" {
						return fmt.Errorf("pdfdoc: ToUnicode bfrange destination is empty")
					}
				case pdfcore.Array:
					r.isArray = true
					r.array = make([]string, 0, len(dst))
					for _, item := range dst {
						s, ok := parseCMapDestination(item)
						if !ok {
							return fmt.Errorf("pdfdoc: ToUnicode bfrange array entry is not a string")
						}
						r.array = append(r.array, s)
					}
				default:
					return fmt.Errorf("pdfdoc: ToUnicode bfrange destination is invalid")
				}
				entries++
				if entries > maxCMapEntries {
					return fmt.Errorf("pdfdoc: ToUnicode CMap has too many entries")
				}
				cm.bfranges = append(cm.bfranges, r)
				lengthSeen[loLen] = true
			default:
				return nil
			}
		}
	}
	finishSection := func() error {
		if err := consume(); err != nil {
			return err
		}
		if len(pending) != 0 {
			return fmt.Errorf("pdfdoc: ToUnicode CMap section has leftover operands")
		}
		return nil
	}
	for {
		tok, err := lexer.Next()
		if err != nil {
			if errors.Is(err, pdfcontent.ErrLimit) {
				return nil, fmt.Errorf("pdfdoc: ToUnicode CMap limit: %w", err)
			}
			return nil, err
		}
		if tok.Kind == pdfcontent.TokenEOF {
			if mode != modeNone {
				return nil, fmt.Errorf("pdfdoc: ToUnicode CMap section is not terminated")
			}
			break
		}
		if tok.Kind != pdfcontent.TokenOperator {
			if mode != modeNone {
				pending = append(pending, tok.Value)
				if err := consume(); err != nil {
					return nil, err
				}
			}
			continue
		}
		op := tok.Operator
		switch op {
		case "begincodespacerange":
			if mode != modeNone {
				return nil, fmt.Errorf("pdfdoc: nested ToUnicode CMap section")
			}
			mode = modeCodespace
			pending = pending[:0]
		case "beginbfchar":
			if mode != modeNone {
				return nil, fmt.Errorf("pdfdoc: nested ToUnicode CMap section")
			}
			mode = modeBfchar
			pending = pending[:0]
		case "beginbfrange":
			if mode != modeNone {
				return nil, fmt.Errorf("pdfdoc: nested ToUnicode CMap section")
			}
			mode = modeBfrange
			pending = pending[:0]
		case "endcodespacerange":
			if mode != modeCodespace {
				continue
			}
			if err := finishSection(); err != nil {
				return nil, err
			}
			mode = modeNone
		case "endbfchar":
			if mode != modeBfchar {
				continue
			}
			if err := finishSection(); err != nil {
				return nil, err
			}
			mode = modeNone
		case "endbfrange":
			if mode != modeBfrange {
				continue
			}
			if err := finishSection(); err != nil {
				return nil, err
			}
			mode = modeNone
		default:
			if mode != modeNone {
				return nil, fmt.Errorf("pdfdoc: unexpected operator %q in ToUnicode CMap section", op)
			}
		}
	}
	for length := range lengthSeen {
		cm.lengths = append(cm.lengths, length)
	}
	sort.Ints(cm.lengths)
	return cm, nil
}

func parseCMapCode(obj pdfcore.Object) (int, uint32, bool) {
	str, ok := obj.(pdfcore.String)
	if !ok || len(str.Value) == 0 || len(str.Value) > 4 {
		return 0, 0, false
	}
	var value uint32
	for _, b := range str.Value {
		value = value<<8 | uint32(b)
	}
	return len(str.Value), value, true
}

func parseCMapDestination(obj pdfcore.Object) (string, bool) {
	switch s := obj.(type) {
	case pdfcore.String:
		return decodeUTF16BE(s.Value), true
	case pdfcore.Name:
		return string(s), true
	default:
		return "", false
	}
}

// decodeUTF16BE decodes UTF-16BE bytes used by ToUnicode destinations,
// combining surrogate pairs and replacing unpaired surrogates.
func decodeUTF16BE(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var b strings.Builder
	i := 0
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		i = 2
	}
	for i+1 < len(raw) {
		u := uint16(raw[i])<<8 | uint16(raw[i+1])
		i += 2
		switch {
		case u >= 0xD800 && u <= 0xDBFF:
			if i+1 < len(raw) {
				low := uint16(raw[i])<<8 | uint16(raw[i+1])
				if low >= 0xDC00 && low <= 0xDFFF {
					r := 0x10000 + (rune(u)-0xD800)<<10 + (rune(low) - 0xDC00)
					b.WriteRune(r)
					i += 2
					continue
				}
			}
			b.WriteRune(unicode.ReplacementChar)
		case u >= 0xDC00 && u <= 0xDFFF:
			b.WriteRune(unicode.ReplacementChar)
		default:
			b.WriteRune(rune(u))
		}
	}
	if i < len(raw) {
		b.WriteRune(unicode.ReplacementChar)
	}
	return b.String()
}

func incrementUnicode(dst string, delta uint32) (string, bool) {
	runes := []rune(dst)
	if len(runes) == 0 {
		return "", false
	}
	last := runes[len(runes)-1]
	if uint64(last)+uint64(delta) > uint64(unicode.MaxRune) {
		return "", false
	}
	next := last + rune(delta)
	if next >= 0xD800 && next <= 0xDFFF {
		return "", false
	}
	runes[len(runes)-1] = next
	return string(runes), true
}

func (cm *toUnicodeCMap) lookup(length int, code uint32) (string, bool) {
	if cm == nil {
		return "", false
	}
	if dst, ok := cm.bfchar[codeKey{length: length, value: code}]; ok {
		return dst, true
	}
	for i := len(cm.bfranges) - 1; i >= 0; i-- {
		r := cm.bfranges[i]
		if r.length != length || code < r.lo || code > r.hi {
			continue
		}
		delta := code - r.lo
		if r.isArray {
			if int(delta) >= len(r.array) {
				return "", false
			}
			return r.array[delta], true
		}
		return incrementUnicode(r.dst, delta)
	}
	return "", false
}

// splitCode determines the next character code at raw[pos:]. It returns the
// chosen length, numeric code value, and whether a codespace range matched.
func (cm *toUnicodeCMap) splitCode(raw []byte, pos int, fallbackLength int) (int, uint32, bool) {
	remaining := len(raw) - pos
	if remaining <= 0 {
		return 0, 0, false
	}
	if cm != nil && len(cm.codespaces) > 0 {
		for _, length := range cm.lengths {
			if length <= 0 || length > remaining {
				continue
			}
			value := rawCode(raw[pos : pos+length])
			if cm.inCodeSpace(length, value) {
				return length, value, true
			}
		}
	}
	length := fallbackLength
	if length <= 0 || length > remaining {
		length = remaining
		if length > 4 {
			length = 4
		}
	}
	return length, rawCode(raw[pos : pos+length]), false
}

func (cm *toUnicodeCMap) inCodeSpace(length int, value uint32) bool {
	for _, r := range cm.codespaces {
		if r.length == length && value >= r.lo && value <= r.hi {
			return true
		}
	}
	return false
}

func (cm *toUnicodeCMap) fallbackLength(fontDefault int) int {
	if cm != nil && len(cm.lengths) > 0 {
		return cm.lengths[0]
	}
	return fontDefault
}

func rawCode(raw []byte) uint32 {
	var value uint32
	for _, b := range raw {
		value = value<<8 | uint32(b)
	}
	return value
}
