package pdfcore

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	// ErrSyntax reports malformed PDF syntax.
	ErrSyntax = errors.New("pdfcore: syntax error")
	// ErrTruncated reports an unexpected end of input.
	ErrTruncated = errors.New("pdfcore: unexpected end of input")
)

func isWhitespace(c byte) bool {
	switch c {
	case 0x00, '\t', '\n', '\f', '\r', ' ':
		return true
	}
	return false
}

func isDelimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHexDigit(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func hexValue(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

const maxParseDepth = 256

// parser is a cursor over a PDF byte slice. It is single-use and not safe for
// concurrent access.
type parser struct {
	data           []byte
	pos            int
	depth          int
	lengthLookup   func(Ref) (int, bool)
	streamRepaired bool
}

func newParser(data []byte, pos int) *parser {
	return &parser{data: data, pos: pos}
}

func (p *parser) eof() bool { return p.pos >= len(p.data) }

func (p *parser) skipSpace() {
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		if isWhitespace(c) {
			p.pos++
			continue
		}
		if c == '%' {
			for p.pos < len(p.data) && p.data[p.pos] != '\n' && p.data[p.pos] != '\r' {
				p.pos++
			}
			continue
		}
		break
	}
}

func (p *parser) peekKeyword(keyword string) bool {
	if p.pos+len(keyword) > len(p.data) || string(p.data[p.pos:p.pos+len(keyword)]) != keyword {
		return false
	}
	end := p.pos + len(keyword)
	if end < len(p.data) && !isWhitespace(p.data[end]) && !isDelimiter(p.data[end]) {
		return false
	}
	return true
}

func (p *parser) consumeKeyword(keyword string) bool {
	if !p.peekKeyword(keyword) {
		return false
	}
	p.pos += len(keyword)
	return true
}

// parseObject parses one direct PDF object.
func (p *parser) parseObject() (Object, error) {
	if p.depth >= maxParseDepth {
		return nil, fmt.Errorf("%w: nesting too deep", ErrSyntax)
	}
	p.depth++
	defer func() { p.depth-- }()
	p.skipSpace()
	if p.eof() {
		return nil, ErrTruncated
	}
	switch c := p.data[p.pos]; {
	case c == '/':
		return p.parseName()
	case c == '(':
		return p.parseLiteralString()
	case c == '<':
		if p.pos+1 < len(p.data) && p.data[p.pos+1] == '<' {
			return p.parseDict()
		}
		return p.parseHexString()
	case c == '[':
		return p.parseArray()
	case c == ']' || c == '>':
		return nil, fmt.Errorf("%w: unexpected %q at %d", ErrSyntax, c, p.pos)
	case isDigit(c) || c == '+' || c == '-' || c == '.':
		return p.parseNumberOrRef()
	default:
		if p.consumeKeyword("true") {
			return Bool(true), nil
		}
		if p.consumeKeyword("false") {
			return Bool(false), nil
		}
		if p.consumeKeyword("null") {
			return Null{}, nil
		}
		return nil, fmt.Errorf("%w: unexpected token at %d", ErrSyntax, p.pos)
	}
}

func (p *parser) parseName() (Object, error) {
	p.pos++ // '/'
	var buf bytes.Buffer
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		if isWhitespace(c) || isDelimiter(c) {
			break
		}
		if c == '#' && p.pos+2 < len(p.data) && isHexDigit(p.data[p.pos+1]) && isHexDigit(p.data[p.pos+2]) {
			buf.WriteByte(hexValue(p.data[p.pos+1])<<4 | hexValue(p.data[p.pos+2]))
			p.pos += 3
			continue
		}
		buf.WriteByte(c)
		p.pos++
	}
	return Name(buf.String()), nil
}

func (p *parser) parseLiteralString() (Object, error) {
	p.pos++ // '('
	var buf bytes.Buffer
	depth := 1
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		p.pos++
		switch c {
		case '(':
			depth++
			buf.WriteByte(c)
		case ')':
			depth--
			if depth == 0 {
				return String{Value: buf.Bytes()}, nil
			}
			buf.WriteByte(c)
		case '\\':
			if p.pos >= len(p.data) {
				return nil, ErrTruncated
			}
			e := p.data[p.pos]
			p.pos++
			switch e {
			case 'n':
				buf.WriteByte('\n')
			case 'r':
				buf.WriteByte('\r')
			case 't':
				buf.WriteByte('\t')
			case 'b':
				buf.WriteByte('\b')
			case 'f':
				buf.WriteByte('\f')
			case '(', ')', '\\':
				buf.WriteByte(e)
			case '\r':
				if p.pos < len(p.data) && p.data[p.pos] == '\n' {
					p.pos++
				}
			case '\n':
				// line continuation
			default:
				if e >= '0' && e <= '7' {
					value := int(e - '0')
					for i := 0; i < 2 && p.pos < len(p.data); i++ {
						d := p.data[p.pos]
						if d < '0' || d > '7' {
							break
						}
						value = value*8 + int(d-'0')
						p.pos++
					}
					buf.WriteByte(byte(value))
				} else {
					buf.WriteByte(e)
				}
			}
		case '\r':
			if p.pos < len(p.data) && p.data[p.pos] == '\n' {
				p.pos++
			}
			buf.WriteByte('\n')
		default:
			buf.WriteByte(c)
		}
	}
	return nil, fmt.Errorf("%w: unterminated string", ErrTruncated)
}

func (p *parser) parseHexString() (Object, error) {
	p.pos++ // '<'
	var digits []byte
	for p.pos < len(p.data) {
		c := p.data[p.pos]
		p.pos++
		if c == '>' {
			if len(digits)%2 == 1 {
				digits = append(digits, '0')
			}
			out := make([]byte, len(digits)/2)
			for i := 0; i < len(out); i++ {
				out[i] = hexValue(digits[i*2])<<4 | hexValue(digits[i*2+1])
			}
			return String{Value: out, Hex: true}, nil
		}
		if isWhitespace(c) {
			continue
		}
		if !isHexDigit(c) {
			return nil, fmt.Errorf("%w: invalid hex digit %q at %d", ErrSyntax, c, p.pos-1)
		}
		digits = append(digits, c)
	}
	return nil, fmt.Errorf("%w: unterminated hex string", ErrTruncated)
}

func (p *parser) parseArray() (Object, error) {
	p.pos++ // '['
	out := Array{}
	for {
		p.skipSpace()
		if p.eof() {
			return nil, fmt.Errorf("%w: unterminated array", ErrTruncated)
		}
		if p.data[p.pos] == ']' {
			p.pos++
			return out, nil
		}
		item, err := p.parseObject()
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
}

func (p *parser) parseDict() (Object, error) {
	p.pos += 2 // '<<'
	out := make(Dict)
	for {
		p.skipSpace()
		if p.eof() {
			return nil, fmt.Errorf("%w: unterminated dictionary", ErrTruncated)
		}
		if p.pos+1 < len(p.data) && p.data[p.pos] == '>' && p.data[p.pos+1] == '>' {
			p.pos += 2
			return out, nil
		}
		keyObj, err := p.parseObject()
		if err != nil {
			return nil, err
		}
		key, ok := keyObj.(Name)
		if !ok {
			return nil, fmt.Errorf("%w: dictionary key is not a name", ErrSyntax)
		}
		value, err := p.parseObject()
		if err != nil {
			return nil, err
		}
		out[string(key)] = value
	}
}

func (p *parser) parseNumberOrRef() (Object, error) {
	start := p.pos
	for p.pos < len(p.data) && !isWhitespace(p.data[p.pos]) && !isDelimiter(p.data[p.pos]) {
		p.pos++
	}
	token := string(p.data[start:p.pos])
	if strings.ContainsAny(token, ".") {
		value, err := strconv.ParseFloat(token, 64)
		if err != nil {
			return nil, fmt.Errorf("%w: invalid number %q", ErrSyntax, token)
		}
		return Real(value), nil
	}
	num, err := strconv.ParseInt(token, 10, 64)
	if err != nil {
		value, ferr := strconv.ParseFloat(token, 64)
		if ferr != nil {
			return nil, fmt.Errorf("%w: invalid number %q", ErrSyntax, token)
		}
		return Real(value), nil
	}
	// Look ahead for the "gen R" tail of an indirect reference.
	save := p.pos
	p.skipSpace()
	genStart := p.pos
	for p.pos < len(p.data) && !isWhitespace(p.data[p.pos]) && !isDelimiter(p.data[p.pos]) {
		p.pos++
	}
	if genToken := string(p.data[genStart:p.pos]); genToken != "" {
		if gen, gerr := strconv.Atoi(genToken); gerr == nil {
			p.skipSpace()
			if p.consumeKeyword("R") {
				return Ref{Num: int(num), Gen: gen}, nil
			}
		}
	}
	p.pos = save
	return Int(num), nil
}

// ParseObject parses a single PDF object from data. Trailing bytes are
// ignored, which is convenient for small fragments such as decode arrays.
func ParseObject(data []byte) (Object, error) {
	p := newParser(data, 0)
	return p.parseObject()
}

// parseIndirect parses "num gen obj ... endobj" at the current position.
func (p *parser) parseIndirect() (int, int, Object, error) {
	p.skipSpace()
	num, ok := p.parseIntToken()
	if !ok {
		return 0, 0, nil, fmt.Errorf("%w: expected object number", ErrSyntax)
	}
	p.skipSpace()
	gen, ok := p.parseIntToken()
	if !ok {
		return 0, 0, nil, fmt.Errorf("%w: expected generation number", ErrSyntax)
	}
	p.skipSpace()
	if !p.consumeKeyword("obj") {
		return 0, 0, nil, fmt.Errorf("%w: expected obj keyword", ErrSyntax)
	}
	obj, err := p.parseObject()
	if err != nil {
		return 0, 0, nil, err
	}
	p.skipSpace()
	if dict, ok := obj.(Dict); ok && p.peekKeyword("stream") {
		stream, err := p.readStream(dict)
		if err != nil {
			return 0, 0, nil, err
		}
		obj = stream
	}
	p.skipSpace()
	p.consumeKeyword("endobj")
	return num, gen, obj, nil
}

func (p *parser) parseIntToken() (int, bool) {
	start := p.pos
	if p.pos < len(p.data) && (p.data[p.pos] == '+' || p.data[p.pos] == '-') {
		p.pos++
	}
	digits := p.pos
	for p.pos < len(p.data) && isDigit(p.data[p.pos]) {
		p.pos++
	}
	if p.pos == digits {
		p.pos = start
		return 0, false
	}
	value, err := strconv.Atoi(string(p.data[start:p.pos]))
	if err != nil {
		p.pos = start
		return 0, false
	}
	return value, true
}

func (p *parser) readStream(dict Dict) (Object, error) {
	p.pos += len("stream")
	// The keyword is followed by CRLF or LF (and occasionally a bare CR).
	if p.pos < len(p.data) && p.data[p.pos] == '\r' {
		p.pos++
		if p.pos < len(p.data) && p.data[p.pos] == '\n' {
			p.pos++
		}
	} else if p.pos < len(p.data) && p.data[p.pos] == '\n' {
		p.pos++
	}
	start := p.pos
	end := -1
	if length, ok := p.streamLength(dict); ok && length >= 0 && length <= len(p.data)-start {
		probe := start + length
		q := probe
		if q < len(p.data) && p.data[q] == '\r' {
			q++
			if q < len(p.data) && p.data[q] == '\n' {
				q++
			}
		} else if q < len(p.data) && p.data[q] == '\n' {
			q++
		}
		if bytes.HasPrefix(p.data[q:], []byte("endstream")) {
			end = probe
			p.pos = q + len("endstream")
		}
	}
	if end < 0 {
		idx := findEndstream(p.data[start:])
		if idx < 0 {
			return nil, fmt.Errorf("%w: missing endstream", ErrTruncated)
		}
		end = start + idx
		if end > start && p.data[end-1] == '\n' {
			end--
			if end > start && p.data[end-1] == '\r' {
				end--
			}
		} else if end > start && p.data[end-1] == '\r' {
			end--
		}
		p.pos = start + idx + len("endstream")
		if _, hasLength := dict.Get("Length"); hasLength {
			p.streamRepaired = true
		}
	}
	data := append([]byte(nil), p.data[start:end]...)
	return &Stream{Dict: dict, Data: data}, nil
}

// findEndstream locates the terminator of a stream when the declared /Length
// is absent or wrong. It prefers an occurrence followed by optional whitespace
// and the endobj keyword, then falls back to the first token-bounded match.
func findEndstream(data []byte) int {
	first := -1
	offset := 0
	for offset < len(data) {
		idx := bytes.Index(data[offset:], []byte("endstream"))
		if idx < 0 {
			break
		}
		abs := offset + idx
		after := abs + len("endstream")
		if after >= len(data) || isWhitespace(data[after]) || isDelimiter(data[after]) {
			if first < 0 {
				first = abs
			}
			q := after
			for q < len(data) && isWhitespace(data[q]) {
				q++
			}
			if bytes.HasPrefix(data[q:], []byte("endobj")) {
				return abs
			}
		}
		offset = abs + 1
	}
	return first
}

func (p *parser) streamLength(dict Dict) (int, bool) {
	obj, ok := dict.Get("Length")
	if !ok {
		return 0, false
	}
	switch v := obj.(type) {
	case Int:
		return int(v), v >= 0
	case Real:
		n := int(v)
		return n, float64(n) == float64(v) && n >= 0
	case Ref:
		if p.lengthLookup == nil {
			return 0, false
		}
		return p.lengthLookup(v)
	}
	return 0, false
}
