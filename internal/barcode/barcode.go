// Package barcode implements pure-Go barcode symbology encoders. Code128
// returns module bit patterns that document engines can render as vector bars.
package barcode

import (
	"errors"
	"fmt"
)

const (
	codeCodeC  = 99
	codeCodeB  = 100
	codeCodeA  = 101
	codeStartA = 103
	codeStartB = 104
	codeStartC = 105
	codeStop   = 106
)

// code128Patterns holds the standard Code 128 bar/space width patterns. Each
// pattern starts with a bar and alternates bar/space. Values 0..105 have six
// widths totaling 11 modules; the stop pattern 106 has seven widths totaling
// 13 modules.
var code128Patterns = [107][7]int{
	{2, 1, 2, 2, 2, 2},    // 0
	{2, 2, 2, 1, 2, 2},    // 1
	{2, 2, 2, 2, 2, 1},    // 2
	{1, 2, 1, 2, 2, 3},    // 3
	{1, 2, 1, 3, 2, 2},    // 4
	{1, 3, 1, 2, 2, 2},    // 5
	{1, 2, 2, 2, 1, 3},    // 6
	{1, 2, 2, 3, 1, 2},    // 7
	{1, 3, 2, 2, 1, 2},    // 8
	{2, 2, 1, 2, 1, 3},    // 9
	{2, 2, 1, 3, 1, 2},    // 10
	{2, 3, 1, 2, 1, 2},    // 11
	{1, 1, 2, 2, 3, 2},    // 12
	{1, 2, 2, 1, 3, 2},    // 13
	{1, 2, 2, 2, 3, 1},    // 14
	{1, 1, 3, 2, 2, 2},    // 15
	{1, 2, 3, 1, 2, 2},    // 16
	{1, 2, 3, 2, 2, 1},    // 17
	{2, 2, 3, 2, 1, 1},    // 18
	{2, 2, 1, 1, 3, 2},    // 19
	{2, 2, 1, 2, 3, 1},    // 20
	{2, 1, 3, 2, 1, 2},    // 21
	{2, 2, 3, 1, 1, 2},    // 22
	{3, 1, 2, 1, 3, 1},    // 23
	{3, 1, 1, 2, 2, 2},    // 24
	{3, 2, 1, 1, 2, 2},    // 25
	{3, 2, 1, 2, 2, 1},    // 26
	{3, 1, 2, 2, 1, 2},    // 27
	{3, 2, 2, 1, 1, 2},    // 28
	{3, 2, 2, 2, 1, 1},    // 29
	{2, 1, 2, 1, 2, 3},    // 30
	{2, 1, 2, 3, 2, 1},    // 31
	{2, 3, 2, 1, 2, 1},    // 32
	{1, 1, 1, 3, 2, 3},    // 33
	{1, 3, 1, 1, 2, 3},    // 34
	{1, 3, 1, 3, 2, 1},    // 35
	{1, 1, 2, 3, 1, 3},    // 36
	{1, 3, 2, 1, 1, 3},    // 37
	{1, 3, 2, 3, 1, 1},    // 38
	{2, 1, 1, 3, 1, 3},    // 39
	{2, 3, 1, 1, 1, 3},    // 40
	{2, 3, 1, 3, 1, 1},    // 41
	{1, 1, 2, 1, 3, 3},    // 42
	{1, 1, 2, 3, 3, 1},    // 43
	{1, 3, 2, 1, 3, 1},    // 44
	{1, 1, 3, 1, 2, 3},    // 45
	{1, 1, 3, 3, 2, 1},    // 46
	{1, 3, 3, 1, 2, 1},    // 47
	{3, 1, 3, 1, 2, 1},    // 48
	{2, 1, 1, 3, 3, 1},    // 49
	{2, 3, 1, 1, 3, 1},    // 50
	{2, 1, 3, 1, 1, 3},    // 51
	{2, 1, 3, 3, 1, 1},    // 52
	{2, 1, 3, 1, 3, 1},    // 53
	{3, 1, 1, 1, 2, 3},    // 54
	{3, 1, 1, 3, 2, 1},    // 55
	{3, 3, 1, 1, 2, 1},    // 56
	{3, 1, 2, 1, 1, 3},    // 57
	{3, 1, 2, 3, 1, 1},    // 58
	{3, 3, 2, 1, 1, 1},    // 59
	{3, 1, 4, 1, 1, 1},    // 60
	{2, 2, 1, 4, 1, 1},    // 61
	{4, 3, 1, 1, 1, 1},    // 62
	{1, 1, 1, 2, 2, 4},    // 63
	{1, 1, 1, 4, 2, 2},    // 64
	{1, 2, 1, 1, 2, 4},    // 65
	{1, 2, 1, 4, 2, 1},    // 66
	{1, 4, 1, 1, 2, 2},    // 67
	{1, 4, 1, 2, 2, 1},    // 68
	{1, 1, 2, 2, 1, 4},    // 69
	{1, 1, 2, 4, 1, 2},    // 70
	{1, 2, 2, 1, 1, 4},    // 71
	{1, 2, 2, 4, 1, 1},    // 72
	{1, 4, 2, 1, 1, 2},    // 73
	{1, 4, 2, 2, 1, 1},    // 74
	{2, 4, 1, 2, 1, 1},    // 75
	{2, 2, 1, 1, 1, 4},    // 76
	{4, 1, 3, 1, 1, 1},    // 77
	{2, 4, 1, 1, 1, 2},    // 78
	{1, 3, 4, 1, 1, 1},    // 79
	{1, 1, 1, 2, 4, 2},    // 80
	{1, 2, 1, 1, 4, 2},    // 81
	{1, 2, 1, 2, 4, 1},    // 82
	{1, 1, 4, 2, 1, 2},    // 83
	{1, 2, 4, 1, 1, 2},    // 84
	{1, 2, 4, 2, 1, 1},    // 85
	{4, 1, 1, 2, 1, 2},    // 86
	{4, 2, 1, 1, 1, 2},    // 87
	{4, 2, 1, 2, 1, 1},    // 88
	{2, 1, 2, 1, 4, 1},    // 89
	{2, 1, 4, 1, 2, 1},    // 90
	{4, 1, 2, 1, 2, 1},    // 91
	{1, 1, 1, 1, 4, 3},    // 92
	{1, 1, 1, 3, 4, 1},    // 93
	{1, 3, 1, 1, 4, 1},    // 94
	{1, 1, 4, 1, 1, 3},    // 95
	{1, 1, 4, 3, 1, 1},    // 96
	{4, 1, 1, 1, 1, 3},    // 97
	{4, 1, 1, 3, 1, 1},    // 98
	{1, 1, 3, 1, 4, 1},    // 99
	{1, 1, 4, 1, 3, 1},    // 100
	{3, 1, 1, 1, 4, 1},    // 101
	{4, 1, 1, 1, 3, 1},    // 102
	{2, 1, 1, 4, 1, 2},    // 103
	{2, 1, 1, 2, 1, 4},    // 104
	{2, 1, 1, 2, 3, 2},    // 105
	{2, 3, 3, 1, 1, 1, 2}, // 106
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func digitRun(data string, start int) int {
	n := 0
	for start+n < len(data) && isDigit(data[start+n]) {
		n++
	}
	return n
}

// encodeCode128Values returns the Code128 symbol values including start,
// payload, checksum and stop codes.
func encodeCode128Values(data string) ([]int, error) {
	if len(data) == 0 {
		return nil, errors.New("data is empty")
	}
	for i := 0; i < len(data); i++ {
		if data[i] >= 128 {
			return nil, fmt.Errorf("unsupported non-ASCII byte 0x%02X at position %d", data[i], i)
		}
	}
	codes := make([]int, 0, len(data)+4)
	current := byte('B')
	if len(data) >= 2 && len(data)%2 == 0 && digitRun(data, 0) == len(data) {
		current = 'C'
		codes = append(codes, codeStartC)
	} else if len(data) >= 2 && digitRun(data, 0) >= 4 {
		codes = append(codes, codeStartB)
	} else if data[0] < 32 {
		current = 'A'
		codes = append(codes, codeStartA)
	} else {
		codes = append(codes, codeStartB)
	}

	i := 0
	for i < len(data) {
		if current == 'C' {
			if i+1 < len(data) && isDigit(data[i]) && isDigit(data[i+1]) {
				codes = append(codes, int(data[i]-'0')*10+int(data[i+1]-'0'))
				i += 2
				continue
			}
			next := byte('B')
			if data[i] < 32 {
				next = 'A'
			}
			if next == 'A' {
				codes = append(codes, codeCodeA)
			} else {
				codes = append(codes, codeCodeB)
			}
			current = next
			continue
		}
		run := digitRun(data, i)
		if run >= 4 {
			if run%2 == 1 {
				codes = append(codes, int(data[i]-32))
				i++
				run--
			}
			if run >= 4 && run%2 == 0 {
				codes = append(codes, codeCodeC)
				current = 'C'
				continue
			}
		}
		c := data[i]
		if current == 'B' {
			if c >= 32 && c <= 127 {
				codes = append(codes, int(c-32))
				i++
				continue
			}
			codes = append(codes, codeCodeA)
			current = 'A'
			continue
		}
		// Code A
		if c < 32 {
			codes = append(codes, int(c+64))
			i++
			continue
		}
		if c <= 95 {
			codes = append(codes, int(c-32))
			i++
			continue
		}
		codes = append(codes, codeCodeB)
		current = 'B'
	}
	checksum := codes[0]
	for pos := 1; pos < len(codes); pos++ {
		checksum += pos * codes[pos]
	}
	codes = append(codes, checksum%103, codeStop)
	return codes, nil
}

// EncodeCode128 encodes data as a Code 128 symbol and returns one boolean per
// module, where true marks a bar and false marks a space. Data must be ASCII
// (bytes 0..127) and non-empty. The returned pattern starts with a bar and
// includes the stop pattern but no quiet zones.
func EncodeCode128(data string) ([]bool, error) {
	codes, err := encodeCode128Values(data)
	if err != nil {
		return nil, err
	}
	modules := make([]bool, 0, len(codes)*11)
	for _, code := range codes {
		if code < 0 || code >= len(code128Patterns) {
			return nil, fmt.Errorf("invalid code %d", code)
		}
		widths := code128Patterns[code]
		count := 6
		if code == codeStop {
			count = 7
		}
		bar := true
		for w := 0; w < count; w++ {
			for n := 0; n < widths[w]; n++ {
				modules = append(modules, bar)
			}
			bar = !bar
		}
	}
	return modules, nil
}
