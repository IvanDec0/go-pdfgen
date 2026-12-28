// Package pdfcontent tokenizes and parses PDF content streams.
//
// The parser keeps byte spans for every operator and operand so callers can
// inspect, remove or replace individual operations and re-serialize the
// untouched remainder of a stream losslessly. Inline images are skipped with
// bounds checks and represented as a single BI operation with an InlineImage.
package pdfcontent

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

var (
	// ErrMalformed reports invalid content-stream syntax.
	ErrMalformed = errors.New("pdfcontent: malformed content stream")
	// ErrLimit reports a configured token or nesting limit was exceeded.
	ErrLimit = errors.New("pdfcontent: limit exceeded")
)

// Default parser limits. Callers can override them in Options.
const (
	DefaultMaxTokens = 1_000_000
	DefaultMaxDepth  = 64
)

// Span is a half-open byte range [Start, End) in the parsed input.
type Span struct {
	Start int
	End   int
}

// Slice returns the bytes covered by the span, or nil if the span is invalid.
func (s Span) Slice(data []byte) []byte {
	if s.Start < 0 || s.End < s.Start || s.End > len(data) {
		return nil
	}
	return data[s.Start:s.End]
}

// TokenKind identifies a PDF content-stream token.
type TokenKind uint8

const (
	// TokenEOF marks the end of the stream.
	TokenEOF TokenKind = iota
	// TokenNumber is an integer or real number.
	TokenNumber
	// TokenName is a PDF name.
	TokenName
	// TokenString is a literal or hexadecimal string.
	TokenString
	// TokenArray is a PDF array.
	TokenArray
	// TokenDict is a PDF dictionary.
	TokenDict
	// TokenBool is a PDF boolean.
	TokenBool
	// TokenNull is the PDF null object.
	TokenNull
	// TokenOperator is a content-stream operator or keyword.
	TokenOperator
)

// Token is one lexical token with its decoded value and source span.
type Token struct {
	Kind     TokenKind
	Value    pdfcore.Object // operand value; nil for operators and EOF
	Operator string         // operator text when Kind == TokenOperator
	Span     Span
}

// Raw returns the raw source bytes of the token.
func (t Token) Raw(data []byte) []byte { return t.Span.Slice(data) }

// Options bounds lexer and parser work.
type Options struct {
	// MaxTokens limits the number of tokens consumed. Values <= 0 use
	// DefaultMaxTokens.
	MaxTokens int
	// MaxDepth limits nested arrays and dictionaries. Values <= 0 use
	// DefaultMaxDepth.
	MaxDepth int
}

func normalizeOptions(opts Options) Options {
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = DefaultMaxTokens
	}
	if opts.MaxDepth <= 0 {
		opts.MaxDepth = DefaultMaxDepth
	}
	return opts
}

// Lexer scans PDF content-stream tokens from a byte slice.
type Lexer struct {
	data   []byte
	pos    int
	opts   Options
	tokens int
	depth  int
}

// NewLexer creates a lexer over data.
func NewLexer(data []byte, opts Options) *Lexer {
	return &Lexer{data: data, opts: normalizeOptions(opts)}
}

// Pos returns the current byte offset.
func (l *Lexer) Pos() int { return l.pos }

// TokenCount returns the number of tokens consumed so far.
func (l *Lexer) TokenCount() int { return l.tokens }

// Next returns the next token. At end of input it returns a Token with
// Kind == TokenEOF.
func (l *Lexer) Next() (Token, error) {
	l.skipSpaceAndComments()
	if l.pos >= len(l.data) {
		end := len(l.data)
		return Token{Kind: TokenEOF, Span: Span{Start: end, End: end}}, nil
	}
	if l.tokens >= l.opts.MaxTokens {
		return Token{}, ErrLimit
	}
	l.tokens++
	return l.scanToken()
}

func (l *Lexer) scanToken() (Token, error) {
	l.skipSpaceAndComments()
	if l.pos >= len(l.data) {
		end := len(l.data)
		return Token{Kind: TokenEOF, Span: Span{Start: end, End: end}}, nil
	}
	c := l.data[l.pos]
	switch {
	case c == '/':
		return l.scanName()
	case c == '(':
		return l.scanLiteralString()
	case c == '<':
		if l.pos+1 < len(l.data) && l.data[l.pos+1] == '<' {
			return l.scanDict()
		}
		return l.scanHexString()
	case c == '[':
		return l.scanArray()
	case c == ']' || c == '>' || c == ')' || c == '{' || c == '}':
		return Token{}, fmt.Errorf("%w: unexpected %q at %d", ErrMalformed, c, l.pos)
	case isNumberStart(c):
		return l.scanNumber()
	default:
		return l.scanRegular()
	}
}

func (l *Lexer) skipSpaceAndComments() {
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		if isWhitespace(c) {
			l.pos++
			continue
		}
		if c == '%' {
			for l.pos < len(l.data) && l.data[l.pos] != '\n' && l.data[l.pos] != '\r' {
				l.pos++
			}
			continue
		}
		break
	}
}

func (l *Lexer) scanName() (Token, error) {
	start := l.pos
	l.pos++ // '/'
	var b strings.Builder
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		if isWhitespace(c) || isDelimiter(c) {
			break
		}
		if c == '#' && l.pos+2 < len(l.data) && isHexDigit(l.data[l.pos+1]) && isHexDigit(l.data[l.pos+2]) {
			b.WriteByte(hexValue(l.data[l.pos+1])<<4 | hexValue(l.data[l.pos+2]))
			l.pos += 3
			continue
		}
		b.WriteByte(c)
		l.pos++
	}
	return Token{Kind: TokenName, Value: pdfcore.Name(b.String()), Span: Span{Start: start, End: l.pos}}, nil
}

func (l *Lexer) scanLiteralString() (Token, error) {
	start := l.pos
	l.pos++ // '('
	var out []byte
	depth := 1
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		l.pos++
		switch c {
		case '(':
			depth++
			if depth > l.opts.MaxDepth {
				return Token{}, ErrLimit
			}
			out = append(out, c)
		case ')':
			depth--
			if depth == 0 {
				return Token{Kind: TokenString, Value: pdfcore.String{Value: out}, Span: Span{Start: start, End: l.pos}}, nil
			}
			out = append(out, c)
		case '\\':
			if l.pos >= len(l.data) {
				return Token{}, fmt.Errorf("%w: unterminated string at %d", ErrMalformed, start)
			}
			e := l.data[l.pos]
			l.pos++
			switch e {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '(', ')', '\\':
				out = append(out, e)
			case '\r':
				if l.pos < len(l.data) && l.data[l.pos] == '\n' {
					l.pos++
				}
			case '\n':
				// line continuation
			default:
				if e >= '0' && e <= '7' {
					value := int(e - '0')
					for i := 0; i < 2 && l.pos < len(l.data); i++ {
						d := l.data[l.pos]
						if d < '0' || d > '7' {
							break
						}
						value = value*8 + int(d-'0')
						l.pos++
					}
					out = append(out, byte(value))
				} else {
					out = append(out, e)
				}
			}
		case '\r':
			if l.pos < len(l.data) && l.data[l.pos] == '\n' {
				l.pos++
			}
			out = append(out, '\n')
		default:
			out = append(out, c)
		}
	}
	return Token{}, fmt.Errorf("%w: unterminated string at %d", ErrMalformed, start)
}

func (l *Lexer) scanHexString() (Token, error) {
	start := l.pos
	l.pos++ // '<'
	digits := make([]byte, 0, 16)
	for l.pos < len(l.data) {
		c := l.data[l.pos]
		l.pos++
		if c == '>' {
			if len(digits)%2 == 1 {
				digits = append(digits, '0')
			}
			out := make([]byte, len(digits)/2)
			for i := range out {
				out[i] = hexValue(digits[i*2])<<4 | hexValue(digits[i*2+1])
			}
			return Token{Kind: TokenString, Value: pdfcore.String{Value: out, Hex: true}, Span: Span{Start: start, End: l.pos}}, nil
		}
		if isWhitespace(c) {
			continue
		}
		if !isHexDigit(c) {
			return Token{}, fmt.Errorf("%w: invalid hex digit %q at %d", ErrMalformed, c, l.pos-1)
		}
		digits = append(digits, c)
	}
	return Token{}, fmt.Errorf("%w: unterminated hex string at %d", ErrMalformed, start)
}

func (l *Lexer) scanArray() (Token, error) {
	start := l.pos
	l.pos++ // '['
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > l.opts.MaxDepth {
		return Token{}, ErrLimit
	}
	out := pdfcore.Array{}
	for {
		l.skipSpaceAndComments()
		if l.pos >= len(l.data) {
			return Token{}, fmt.Errorf("%w: unterminated array at %d", ErrMalformed, start)
		}
		if l.data[l.pos] == ']' {
			l.pos++
			return Token{Kind: TokenArray, Value: out, Span: Span{Start: start, End: l.pos}}, nil
		}
		elem, err := l.Next()
		if err != nil {
			return Token{}, err
		}
		if elem.Kind == TokenEOF || elem.Kind == TokenOperator {
			return Token{}, fmt.Errorf("%w: unexpected token in array at %d", ErrMalformed, elem.Span.Start)
		}
		out = append(out, elem.Value)
	}
}

func (l *Lexer) scanDict() (Token, error) {
	start := l.pos
	l.pos += 2 // '<<'
	l.depth++
	defer func() { l.depth-- }()
	if l.depth > l.opts.MaxDepth {
		return Token{}, ErrLimit
	}
	out := make(pdfcore.Dict)
	for {
		l.skipSpaceAndComments()
		if l.pos >= len(l.data) {
			return Token{}, fmt.Errorf("%w: unterminated dictionary at %d", ErrMalformed, start)
		}
		if l.pos+1 < len(l.data) && l.data[l.pos] == '>' && l.data[l.pos+1] == '>' {
			l.pos += 2
			return Token{Kind: TokenDict, Value: out, Span: Span{Start: start, End: l.pos}}, nil
		}
		keyToken, err := l.Next()
		if err != nil {
			return Token{}, err
		}
		key, ok := keyToken.Value.(pdfcore.Name)
		if keyToken.Kind != TokenName || !ok {
			return Token{}, fmt.Errorf("%w: dictionary key is not a name at %d", ErrMalformed, keyToken.Span.Start)
		}
		valueToken, err := l.Next()
		if err != nil {
			return Token{}, err
		}
		if valueToken.Kind == TokenEOF || valueToken.Kind == TokenOperator {
			return Token{}, fmt.Errorf("%w: dictionary value missing at %d", ErrMalformed, valueToken.Span.Start)
		}
		out[string(key)] = valueToken.Value
	}
}

func (l *Lexer) scanNumber() (Token, error) {
	start := l.pos
	for l.pos < len(l.data) && !isWhitespace(l.data[l.pos]) && !isDelimiter(l.data[l.pos]) {
		l.pos++
	}
	raw := string(l.data[start:l.pos])
	value, err := parseNumber(raw)
	if err != nil {
		return Token{}, fmt.Errorf("%w: invalid number %q at %d", ErrMalformed, raw, start)
	}
	return Token{Kind: TokenNumber, Value: value, Span: Span{Start: start, End: l.pos}}, nil
}

func parseNumber(raw string) (pdfcore.Object, error) {
	i := 0
	if i < len(raw) && (raw[i] == '+' || raw[i] == '-') {
		i++
	}
	digits := 0
	dot := false
	for ; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '.' && !dot:
			dot = true
		default:
			return nil, errors.New("invalid number syntax")
		}
	}
	if digits == 0 {
		return nil, errors.New("number has no digits")
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil, errors.New("number out of range")
	}
	if !dot {
		if integer, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return pdfcore.Int(integer), nil
		}
	}
	return pdfcore.Real(value), nil
}

func (l *Lexer) scanRegular() (Token, error) {
	start := l.pos
	for l.pos < len(l.data) && !isWhitespace(l.data[l.pos]) && !isDelimiter(l.data[l.pos]) {
		l.pos++
	}
	word := string(l.data[start:l.pos])
	tok := Token{Span: Span{Start: start, End: l.pos}}
	switch word {
	case "true":
		tok.Kind = TokenBool
		tok.Value = pdfcore.Bool(true)
	case "false":
		tok.Kind = TokenBool
		tok.Value = pdfcore.Bool(false)
	case "null":
		tok.Kind = TokenNull
		tok.Value = pdfcore.Null{}
	default:
		tok.Kind = TokenOperator
		tok.Operator = word
	}
	return tok, nil
}

// Operand is one operator operand with its source span.
type Operand struct {
	Value pdfcore.Object
	Span  Span
}

// Raw returns the raw source bytes of the operand.
func (o Operand) Raw(data []byte) []byte { return o.Span.Slice(data) }

// InlineImage describes a BI ... ID ... EI inline image.
type InlineImage struct {
	Dict     pdfcore.Dict
	Span     Span // BI through EI inclusive
	DataSpan Span // bytes between ID's whitespace and EI
	Complete bool // true when both ID and EI were found
}

// Operation is one content-stream operator with its operands.
type Operation struct {
	Operator     string
	Operands     []Operand
	OperatorSpan Span
	Span         Span // operands (if any) through the end of the operator
	Inline       *InlineImage
}

// Raw returns the raw source bytes covering the operands and operator.
func (op Operation) Raw(data []byte) []byte { return op.Span.Slice(data) }

// Stream is the parsed representation of a content stream. Data is the
// original byte slice passed to Parse; spans index into it.
type Stream struct {
	Data       []byte
	Ops        []Operation
	TokenCount int
}

// Raw returns the source bytes for span.
func (s *Stream) Raw(span Span) []byte { return span.Slice(s.Data) }

// Parse parses content-stream operators. On a malformed stream, the returned
// stream contains operations completed before the error together with the
// error. On a limit error, ErrLimit is wrapped.
func Parse(data []byte, opts Options) (*Stream, error) {
	lexer := NewLexer(data, opts)
	stream := &Stream{Data: data}
	var operands []Operand
	for {
		tok, err := lexer.Next()
		if err != nil {
			stream.TokenCount = lexer.TokenCount()
			return stream, err
		}
		stream.TokenCount = lexer.TokenCount()
		if tok.Kind == TokenEOF {
			if len(operands) > 0 {
				return stream, fmt.Errorf("%w: operands without operator at %d", ErrMalformed, operands[0].Span.Start)
			}
			return stream, nil
		}
		if tok.Kind != TokenOperator {
			operands = append(operands, Operand{Value: tok.Value, Span: tok.Span})
			continue
		}
		if tok.Operator == "BI" {
			start := tok.Span.Start
			if len(operands) > 0 {
				start = operands[0].Span.Start
			}
			img, imgErr := lexer.scanInlineImage(tok)
			op := Operation{
				Operator:     "BI",
				Operands:     operands,
				OperatorSpan: tok.Span,
				Span:         Span{Start: start, End: img.Span.End},
				Inline:       img,
			}
			stream.Ops = append(stream.Ops, op)
			stream.TokenCount = lexer.TokenCount()
			operands = nil
			if imgErr != nil {
				return stream, imgErr
			}
			continue
		}
		start := tok.Span.Start
		if len(operands) > 0 {
			start = operands[0].Span.Start
		}
		stream.Ops = append(stream.Ops, Operation{
			Operator:     tok.Operator,
			Operands:     operands,
			OperatorSpan: tok.Span,
			Span:         Span{Start: start, End: tok.Span.End},
		})
		operands = nil
	}
}

func (l *Lexer) scanInlineImage(bi Token) (*InlineImage, error) {
	img := &InlineImage{
		Dict: make(pdfcore.Dict),
		Span: Span{Start: bi.Span.Start, End: bi.Span.End},
	}
	var key string
	haveKey := false
	for {
		tok, err := l.Next()
		if err != nil {
			img.Span.End = l.pos
			return img, err
		}
		if tok.Kind == TokenEOF {
			img.Span.End = l.pos
			return img, fmt.Errorf("%w: inline image missing ID at %d", ErrMalformed, bi.Span.Start)
		}
		if tok.Kind == TokenOperator && tok.Operator == "ID" {
			if haveKey {
				return img, fmt.Errorf("%w: inline image dictionary has dangling key at %d", ErrMalformed, tok.Span.Start)
			}
			// ID is followed by one whitespace byte separating binary data.
			if l.pos < len(l.data) && isWhitespace(l.data[l.pos]) {
				if l.data[l.pos] == '\r' && l.pos+1 < len(l.data) && l.data[l.pos+1] == '\n' {
					l.pos += 2
				} else {
					l.pos++
				}
			}
			dataStart := l.pos
			eiStart := findInlineImageEnd(l.data, dataStart)
			if eiStart < 0 {
				img.DataSpan = Span{Start: dataStart, End: len(l.data)}
				img.Span.End = len(l.data)
				img.Complete = false
				l.pos = len(l.data)
				return img, fmt.Errorf("%w: inline image missing EI at %d", ErrMalformed, bi.Span.Start)
			}
			dataEnd := eiStart
			if dataEnd > dataStart && isWhitespace(l.data[dataEnd-1]) {
				dataEnd--
			}
			img.DataSpan = Span{Start: dataStart, End: dataEnd}
			img.Span.End = eiStart + 2
			img.Complete = true
			l.pos = eiStart + 2
			return img, nil
		}
		if tok.Kind == TokenOperator {
			return img, fmt.Errorf("%w: unexpected operator %q in inline image at %d", ErrMalformed, tok.Operator, tok.Span.Start)
		}
		if !haveKey {
			name, ok := tok.Value.(pdfcore.Name)
			if tok.Kind != TokenName || !ok {
				return img, fmt.Errorf("%w: inline image key is not a name at %d", ErrMalformed, tok.Span.Start)
			}
			key = string(name)
			haveKey = true
			continue
		}
		img.Dict[key] = tok.Value
		haveKey = false
	}
}

func findInlineImageEnd(data []byte, start int) int {
	for i := start; i+1 < len(data); i++ {
		if data[i] != 'E' || data[i+1] != 'I' {
			continue
		}
		if i > start && !isWhitespace(data[i-1]) {
			continue
		}
		end := i + 2
		if end < len(data) && !isWhitespace(data[end]) && !isDelimiter(data[end]) {
			continue
		}
		return i
	}
	return -1
}

// Edit replaces the bytes in Span with Replacement.
type Edit struct {
	Span        Span
	Replacement []byte
}

// ApplyEdits returns data with edits applied. Edits may be unordered but must
// not overlap or fall outside data. Bytes outside edit spans are preserved
// exactly, which makes operator-level rewrites lossless.
func ApplyEdits(data []byte, edits []Edit) ([]byte, error) {
	if len(edits) == 0 {
		return append([]byte(nil), data...), nil
	}
	sorted := append([]Edit(nil), edits...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Span.Start != sorted[j].Span.Start {
			return sorted[i].Span.Start < sorted[j].Span.Start
		}
		return sorted[i].Span.End < sorted[j].Span.End
	})
	var out []byte
	prev := 0
	for i, edit := range sorted {
		if edit.Span.Start < 0 || edit.Span.End < edit.Span.Start || edit.Span.End > len(data) {
			return nil, fmt.Errorf("pdfcontent: edit %d span [%d,%d) out of range", i, edit.Span.Start, edit.Span.End)
		}
		if edit.Span.Start < prev {
			return nil, fmt.Errorf("pdfcontent: overlapping edit spans")
		}
		out = append(out, data[prev:edit.Span.Start]...)
		out = append(out, edit.Replacement...)
		prev = edit.Span.End
	}
	out = append(out, data[prev:]...)
	return out, nil
}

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

func isNumberStart(c byte) bool {
	return (c >= '0' && c <= '9') || c == '+' || c == '-' || c == '.'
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
