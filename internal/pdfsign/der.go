package pdfsign

import (
	"bytes"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"
)

// derElement is one parsed DER TLV. full aliases the input slice.
type derElement struct {
	tag     byte
	content []byte
	full    []byte
}

func readDER(data []byte) (derElement, []byte, error) {
	if len(data) < 2 {
		return derElement{}, nil, errors.New("truncated DER element")
	}
	tag := data[0]
	if tag&0x1f == 0x1f {
		return derElement{}, nil, errors.New("high-tag-number DER tags are not supported")
	}
	pos := 1
	b := data[pos]
	pos++
	var length uint64
	if b < 0x80 {
		length = uint64(b)
	} else {
		n := int(b & 0x7f)
		if n == 0 {
			return derElement{}, nil, errors.New("indefinite DER lengths are not supported")
		}
		if n > 4 {
			return derElement{}, nil, errors.New("DER length field is too large")
		}
		if n > len(data)-pos {
			return derElement{}, nil, errors.New("truncated DER length")
		}
		if data[pos] == 0 {
			return derElement{}, nil, errors.New("non-minimal DER length")
		}
		for i := 0; i < n; i++ {
			length = length<<8 | uint64(data[pos+i])
		}
		pos += n
		if length < 0x80 {
			return derElement{}, nil, errors.New("non-minimal DER length")
		}
	}
	if length > uint64(len(data)-pos) {
		return derElement{}, nil, errors.New("truncated DER value")
	}
	end := pos + int(length)
	el := derElement{tag: tag, content: data[pos:end], full: data[:end]}
	if end == len(data) {
		return el, nil, nil
	}
	return el, data[end:], nil
}

func readDERChildren(data []byte, limit int) ([]derElement, error) {
	var out []derElement
	rest := data
	for len(rest) > 0 {
		if limit > 0 && len(out) >= limit {
			return nil, errors.New("too many DER elements")
		}
		el, next, err := readDER(rest)
		if err != nil {
			return nil, err
		}
		out = append(out, el)
		rest = next
	}
	return out, nil
}

func derWrap(tag byte, content []byte) []byte {
	header := make([]byte, 0, 6)
	header = append(header, tag)
	n := len(content)
	switch {
	case n < 0x80:
		header = append(header, byte(n))
	case n <= 0xff:
		header = append(header, 0x81, byte(n))
	case n <= 0xffff:
		header = append(header, 0x82, byte(n>>8), byte(n))
	case n <= 0xffffff:
		header = append(header, 0x83, byte(n>>16), byte(n>>8), byte(n))
	default:
		header = append(header, 0x84, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	out := make([]byte, 0, len(header)+n)
	out = append(out, header...)
	out = append(out, content...)
	return out
}

func derConcat(elems ...[]byte) []byte {
	total := 0
	for _, el := range elems {
		total += len(el)
	}
	out := make([]byte, 0, total)
	for _, el := range elems {
		out = append(out, el...)
	}
	return out
}

func derSequence(elems ...[]byte) []byte {
	return derWrap(0x30, derConcat(elems...))
}

func derConstructed(tag byte, elems ...[]byte) []byte {
	return derWrap(tag, derConcat(elems...))
}

func derSet(elems ...[]byte) []byte {
	items := make([][]byte, len(elems))
	copy(items, elems)
	sort.SliceStable(items, func(i, j int) bool {
		return bytes.Compare(items[i], items[j]) < 0
	})
	return derWrap(0x31, derConcat(items...))
}

func derNull() []byte { return []byte{0x05, 0x00} }

func derInteger(v *big.Int) []byte {
	if v == nil || v.Sign() == 0 {
		return derWrap(0x02, []byte{0})
	}
	if v.Sign() < 0 {
		// Two's complement minimal encoding for negative values.
		abs := new(big.Int).Neg(v)
		bitLen := abs.BitLen()
		byteLen := (bitLen + 8) / 8
		mod := new(big.Int).Lsh(big.NewInt(1), uint(byteLen*8))
		val := new(big.Int).Add(mod, v)
		raw := val.Bytes()
		for len(raw) < byteLen {
			raw = append([]byte{0}, raw...)
		}
		return derWrap(0x02, raw)
	}
	raw := v.Bytes()
	if len(raw) > 0 && raw[0]&0x80 != 0 {
		raw = append([]byte{0}, raw...)
	}
	return derWrap(0x02, raw)
}

func derInt64(v int64) []byte { return derInteger(big.NewInt(v)) }

func derOctetString(data []byte) []byte { return derWrap(0x04, data) }

func encodeBase128(v int) []byte {
	if v < 0 {
		return []byte{0}
	}
	if v == 0 {
		return []byte{0}
	}
	var buf [8]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte(v & 0x7f)
		v >>= 7
	}
	out := make([]byte, 0, len(buf)-i)
	for j := i; j < len(buf); j++ {
		b := buf[j]
		if j < len(buf)-1 {
			b |= 0x80
		}
		out = append(out, b)
	}
	return out
}

func derOID(oid asn1.ObjectIdentifier) []byte {
	if len(oid) == 0 {
		return derWrap(0x06, nil)
	}
	content := encodeBase128(oid[0]*40 + oid[1])
	for _, arc := range oid[2:] {
		content = append(content, encodeBase128(arc)...)
	}
	return derWrap(0x06, content)
}

func parseOIDElement(el derElement) (asn1.ObjectIdentifier, error) {
	if el.tag != 0x06 {
		return nil, fmt.Errorf("expected OID, got tag 0x%02x", el.tag)
	}
	if len(el.content) == 0 {
		return nil, errors.New("empty OID")
	}
	var values []uint64
	var current uint64
	started := false
	for i := 0; i < len(el.content); i++ {
		b := el.content[i]
		if !started && b == 0x80 {
			return nil, errors.New("non-minimal OID subidentifier")
		}
		started = true
		if current > (^uint64(0) >> 7) {
			return nil, errors.New("OID subidentifier overflow")
		}
		current = current<<7 | uint64(b&0x7f)
		if b&0x80 == 0 {
			values = append(values, current)
			current = 0
			started = false
		}
	}
	if started {
		return nil, errors.New("truncated OID subidentifier")
	}
	if len(values) == 0 {
		return nil, errors.New("empty OID")
	}
	first := values[0]
	var oid asn1.ObjectIdentifier
	switch {
	case first < 40:
		oid = append(oid, 0, int(first))
	case first < 80:
		oid = append(oid, 1, int(first-40))
	default:
		if first-80 > uint64(^uint(0)>>1) {
			return nil, errors.New("OID arc overflow")
		}
		oid = append(oid, 2, int(first-80))
	}
	for _, v := range values[1:] {
		if v > uint64(^uint(0)>>1) {
			return nil, errors.New("OID arc overflow")
		}
		oid = append(oid, int(v))
	}
	return oid, nil
}

func parseIntegerElement(el derElement) (*big.Int, error) {
	if el.tag != 0x02 {
		return nil, fmt.Errorf("expected INTEGER, got tag 0x%02x", el.tag)
	}
	if len(el.content) == 0 {
		return nil, errors.New("empty INTEGER")
	}
	if len(el.content) > 1 {
		if el.content[0] == 0 && el.content[1]&0x80 == 0 {
			return nil, errors.New("non-minimal INTEGER")
		}
		if el.content[0] == 0xff && el.content[1]&0x80 != 0 {
			return nil, errors.New("non-minimal INTEGER")
		}
	}
	if el.content[0]&0x80 != 0 {
		// Negative integers are not used by the supported CMS fields.
		return nil, errors.New("negative INTEGER is not supported")
	}
	return new(big.Int).SetBytes(el.content), nil
}

func parseSmallIntElement(el derElement) (int, error) {
	v, err := parseIntegerElement(el)
	if err != nil {
		return 0, err
	}
	if !v.IsInt64() {
		return 0, errors.New("INTEGER out of range")
	}
	n := v.Int64()
	if n > int64(^uint(0)>>1) || n < 0 {
		return 0, errors.New("INTEGER out of range")
	}
	return int(n), nil
}

func parseAlgIDElement(el derElement) (asn1.ObjectIdentifier, error) {
	if el.tag != 0x30 {
		return nil, fmt.Errorf("expected AlgorithmIdentifier SEQUENCE, got tag 0x%02x", el.tag)
	}
	children, err := readDERChildren(el.content, 4)
	if err != nil {
		return nil, err
	}
	if len(children) < 1 {
		return nil, errors.New("empty AlgorithmIdentifier")
	}
	return parseOIDElement(children[0])
}

func derTime(t time.Time) []byte {
	t = t.UTC()
	if t.Year() >= 1950 && t.Year() <= 2049 {
		return derWrap(0x17, []byte(t.Format("060102150405Z")))
	}
	return derWrap(0x18, []byte(t.Format("20060102150405Z")))
}

func parseDERTime(el derElement) (time.Time, error) {
	value := string(el.content)
	var layouts []string
	switch el.tag {
	case 0x17:
		layouts = []string{
			"060102150405Z",
			"060102150405Z0700",
			"060102150405-0700",
			"0601021504Z",
		}
	case 0x18:
		layouts = []string{
			"20060102150405Z",
			"20060102150405.999999999Z",
			"20060102150405-0700",
		}
	default:
		return time.Time{}, fmt.Errorf("expected UTCTime or GeneralizedTime, got tag 0x%02x", el.tag)
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid DER time %q", value)
}
