package pdfcore

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
)

// ErrUnsupportedFilter reports a stream filter this package cannot decode.
var ErrUnsupportedFilter = errors.New("pdfcore: unsupported stream filter")

// ErrStreamLimit reports that decoded stream data exceeded a caller limit.
var ErrStreamLimit = errors.New("pdfcore: stream size limit exceeded")

// DecodeFilters applies a filter pipeline to raw stream data. filters and
// parms must be resolved (no indirect references). parms may be shorter than
// filters or contain nil entries.
func DecodeFilters(data []byte, filters []string, parms []Dict) ([]byte, error) {
	return DecodeFiltersLimit(data, filters, parms, 0)
}

// DecodeFiltersLimit applies a filter pipeline with an optional maximum decoded
// size. A limit <= 0 means unlimited. Exceeding limit returns ErrStreamLimit.
func DecodeFiltersLimit(data []byte, filters []string, parms []Dict, limit int) ([]byte, error) {
	current := data
	for i, name := range filters {
		var parm Dict
		if i < len(parms) {
			parm = parms[i]
		}
		decoded, err := decodeFilter(current, name, parm, limit)
		if err != nil {
			return nil, fmt.Errorf("pdfcore: decode %s: %w", name, err)
		}
		if limit > 0 && len(decoded) > limit {
			return nil, fmt.Errorf("pdfcore: decode %s: %w", name, ErrStreamLimit)
		}
		current = decoded
	}
	if limit > 0 && len(current) > limit {
		return nil, ErrStreamLimit
	}
	return current, nil
}

func decodeFilter(data []byte, name string, parms Dict, limit int) ([]byte, error) {
	switch name {
	case "FlateDecode", "Fl":
		decoded, err := flateDecode(data, limit)
		if err != nil {
			return nil, err
		}
		return applyPredictor(decoded, parms)
	case "LZWDecode", "LZW":
		decoded, err := lzwDecode(data, parms, limit)
		if err != nil {
			return nil, err
		}
		return applyPredictor(decoded, parms)
	case "ASCIIHexDecode", "AHx":
		return asciiHexDecode(data, limit)
	case "ASCII85Decode", "A85":
		return ascii85Decode(data, limit)
	case "RunLengthDecode", "RL":
		return runLengthDecode(data, limit)
	case "Crypt":
		// Identity crypt filter; decryption is handled at the object layer.
		return data, nil
	case "DCTDecode", "DCT", "JPXDecode", "CCITTFaxDecode", "CCF", "JBIG2Decode":
		// Image codecs are passed through as compressed image data.
		return data, nil
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedFilter, name)
	}
}

func readAllLimit(r io.Reader, limit int) ([]byte, error) {
	if limit <= 0 {
		return io.ReadAll(r)
	}
	out, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil {
		return out, err
	}
	if len(out) > limit {
		return nil, ErrStreamLimit
	}
	return out, nil
}

func flateDecode(data []byte, limit int) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err == nil {
		out, readErr := readAllLimit(zr, limit)
		closeErr := zr.Close()
		if errors.Is(readErr, ErrStreamLimit) {
			return nil, ErrStreamLimit
		}
		if readErr == nil || (errors.Is(readErr, io.ErrUnexpectedEOF) && len(out) > 0) {
			_ = closeErr
			if limit > 0 && len(out) > limit {
				return nil, ErrStreamLimit
			}
			return out, nil
		}
		// Fall through to raw deflate recovery.
	}
	fr := flate.NewReader(bytes.NewReader(data))
	out, readErr := readAllLimit(fr, limit)
	_ = fr.Close()
	if errors.Is(readErr, ErrStreamLimit) {
		return nil, ErrStreamLimit
	}
	if readErr != nil && !(errors.Is(readErr, io.ErrUnexpectedEOF) && len(out) > 0) {
		return nil, readErr
	}
	if limit > 0 && len(out) > limit {
		return nil, ErrStreamLimit
	}
	return out, nil
}

func applyPredictor(data []byte, parms Dict) ([]byte, error) {
	if parms == nil {
		return data, nil
	}
	predictor := 1
	if value, ok := parms.IntValue("Predictor"); ok {
		predictor = int(value)
	}
	if predictor <= 1 {
		return data, nil
	}
	colors := 1
	if value, ok := parms.IntValue("Colors"); ok && value > 0 {
		colors = int(value)
	}
	bpc := 8
	if value, ok := parms.IntValue("BitsPerComponent"); ok && value > 0 {
		bpc = int(value)
	}
	columns := 1
	if value, ok := parms.IntValue("Columns"); ok && value > 0 {
		columns = int(value)
	}
	rowLen := (columns*colors*bpc + 7) / 8
	if rowLen <= 0 {
		return data, nil
	}
	bytesPerPixel := (colors*bpc + 7) / 8
	if bytesPerPixel < 1 {
		bytesPerPixel = 1
	}
	switch {
	case predictor == 2:
		if bpc != 8 {
			return nil, fmt.Errorf("TIFF predictor only supports 8-bit components")
		}
		out := append([]byte(nil), data...)
		for row := 0; row*rowLen < len(out); row++ {
			base := row * rowLen
			end := base + rowLen
			if end > len(out) {
				end = len(out)
			}
			for i := base + colors; i < end; i++ {
				out[i] += out[i-colors]
			}
		}
		return out, nil
	case predictor >= 10 && predictor <= 15:
		// PNG predictors: every row starts with a filter type byte.
		if len(data) == 0 {
			return data, nil
		}
		if len(data)%(rowLen+1) != 0 {
			if predictor == 10 && len(data)%rowLen == 0 {
				return data, nil
			}
			return nil, fmt.Errorf("PNG predictor row size mismatch")
		}
		rows := len(data) / (rowLen + 1)
		out := make([]byte, 0, rows*rowLen)
		prev := make([]byte, rowLen)
		for r := 0; r < rows; r++ {
			offset := r * (rowLen + 1)
			filterType := data[offset]
			row := data[offset+1 : offset+1+rowLen]
			decoded, err := unfilterPNGRow(filterType, row, prev, bytesPerPixel)
			if err != nil {
				return nil, err
			}
			out = append(out, decoded...)
			prev = decoded
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unsupported predictor %d", predictor)
	}
}

func unfilterPNGRow(filterType byte, row, prev []byte, bpp int) ([]byte, error) {
	out := make([]byte, len(row))
	switch filterType {
	case 0:
		copy(out, row)
	case 1: // Sub
		for i := range row {
			left := byte(0)
			if i >= bpp {
				left = out[i-bpp]
			}
			out[i] = row[i] + left
		}
	case 2: // Up
		for i := range row {
			out[i] = row[i] + prev[i]
		}
	case 3: // Average
		for i := range row {
			left := 0
			if i >= bpp {
				left = int(out[i-bpp])
			}
			out[i] = row[i] + byte((left+int(prev[i]))/2)
		}
	case 4: // Paeth
		for i := range row {
			left, upLeft := 0, 0
			if i >= bpp {
				left = int(out[i-bpp])
				upLeft = int(prev[i-bpp])
			}
			out[i] = row[i] + paeth(left, int(prev[i]), upLeft)
		}
	default:
		return nil, fmt.Errorf("unknown PNG filter type %d", filterType)
	}
	return out, nil
}

func paeth(a, b, c int) byte {
	p := a + b - c
	pa, pb, pc := abs(p-a), abs(p-b), abs(p-c)
	if pa <= pb && pa <= pc {
		return byte(a)
	}
	if pb <= pc {
		return byte(b)
	}
	return byte(c)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func asciiHexDecode(data []byte, limit int) ([]byte, error) {
	digits := make([]byte, 0, len(data)/2)
	for _, c := range data {
		if c == '>' {
			break
		}
		if isWhitespace(c) {
			continue
		}
		if !isHexDigit(c) {
			return nil, fmt.Errorf("invalid hex digit %q", c)
		}
		digits = append(digits, c)
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	if limit > 0 && len(digits)/2 > limit {
		return nil, ErrStreamLimit
	}
	out := make([]byte, len(digits)/2)
	for i := range out {
		out[i] = hexValue(digits[i*2])<<4 | hexValue(digits[i*2+1])
	}
	return out, nil
}

func ascii85Decode(data []byte, limit int) ([]byte, error) {
	var out bytes.Buffer
	group := make([]byte, 0, 5)
	flush := func(count int) error {
		if len(group) == 0 {
			return nil
		}
		for len(group) < 5 {
			group = append(group, 'u')
		}
		var value uint32
		for _, c := range group {
			value = value*85 + uint32(c-'!')
		}
		bytes4 := [4]byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)}
		out.Write(bytes4[:count])
		group = group[:0]
		return nil
	}
	for i := 0; i < len(data); i++ {
		c := data[i]
		if isWhitespace(c) {
			continue
		}
		if c == '~' {
			break
		}
		if c == 'z' {
			if len(group) != 0 {
				return nil, errors.New("z inside ASCII85 group")
			}
			if limit > 0 && out.Len()+4 > limit {
				return nil, ErrStreamLimit
			}
			out.Write([]byte{0, 0, 0, 0})
			continue
		}
		if c < '!' || c > 'u' {
			return nil, fmt.Errorf("invalid ASCII85 byte %q", c)
		}
		group = append(group, c)
		if len(group) == 5 {
			if limit > 0 && out.Len()+4 > limit {
				return nil, ErrStreamLimit
			}
			if err := flush(4); err != nil {
				return nil, err
			}
		}
	}
	if len(group) > 0 {
		count := len(group) - 1
		if count > 4 {
			count = 4
		}
		if limit > 0 && out.Len()+count > limit {
			return nil, ErrStreamLimit
		}
		if err := flush(count); err != nil {
			return nil, err
		}
	}
	return out.Bytes(), nil
}

func runLengthDecode(data []byte, limit int) ([]byte, error) {
	var out bytes.Buffer
	for i := 0; i < len(data); {
		length := int(data[i])
		i++
		switch {
		case length == 128:
			return out.Bytes(), nil
		case length < 128:
			count := length + 1
			if i+count > len(data) {
				count = len(data) - i
			}
			if limit > 0 && out.Len()+count > limit {
				return nil, ErrStreamLimit
			}
			out.Write(data[i : i+count])
			i += count
		default:
			if i >= len(data) {
				return out.Bytes(), nil
			}
			count := 257 - length
			if limit > 0 && out.Len()+count > limit {
				return nil, ErrStreamLimit
			}
			for j := 0; j < count; j++ {
				out.WriteByte(data[i])
			}
			i++
		}
	}
	return out.Bytes(), nil
}

func lzwDecode(data []byte, parms Dict, limit int) ([]byte, error) {
	earlyChange := 1
	if parms != nil {
		if value, ok := parms.IntValue("EarlyChange"); ok {
			earlyChange = int(value)
		}
	}
	const (
		clearCode = 256
		eodCode   = 257
	)
	reader := &bitReader{data: data}
	table := make([][]byte, 0, 4096)
	reset := func() {
		table = table[:0]
		for i := 0; i < 256; i++ {
			table = append(table, []byte{byte(i)})
		}
		table = append(table, nil, nil) // clear and EOD placeholders
	}
	reset()
	codeWidth := 9
	var out bytes.Buffer
	var previous []byte
	for {
		code, ok := reader.read(codeWidth)
		if !ok {
			break
		}
		switch {
		case code == clearCode:
			reset()
			codeWidth = 9
			previous = nil
			continue
		case code == eodCode:
			return out.Bytes(), nil
		}
		var entry []byte
		if int(code) < len(table) {
			entry = table[code]
		} else if code == len(table) && previous != nil {
			entry = append(append([]byte(nil), previous...), previous[0])
		} else {
			return nil, fmt.Errorf("invalid LZW code %d", code)
		}
		if limit > 0 && out.Len()+len(entry) > limit {
			return nil, ErrStreamLimit
		}
		out.Write(entry)
		if previous != nil {
			newEntry := append(append([]byte(nil), previous...), entry[0])
			if len(table) < 4096 {
				table = append(table, newEntry)
			}
		}
		previous = entry
		if len(table)+earlyChange >= 1<<codeWidth && codeWidth < 12 {
			codeWidth++
		}
	}
	return out.Bytes(), nil
}

type bitReader struct {
	data []byte
	bit  int
}

func (r *bitReader) read(n int) (int, bool) {
	if r.bit+n > len(r.data)*8 {
		return 0, false
	}
	value := 0
	for i := 0; i < n; i++ {
		byteIndex := r.bit / 8
		bitIndex := 7 - r.bit%8
		value = value<<1 | int((r.data[byteIndex]>>uint(bitIndex))&1)
		r.bit++
	}
	return value, true
}
