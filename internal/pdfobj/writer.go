// Package pdfobj implements a small PDF 1.7 object writer: indirect objects,
// compressed streams, cross-reference tables and the trailer. It owns no
// document policy; callers supply object bodies and references.
package pdfobj

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Ref identifies an indirect PDF object (one-based).
type Ref int

// String renders a reference as used in PDF dictionaries.
func (r Ref) String() string { return strconv.Itoa(int(r)) + " 0 R" }

type object struct {
	body        string
	stream      []byte
	dictEntries string
	hasStream   bool
}

// Encrypter transforms plaintext strings and stream data for an indirect
// object. Ciphertext returned for strings is hexadecimal-encoded by the
// builder; stream ciphertext is written raw and becomes the stream /Length.
type Encrypter interface {
	EncryptString(objNum int, plain []byte) []byte
	EncryptStream(objNum int, plain []byte) []byte
}

// Builder accumulates indirect objects and serializes them with a classic
// cross-reference table. Object numbers are stable after Reserve.
type Builder struct {
	objects      map[int]*object
	next         int
	compress     bool
	root, info   Ref
	trailerExtra string
	version      string
	encrypter    Encrypter
	encryptSkip  Ref
}

// NewBuilder creates a PDF 1.7 builder. When compress is true SetStream
// compresses raw stream data with FlateDecode.
func NewBuilder(compress bool) *Builder {
	return &Builder{objects: make(map[int]*object), compress: compress, version: "1.7"}
}

// SetVersion overrides the PDF header version (default 1.7).
func (b *Builder) SetVersion(version string) {
	if strings.TrimSpace(version) != "" {
		b.version = strings.TrimSpace(version)
	}
}

// Reserve allocates a new object number.
func (b *Builder) Reserve() Ref {
	b.next++
	return Ref(b.next)
}

// SetObject assigns a non-stream object body (dictionary, array, number...).
func (b *Builder) SetObject(id Ref, body string) {
	b.ensure(id)
	b.objects[int(id)] = &object{body: strings.TrimSpace(body)}
}

// SetStream compresses (when enabled) and stores a stream object. extraDict
// contains additional dictionary entries without surrounding << >>.
func (b *Builder) SetStream(id Ref, extraDict string, raw []byte) {
	encoded := raw
	filter := ""
	if b.compress {
		encoded = compress(raw)
		filter = "/Filter /FlateDecode "
	}
	b.SetEncodedStream(id, filter+extraDict, encoded)
}

// SetEncodedStream stores a stream whose data is already encoded by filter
// (for example /DCTDecode or pre-compressed /FlateDecode image data).
func (b *Builder) SetEncodedStream(id Ref, dictEntries string, encoded []byte) {
	b.ensure(id)
	b.objects[int(id)] = &object{
		stream:      encoded,
		dictEntries: strings.TrimSpace(dictEntries),
		hasStream:   true,
	}
}

// Compress returns zlib-compressed data using a fast compression level.
func Compress(raw []byte) []byte { return compress(raw) }

func compress(raw []byte) []byte {
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	_, _ = w.Write(raw)
	_ = w.Close()
	return buf.Bytes()
}

func (b *Builder) ensure(id Ref) {
	if int(id) > b.next {
		b.next = int(id)
	}
}

// SetRoot sets the catalog reference used in the trailer.
func (b *Builder) SetRoot(root Ref) { b.root = root }

// SetInfo sets the document information dictionary reference.
func (b *Builder) SetInfo(info Ref) { b.info = info }

// SetTrailerExtra appends raw entries to the trailer dictionary.
func (b *Builder) SetTrailerExtra(entries string) { b.trailerExtra = strings.TrimSpace(entries) }

// SetEncrypter enables encryption of object strings and streams. The object
// identified by skip (typically the /Encrypt dictionary) is written verbatim.
func (b *Builder) SetEncrypter(enc Encrypter, skip Ref) {
	b.encrypter = enc
	b.encryptSkip = skip
}

// Bytes serializes the complete PDF document.
func (b *Builder) Bytes() ([]byte, error) {
	if b.root == 0 {
		return nil, errors.New("pdfgen: pdfobj: root object is not set")
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "%%PDF-%s\n", b.version)
	out.Write([]byte{'%', 0xE2, 0xE3, 0xCF, 0xD3, '\n'})

	offsets := make([]int, b.next+1)
	ids := make([]int, 0, len(b.objects))
	for id := range b.objects {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		obj := b.objects[id]
		offsets[id] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", id)
		if !obj.hasStream {
			body := obj.body
			if b.encrypter != nil && Ref(id) != b.encryptSkip {
				body = transformStrings(body, func(plain []byte) []byte { return b.encrypter.EncryptString(id, plain) })
			}
			out.WriteString(body)
			out.WriteString("\nendobj\n")
			continue
		}
		streamData := obj.stream
		entries := obj.dictEntries
		if b.encrypter != nil && Ref(id) != b.encryptSkip {
			streamData = b.encrypter.EncryptStream(id, streamData)
			entries = transformStrings(entries, func(plain []byte) []byte { return b.encrypter.EncryptString(id, plain) })
		}
		if entries == "" {
			fmt.Fprintf(&out, "<< /Length %d >>\n", len(streamData))
		} else {
			fmt.Fprintf(&out, "<< /Length %d %s>>\n", len(streamData), entries)
		}
		out.WriteString("stream\n")
		out.Write(streamData)
		out.WriteString("\nendstream\nendobj\n")
	}

	xrefOffset := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", b.next+1)
	out.WriteString("0000000000 65535 f \n")
	for id := 1; id <= b.next; id++ {
		if b.objects[id] == nil {
			// Unwritten objects are free entries. Document builders populate
			// every reserved object before serializing.
			out.WriteString("0000000000 00000 f \n")
			continue
		}
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[id])
	}
	out.WriteString("trailer\n<< ")
	fmt.Fprintf(&out, "/Size %d /Root %s ", b.next+1, b.root)
	if b.info != 0 {
		fmt.Fprintf(&out, "/Info %s ", b.info)
	}
	if b.trailerExtra != "" {
		out.WriteString(b.trailerExtra)
		out.WriteString(" ")
	}
	out.WriteString(">>\nstartxref\n")
	fmt.Fprintf(&out, "%d\n%%%%EOF\n", xrefOffset)
	return out.Bytes(), nil
}

// WriteTo writes the complete PDF document to w, implementing io.WriterTo.
func (b *Builder) WriteTo(w io.Writer) (int64, error) {
	data, err := b.Bytes()
	if err != nil {
		return 0, err
	}
	n, err := w.Write(data)
	return int64(n), err
}

// Num formats a numeric PDF operand compactly with up to 5 decimal places.
func Num(value float64) string {
	if value == 0 || value != value { // zero and NaN
		return "0"
	}
	if value > -0.0000001 && value < 0.0000001 {
		return "0"
	}
	s := strconv.FormatFloat(value, 'f', 5, 64)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// EscapeName renders a PDF name without the leading slash.
func EscapeName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '+' || c == '.' || c == ':' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "#%02X", c)
		}
	}
	return b.String()
}

// LiteralBytes renders raw bytes as a PDF literal string with escaping.
func LiteralBytes(data []byte) string {
	var b strings.Builder
	b.Grow(len(data) + 2)
	b.WriteByte('(')
	for _, c := range data {
		switch c {
		case '\\', '(', ')':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		case '\b':
			b.WriteString("\\b")
		case '\f':
			b.WriteString("\\f")
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

// LiteralString renders a UTF-8 string as a PDF literal string containing its
// bytes (used for ASCII metadata and core font encodings where bytes already
// match the target encoding).
func LiteralString(s string) string { return LiteralBytes([]byte(s)) }

// HexString renders bytes as a PDF hexadecimal string.
func HexString(data []byte) string {
	return "<" + strings.ToUpper(hex.EncodeToString(data)) + ">"
}

// TextString renders a metadata text string. ASCII strings use a literal
// string; non-ASCII strings use UTF-16BE with BOM, per PDF text string rules.
func TextString(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7E {
			ascii = false
			break
		}
	}
	if ascii {
		return LiteralString(s)
	}
	units := utf16.Encode([]rune(s))
	raw := make([]byte, 2+2*len(units))
	raw[0], raw[1] = 0xFE, 0xFF
	for i, u := range units {
		raw[2+i*2] = byte(u >> 8)
		raw[3+i*2] = byte(u)
	}
	return HexString(raw)
}

// transformStrings replaces every PDF string token in text with its encrypted
// hexadecimal representation. Dictionary delimiters (<< >>) are preserved.
func transformStrings(text string, encrypt func([]byte) []byte) string {
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); {
		c := text[i]
		if c == '(' {
			if decoded, next, ok := parseLiteralString(text, i); ok {
				out.WriteString(HexString(encrypt(decoded)))
				i = next
				continue
			}
		}
		if c == '<' {
			if i+1 < len(text) && text[i+1] == '<' {
				out.WriteString("<<")
				i += 2
				continue
			}
			if decoded, next, ok := parseHexString(text, i); ok {
				out.WriteString(HexString(encrypt(decoded)))
				i = next
				continue
			}
		}
		if c == '>' && i+1 < len(text) && text[i+1] == '>' {
			out.WriteString(">>")
			i += 2
			continue
		}
		out.WriteByte(c)
		i++
	}
	return out.String()
}

func parseLiteralString(text string, start int) ([]byte, int, bool) {
	depth := 1
	i := start + 1
	decoded := make([]byte, 0, 16)
	for i < len(text) {
		c := text[i]
		if c == '\\' {
			i++
			if i >= len(text) {
				return nil, i, false
			}
			switch text[i] {
			case 'n':
				decoded = append(decoded, '\n')
				i++
			case 'r':
				decoded = append(decoded, '\r')
				i++
			case 't':
				decoded = append(decoded, '\t')
				i++
			case 'b':
				decoded = append(decoded, '\b')
				i++
			case 'f':
				decoded = append(decoded, '\f')
				i++
			case '(', ')', '\\':
				decoded = append(decoded, text[i])
				i++
			case '\r':
				i++
				if i < len(text) && text[i] == '\n' {
					i++
				}
			case '\n':
				i++
			default:
				if text[i] >= '0' && text[i] <= '7' {
					value := 0
					count := 0
					for i < len(text) && count < 3 && text[i] >= '0' && text[i] <= '7' {
						value = value*8 + int(text[i]-'0')
						i++
						count++
					}
					decoded = append(decoded, byte(value))
				} else {
					decoded = append(decoded, text[i])
					i++
				}
			}
			continue
		}
		if c == '(' {
			depth++
			decoded = append(decoded, c)
			i++
			continue
		}
		if c == ')' {
			depth--
			i++
			if depth == 0 {
				return decoded, i, true
			}
			decoded = append(decoded, c)
			continue
		}
		decoded = append(decoded, c)
		i++
	}
	return nil, i, false
}

func parseHexString(text string, start int) ([]byte, int, bool) {
	i := start + 1
	decoded := make([]byte, 0, 8)
	high := -1
	for i < len(text) {
		c := text[i]
		if c == '>' {
			if high >= 0 {
				decoded = append(decoded, byte(high<<4))
			}
			return decoded, i + 1, true
		}
		var nibble int
		switch {
		case c >= '0' && c <= '9':
			nibble = int(c - '0')
		case c >= 'a' && c <= 'f':
			nibble = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			nibble = int(c-'A') + 10
		case c == ' ' || c == '\n' || c == '\r' || c == '\t' || c == '\f' || c == 0:
			i++
			continue
		default:
			return nil, i, false
		}
		if high < 0 {
			high = nibble
		} else {
			decoded = append(decoded, byte(high<<4|nibble))
			high = -1
		}
		i++
	}
	return nil, i, false
}
