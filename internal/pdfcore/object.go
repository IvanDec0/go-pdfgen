// Package pdfcore implements the PDF syntax layer shared by the reader and
// editor: the object model, tokenizer, parser, stream filters, cross-reference
// loading, the standard security handler and a deterministic serializer.
//
// It is intentionally independent from the generation engine in
// internal/engine: the engine builds documents from scratch with pdfobj, while
// this package reads and rewrites existing documents.
package pdfcore

import (
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Object is any value in the PDF object model.
type Object interface {
	pdfObject()
}

// Null is the PDF null object.
type Null struct{}

// Bool is a PDF boolean.
type Bool bool

// Int is a PDF integer.
type Int int64

// Real is a PDF real number.
type Real float64

// Name is a PDF name without its leading slash. The value is already decoded
// (that is, #XX escapes are resolved).
type Name string

// String is a PDF string object. Hex records whether the source used the
// hexadecimal syntax so serialization can preserve it.
type String struct {
	Value []byte
	Hex   bool
}

// Array is a PDF array.
type Array []Object

// Dict is a PDF dictionary keyed by decoded name.
type Dict map[string]Object

// Stream is a PDF stream: a dictionary plus raw (still encoded) data.
type Stream struct {
	Dict Dict
	Data []byte
}

// Ref is an indirect object reference.
type Ref struct {
	Num int
	Gen int
}

func (Null) pdfObject()    {}
func (Bool) pdfObject()    {}
func (Int) pdfObject()     {}
func (Real) pdfObject()    {}
func (Name) pdfObject()    {}
func (String) pdfObject()  {}
func (Array) pdfObject()   {}
func (Dict) pdfObject()    {}
func (*Stream) pdfObject() {}
func (Ref) pdfObject()     {}

// IsNull reports whether obj is nil or the PDF null object.
func IsNull(obj Object) bool {
	if obj == nil {
		return true
	}
	_, ok := obj.(Null)
	return ok
}

// Clone deep-copies an object graph. Indirect references are copied by value;
// they still point at the same indirect objects.
func Clone(obj Object) Object {
	switch v := obj.(type) {
	case nil, Null, Bool, Int, Real, Name, Ref:
		return v
	case String:
		return String{Value: append([]byte(nil), v.Value...), Hex: v.Hex}
	case Array:
		out := make(Array, len(v))
		for i, item := range v {
			out[i] = Clone(item)
		}
		return out
	case Dict:
		return v.Clone()
	case *Stream:
		if v == nil {
			return Null{}
		}
		return &Stream{Dict: v.Dict.Clone(), Data: append([]byte(nil), v.Data...)}
	default:
		return obj
	}
}

// Clone returns an independent copy of a dictionary.
func (d Dict) Clone() Dict {
	out := make(Dict, len(d))
	for key, value := range d {
		out[key] = Clone(value)
	}
	return out
}

// Get returns a dictionary entry.
func (d Dict) Get(key string) (Object, bool) {
	if d == nil {
		return nil, false
	}
	v, ok := d[key]
	return v, ok
}

// Set stores an entry, creating the map when needed.
func (d *Dict) Set(key string, value Object) {
	if *d == nil {
		*d = make(Dict)
	}
	(*d)[key] = value
}

// Delete removes an entry.
func (d Dict) Delete(key string) {
	delete(d, key)
}

// NameValue reads a name entry as a string.
func (d Dict) NameValue(key string) (string, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return "", false
	}
	name, ok := obj.(Name)
	return string(name), ok
}

// IntValue reads an integer entry.
func (d Dict) IntValue(key string) (int64, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return 0, false
	}
	switch v := obj.(type) {
	case Int:
		return int64(v), true
	case Real:
		return int64(v), true
	default:
		return 0, false
	}
}

// FloatValue reads a numeric entry as float64.
func (d Dict) FloatValue(key string) (float64, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return 0, false
	}
	switch v := obj.(type) {
	case Int:
		return float64(v), true
	case Real:
		return float64(v), true
	default:
		return 0, false
	}
}

// BoolValue reads a boolean entry.
func (d Dict) BoolValue(key string) (bool, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return false, false
	}
	v, ok := obj.(Bool)
	return bool(v), ok
}

// StringValue reads a string entry as raw bytes.
func (d Dict) StringValue(key string) ([]byte, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return nil, false
	}
	v, ok := obj.(String)
	if !ok {
		return nil, false
	}
	return v.Value, true
}

// TextValue reads a string entry decoded as UTF-8 when it carries a UTF-16
// byte order mark; otherwise the raw bytes are returned as a string.
func (d Dict) TextValue(key string) (string, bool) {
	raw, ok := d.StringValue(key)
	if !ok {
		return "", false
	}
	return DecodeTextString(raw), true
}

// ArrayValue reads an array entry.
func (d Dict) ArrayValue(key string) (Array, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return nil, false
	}
	v, ok := obj.(Array)
	return v, ok
}

// DictValue reads a nested dictionary entry.
func (d Dict) DictValue(key string) (Dict, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return nil, false
	}
	v, ok := obj.(Dict)
	return v, ok
}

// RefValue reads an indirect reference entry.
func (d Dict) RefValue(key string) (Ref, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return Ref{}, false
	}
	v, ok := obj.(Ref)
	return v, ok
}

// StreamValue reads a stream entry.
func (d Dict) StreamValue(key string) (*Stream, bool) {
	obj, ok := d.Get(key)
	if !ok {
		return nil, false
	}
	v, ok := obj.(*Stream)
	return v, ok
}

// DecodeTextString converts a PDF text string (UTF-16BE with BOM, UTF-8 with
// BOM, or PDFDocEncoding) into a Go string. Non-ASCII PDFDocEncoding bytes are
// kept as their Latin-1 equivalent, which is lossless for the common cases.
func DecodeTextString(raw []byte) string {
	switch {
	case len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF:
		var b strings.Builder
		for i := 2; i+1 < len(raw); i += 2 {
			r := rune(raw[i])<<8 | rune(raw[i+1])
			if r >= 0xD800 && r <= 0xDBFF && i+3 < len(raw) {
				low := rune(raw[i+2])<<8 | rune(raw[i+3])
				if low >= 0xDC00 && low <= 0xDFFF {
					r = 0x10000 + (r-0xD800)<<10 + (low - 0xDC00)
					i += 2
				}
			}
			b.WriteRune(r)
		}
		return b.String()
	case len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF:
		return string(raw[3:])
	default:
		// PDFDocEncoding is close enough to Latin-1 for the printable range;
		// map the handful of defined control positions to their Unicode value.
		var b strings.Builder
		for _, c := range raw {
			b.WriteRune(pdfDocRune(c))
		}
		return b.String()
	}
}

func pdfDocRune(c byte) rune {
	switch c {
	case 0x80:
		return 0x2022
	case 0x81:
		return 0x2020
	case 0x82:
		return 0x2021
	case 0x83:
		return 0x2026
	case 0x84:
		return 0x2014
	case 0x85:
		return 0x2013
	case 0x86:
		return 0x0192
	case 0x87:
		return 0x2044
	case 0x88:
		return 0x2039
	case 0x89:
		return 0x203A
	case 0x8A:
		return 0x2212
	case 0x8B:
		return 0x2030
	case 0x8C:
		return 0x201E
	case 0x8D:
		return 0x201C
	case 0x8E:
		return 0x201D
	case 0x8F:
		return 0x2018
	case 0x90:
		return 0x2019
	case 0x91:
		return 0x201A
	case 0x92:
		return 0x2122
	case 0x93:
		return 0xFB01
	case 0x94:
		return 0xFB02
	case 0x95:
		return 0x0141
	case 0x96:
		return 0x0152
	case 0x97:
		return 0x0160
	case 0x98:
		return 0x0178
	case 0x99:
		return 0x017D
	case 0x9A:
		return 0x0131
	case 0x9B:
		return 0x0142
	case 0x9C:
		return 0x0153
	case 0x9D:
		return 0x0161
	case 0x9E:
		return 0x017E
	case 0x9F:
		return 0xFFFD
	case 0xA0:
		return 0x20AC
	default:
		return rune(c)
	}
}

// EncodeTextString encodes a Go string as a PDF text string. UTF-16BE with a
// BOM is used when the text contains characters outside Latin-1.
func EncodeTextString(s string) String {
	ascii := true
	for _, r := range s {
		if r > 0xFF {
			ascii = false
			break
		}
	}
	if ascii {
		raw := make([]byte, 0, len(s))
		for _, r := range s {
			raw = append(raw, byte(r))
		}
		return String{Value: raw}
	}
	raw := []byte{0xFE, 0xFF}
	for _, r := range s {
		if r > 0xFFFF {
			r -= 0x10000
			high := 0xD800 + (r >> 10)
			low := 0xDC00 + (r & 0x3FF)
			raw = append(raw, byte(high>>8), byte(high), byte(low>>8), byte(low))
			continue
		}
		raw = append(raw, byte(r>>8), byte(r))
	}
	return String{Value: raw, Hex: true}
}

// WriteObject serializes obj as PDF syntax into w.
func WriteObject(w *bytes.Buffer, obj Object) error {
	switch v := obj.(type) {
	case nil, Null:
		w.WriteString("null")
	case Bool:
		if v {
			w.WriteString("true")
		} else {
			w.WriteString("false")
		}
	case Int:
		w.WriteString(strconv.FormatInt(int64(v), 10))
	case Real:
		w.WriteString(FormatReal(float64(v)))
	case Name:
		writeName(w, string(v))
	case String:
		writeString(w, v)
	case Array:
		w.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				w.WriteByte(' ')
			}
			if err := WriteObject(w, item); err != nil {
				return err
			}
		}
		w.WriteByte(']')
	case Dict:
		writeDict(w, v)
	case Ref:
		w.WriteString(strconv.Itoa(v.Num))
		w.WriteByte(' ')
		w.WriteString(strconv.Itoa(v.Gen))
		w.WriteString(" R")
	case *Stream:
		if v == nil {
			w.WriteString("null")
			return nil
		}
		dict := v.Dict.Clone()
		dict["Length"] = Int(len(v.Data))
		writeDict(w, dict)
		w.WriteString("\nstream\n")
		w.Write(v.Data)
		w.WriteString("\nendstream")
	default:
		return fmt.Errorf("pdfcore: unsupported object type %T", obj)
	}
	return nil
}

// ObjectBytes returns the serialized PDF syntax of obj.
func ObjectBytes(obj Object) ([]byte, error) {
	var buf bytes.Buffer
	if err := WriteObject(&buf, obj); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeDict(w *bytes.Buffer, d Dict) {
	w.WriteString("<<")
	keys := make([]string, 0, len(d))
	for key := range d {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := d[key]
		if value == nil {
			continue
		}
		w.WriteByte(' ')
		writeName(w, key)
		w.WriteByte(' ')
		_ = WriteObject(w, value)
	}
	if len(keys) > 0 {
		w.WriteByte(' ')
	}
	w.WriteString(">>")
}

func writeName(w *bytes.Buffer, name string) {
	w.WriteByte('/')
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c == 0 || isWhitespace(c) || isDelimiter(c) || c == '#' {
			fmt.Fprintf(w, "#%02X", c)
			continue
		}
		w.WriteByte(c)
	}
}

func writeString(w *bytes.Buffer, s String) {
	if s.Hex {
		w.WriteByte('<')
		const hexDigits = "0123456789ABCDEF"
		for _, b := range s.Value {
			w.WriteByte(hexDigits[b>>4])
			w.WriteByte(hexDigits[b&0x0F])
		}
		w.WriteByte('>')
		return
	}
	w.WriteByte('(')
	for _, b := range s.Value {
		switch b {
		case '(', ')', '\\':
			w.WriteByte('\\')
			w.WriteByte(b)
		case '\n':
			w.WriteString(`\n`)
		case '\r':
			w.WriteString(`\r`)
		case '\t':
			w.WriteString(`\t`)
		case '\b':
			w.WriteString(`\b`)
		case '\f':
			w.WriteString(`\f`)
		default:
			if b < 0x20 || b > 0x7E {
				fmt.Fprintf(w, "\\%03o", b)
			} else {
				w.WriteByte(b)
			}
		}
	}
	w.WriteByte(')')
}

// FormatReal formats a float with PDF-compatible decimal notation.
func FormatReal(value float64) string {
	if value == 0 {
		return "0"
	}
	s := strconv.FormatFloat(value, 'f', -1, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimRight(s, ".")
	}
	if s == "" || s == "-0" {
		return "0"
	}
	return s
}

// IsInteger reports whether obj is a numeric integer value.
func IsInteger(obj Object) (int64, bool) {
	switch v := obj.(type) {
	case Int:
		return int64(v), true
	case Real:
		if float64(v) == float64(int64(v)) {
			return int64(v), true
		}
	}
	return 0, false
}

// IsNumber reports whether obj is an integer or real value.
func IsNumber(obj Object) (float64, bool) {
	switch v := obj.(type) {
	case Int:
		return float64(v), true
	case Real:
		return float64(v), true
	}
	return 0, false
}
