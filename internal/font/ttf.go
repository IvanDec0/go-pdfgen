package font

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode/utf16"
)

// Descriptor contains the PDF font descriptor metrics in 1000-unit glyph space.
type Descriptor struct {
	Ascent                 int
	Descent                int
	CapHeight              int
	ItalicAngle            int
	UnderlinePosition      int
	UnderlineThickness     int
	StemV                  int
	Flags                  int
	XMin, YMin, XMax, YMax int
	MissingWidth           int
}

// TrueType is a parsed TrueType font plus the set of UTF-8 runes used by a
// document. It can subset itself preserving original glyph IDs.
type TrueType struct {
	data       []byte
	tables     map[string]tableRecord
	unitsPerEm int
	numGlyphs  int
	numHMetric int
	advances   []uint16
	lsb        []int16
	loca       []uint32
	cmap       cmapTable
	desc       Descriptor
	psName     string
	fixedPitch bool
	usedRunes  map[rune]struct{}
}

type tableRecord struct {
	offset, length uint32
}

type cmapFormat int

const (
	cmapNone cmapFormat = iota
	cmap4
	cmap12
)

type cmapTable struct {
	data       []byte
	format     cmapFormat
	subOffset  int
	startCode  []uint16
	endCode    []uint16
	idDelta    []int16
	idRangeOff []uint16
	groups     []cmapGroup
}

type cmapGroup struct {
	start, end rune
	startGID   uint16
}

// ParseTrueType parses the tables needed for metrics, cmap lookup and subsetting.
func ParseTrueType(data []byte) (*TrueType, error) {
	if len(data) < 12 {
		return nil, errors.New("pdfgen: font: truncated sfnt header")
	}
	version := binary.BigEndian.Uint32(data[:4])
	headerOffset := 0
	if version == 0x74746366 { // 'ttcf' TrueType collection: use the first font
		if len(data) < 16 {
			return nil, errors.New("pdfgen: font: truncated TTC header")
		}
		numFonts := binary.BigEndian.Uint32(data[8:12])
		if numFonts == 0 || len(data) < 12+4*int(numFonts) {
			return nil, errors.New("pdfgen: font: invalid TTC header")
		}
		headerOffset = int(binary.BigEndian.Uint32(data[12:16]))
		if headerOffset < 0 || headerOffset+12 > len(data) {
			return nil, errors.New("pdfgen: font: invalid TTC font offset")
		}
		version = binary.BigEndian.Uint32(data[headerOffset : headerOffset+4])
	}
	if version != 0x00010000 && version != 0x74727565 { // 1.0 or 'true'
		return nil, fmt.Errorf("pdfgen: font: unsupported sfnt version 0x%08x", version)
	}
	numTables := int(binary.BigEndian.Uint16(data[headerOffset+4 : headerOffset+6]))
	if numTables <= 0 || len(data) < headerOffset+12+16*numTables {
		return nil, errors.New("pdfgen: font: invalid table directory")
	}
	f := &TrueType{data: data, tables: make(map[string]tableRecord, numTables), usedRunes: make(map[rune]struct{})}
	for i := 0; i < numTables; i++ {
		rec := data[headerOffset+12+i*16 : headerOffset+12+(i+1)*16]
		tag := string(rec[:4])
		off := binary.BigEndian.Uint32(rec[8:12])
		length := binary.BigEndian.Uint32(rec[12:16])
		if uint64(off)+uint64(length) > uint64(len(data)) {
			return nil, fmt.Errorf("pdfgen: font: table %q out of bounds", tag)
		}
		f.tables[tag] = tableRecord{offset: off, length: length}
	}
	if err := f.parseHead(); err != nil {
		return nil, err
	}
	if err := f.parseMaxp(); err != nil {
		return nil, err
	}
	if err := f.parseHhea(); err != nil {
		return nil, err
	}
	if err := f.parseHmtx(); err != nil {
		return nil, err
	}
	if err := f.parseLoca(); err != nil {
		return nil, err
	}
	if err := f.parseCmap(); err != nil {
		return nil, err
	}
	f.parsePost()
	f.parseMetadata()
	f.desc = f.buildDescriptor()
	return f, nil
}

func (f *TrueType) table(tag string) ([]byte, bool) {
	rec, ok := f.tables[tag]
	if !ok {
		return nil, false
	}
	return f.data[rec.offset : rec.offset+rec.length], true
}

func (f *TrueType) parseHead() error {
	b, ok := f.table("head")
	if !ok || len(b) < 54 {
		return errors.New("pdfgen: font: missing or truncated head table")
	}
	if binary.BigEndian.Uint32(b[12:16]) != 0x5F0F3CF5 {
		return errors.New("pdfgen: font: invalid head magic")
	}
	f.unitsPerEm = int(binary.BigEndian.Uint16(b[18:20]))
	if f.unitsPerEm <= 0 {
		f.unitsPerEm = 1000
	}
	f.desc.XMin = int(int16(binary.BigEndian.Uint16(b[36:38])))
	f.desc.YMin = int(int16(binary.BigEndian.Uint16(b[38:40])))
	f.desc.XMax = int(int16(binary.BigEndian.Uint16(b[40:42])))
	f.desc.YMax = int(int16(binary.BigEndian.Uint16(b[42:44])))
	return nil
}

func (f *TrueType) parseMaxp() error {
	b, ok := f.table("maxp")
	if !ok || len(b) < 6 {
		return errors.New("pdfgen: font: missing or truncated maxp table")
	}
	f.numGlyphs = int(binary.BigEndian.Uint16(b[4:6]))
	if f.numGlyphs <= 0 {
		return errors.New("pdfgen: font: font has no glyphs")
	}
	return nil
}

func (f *TrueType) parseHhea() error {
	b, ok := f.table("hhea")
	if !ok || len(b) < 36 {
		return errors.New("pdfgen: font: missing or truncated hhea table")
	}
	scale := 1000.0 / float64(f.unitsPerEm)
	f.desc.Ascent = int(math.Round(float64(int16(binary.BigEndian.Uint16(b[4:6]))) * scale))
	f.desc.Descent = int(math.Round(float64(int16(binary.BigEndian.Uint16(b[6:8]))) * scale))
	f.numHMetric = int(binary.BigEndian.Uint16(b[34:36]))
	if f.numHMetric <= 0 {
		f.numHMetric = 1
	}
	if f.numHMetric > f.numGlyphs {
		f.numHMetric = f.numGlyphs
	}
	return nil
}

func (f *TrueType) parseHmtx() error {
	b, ok := f.table("hmtx")
	if !ok {
		return errors.New("pdfgen: font: missing hmtx table")
	}
	need := f.numHMetric * 4
	if len(b) < need {
		return errors.New("pdfgen: font: truncated hmtx table")
	}
	f.advances = make([]uint16, f.numGlyphs)
	f.lsb = make([]int16, f.numGlyphs)
	for i := 0; i < f.numHMetric; i++ {
		f.advances[i] = binary.BigEndian.Uint16(b[i*4 : i*4+2])
		f.lsb[i] = int16(binary.BigEndian.Uint16(b[i*4+2 : i*4+4]))
	}
	lastAdvance := f.advances[f.numHMetric-1]
	lsbBase := f.numHMetric * 4
	for i := f.numHMetric; i < f.numGlyphs; i++ {
		f.advances[i] = lastAdvance
		pos := lsbBase + (i-f.numHMetric)*2
		if pos+2 <= len(b) {
			f.lsb[i] = int16(binary.BigEndian.Uint16(b[pos : pos+2]))
		}
	}
	return nil
}

func (f *TrueType) parseLoca() error {
	head, ok := f.table("head")
	if !ok || len(head) < 52 {
		return errors.New("pdfgen: font: missing head for loca")
	}
	b, ok := f.table("loca")
	if !ok {
		return errors.New("pdfgen: font: missing loca table")
	}
	format := int(int16(binary.BigEndian.Uint16(head[50:52])))
	f.loca = make([]uint32, f.numGlyphs+1)
	switch format {
	case 0:
		if len(b) < (f.numGlyphs+1)*2 {
			return errors.New("pdfgen: font: truncated short loca table")
		}
		for i := 0; i <= f.numGlyphs; i++ {
			f.loca[i] = uint32(binary.BigEndian.Uint16(b[i*2:i*2+2])) * 2
		}
	case 1:
		if len(b) < (f.numGlyphs+1)*4 {
			return errors.New("pdfgen: font: truncated long loca table")
		}
		for i := 0; i <= f.numGlyphs; i++ {
			f.loca[i] = binary.BigEndian.Uint32(b[i*4 : i*4+4])
		}
	default:
		return fmt.Errorf("pdfgen: font: unsupported loca format %d", format)
	}
	return nil
}

func (f *TrueType) parseCmap() error {
	b, ok := f.table("cmap")
	if !ok || len(b) < 4 {
		return errors.New("pdfgen: font: missing cmap table")
	}
	f.cmap.data = b
	n := int(binary.BigEndian.Uint16(b[2:4]))
	if len(b) < 4+n*8 {
		return errors.New("pdfgen: font: truncated cmap records")
	}
	bestScore := -1
	bestOff := -1
	bestFormat := cmapNone
	for i := 0; i < n; i++ {
		rec := b[4+i*8 : 4+(i+1)*8]
		platform := binary.BigEndian.Uint16(rec[0:2])
		encoding := binary.BigEndian.Uint16(rec[2:4])
		off := int(binary.BigEndian.Uint32(rec[4:8]))
		if off+2 > len(b) {
			continue
		}
		format := binary.BigEndian.Uint16(b[off : off+2])
		score := -1
		kind := cmapNone
		switch {
		case format == 12 && (platform == 3 && encoding == 10 || platform == 0):
			score, kind = 100, cmap12
		case format == 4 && platform == 3 && encoding == 1:
			score, kind = 80, cmap4
		case format == 4 && platform == 0:
			score, kind = 70, cmap4
		case format == 4 && platform == 3 && encoding == 0:
			score, kind = 50, cmap4
		}
		if score > bestScore {
			bestScore, bestOff, bestFormat = score, off, kind
		}
	}
	if bestOff < 0 {
		return errors.New("pdfgen: font: no supported Unicode cmap subtable")
	}
	f.cmap.format = bestFormat
	f.cmap.subOffset = bestOff
	if bestFormat == cmap4 {
		return f.parseCmap4(bestOff)
	}
	return f.parseCmap12(bestOff)
}

func (f *TrueType) parseCmap4(off int) error {
	b := f.cmap.data
	if off+14 > len(b) {
		return errors.New("pdfgen: font: truncated cmap format 4")
	}
	length := int(binary.BigEndian.Uint16(b[off+2 : off+4]))
	if length < 16 || off+length > len(b) {
		return errors.New("pdfgen: font: invalid cmap format 4 length")
	}
	sub := b[off : off+length]
	segCount := int(binary.BigEndian.Uint16(sub[6:8])) / 2
	pos := 14
	if pos+segCount*2+2 > len(sub) {
		return errors.New("pdfgen: font: truncated cmap format 4 segments")
	}
	f.cmap.endCode = make([]uint16, segCount)
	for i := 0; i < segCount; i++ {
		f.cmap.endCode[i] = binary.BigEndian.Uint16(sub[pos+i*2 : pos+i*2+2])
	}
	pos += segCount*2 + 2
	f.cmap.startCode = make([]uint16, segCount)
	for i := 0; i < segCount; i++ {
		f.cmap.startCode[i] = binary.BigEndian.Uint16(sub[pos+i*2 : pos+i*2+2])
	}
	pos += segCount * 2
	f.cmap.idDelta = make([]int16, segCount)
	for i := 0; i < segCount; i++ {
		f.cmap.idDelta[i] = int16(binary.BigEndian.Uint16(sub[pos+i*2 : pos+i*2+2]))
	}
	pos += segCount * 2
	if pos+segCount*2 > len(sub) {
		return errors.New("pdfgen: font: truncated cmap format 4 range offsets")
	}
	f.cmap.idRangeOff = make([]uint16, segCount)
	for i := 0; i < segCount; i++ {
		f.cmap.idRangeOff[i] = binary.BigEndian.Uint16(sub[pos+i*2 : pos+i*2+2])
	}
	return nil
}

func (f *TrueType) parseCmap12(off int) error {
	b := f.cmap.data
	if off+16 > len(b) {
		return errors.New("pdfgen: font: truncated cmap format 12")
	}
	length := int(binary.BigEndian.Uint32(b[off+4 : off+8]))
	if length < 16 || off+length > len(b) {
		return errors.New("pdfgen: font: invalid cmap format 12 length")
	}
	n := int(binary.BigEndian.Uint32(b[off+12 : off+16]))
	if n < 0 || off+16+n*12 > len(b) {
		return errors.New("pdfgen: font: truncated cmap format 12 groups")
	}
	f.cmap.groups = make([]cmapGroup, n)
	base := off + 16
	for i := 0; i < n; i++ {
		p := base + i*12
		start := binary.BigEndian.Uint32(b[p : p+4])
		end := binary.BigEndian.Uint32(b[p+4 : p+8])
		gid := binary.BigEndian.Uint32(b[p+8 : p+12])
		f.cmap.groups[i] = cmapGroup{start: rune(start), end: rune(end), startGID: uint16(gid)}
	}
	return nil
}

func (f *TrueType) parsePost() {
	f.desc.ItalicAngle = 0
	f.desc.UnderlinePosition = -100
	f.desc.UnderlineThickness = 50
	f.desc.StemV = 80
	f.desc.Flags = 4
	b, ok := f.table("post")
	if !ok || len(b) < 16 {
		return
	}
	f.desc.ItalicAngle = int(int32(binary.BigEndian.Uint32(b[4:8])) / 65536)
	f.desc.UnderlinePosition = int(math.Round(float64(int16(binary.BigEndian.Uint16(b[8:10]))) * 1000 / float64(f.unitsPerEm)))
	f.desc.UnderlineThickness = int(math.Round(float64(int16(binary.BigEndian.Uint16(b[10:12]))) * 1000 / float64(f.unitsPerEm)))
	f.fixedPitch = binary.BigEndian.Uint32(b[12:16]) != 0
	if f.fixedPitch {
		f.desc.Flags |= 1
	}
}

func (f *TrueType) parseMetadata() {
	if os2, ok := f.table("OS/2"); ok && len(os2) >= 78 {
		scale := 1000.0 / float64(f.unitsPerEm)
		typoAsc := int16(binary.BigEndian.Uint16(os2[68:70]))
		typoDesc := int16(binary.BigEndian.Uint16(os2[70:72]))
		if f.desc.Ascent == 0 && typoAsc != 0 {
			f.desc.Ascent = int(math.Round(float64(typoAsc) * scale))
		}
		if f.desc.Descent == 0 && typoDesc != 0 {
			f.desc.Descent = int(math.Round(float64(typoDesc) * scale))
		}
		weight := binary.BigEndian.Uint16(os2[4:6])
		f.desc.StemV = int(math.Round(50 + float64(weight)/100.0))
		if len(os2) >= 90 {
			cap := int16(binary.BigEndian.Uint16(os2[88:90]))
			if cap > 0 {
				f.desc.CapHeight = int(math.Round(float64(cap) * scale))
			}
		}
	}
	if f.desc.Ascent == 0 {
		f.desc.Ascent = int(math.Round(float64(f.desc.YMax) * 1000 / float64(f.unitsPerEm)))
	}
	if f.desc.Descent == 0 {
		f.desc.Descent = int(math.Round(float64(f.desc.YMin) * 1000 / float64(f.unitsPerEm)))
	}
	if f.desc.CapHeight == 0 {
		f.desc.CapHeight = f.desc.Ascent
	}
	f.desc.MissingWidth = 500
	if name, ok := f.table("name"); ok {
		f.psName = parsePostScriptName(name)
	}
	if f.psName == "" {
		f.psName = "EmbeddedFont"
	}
}

func parsePostScriptName(name []byte) string {
	if len(name) < 6 {
		return ""
	}
	count := int(binary.BigEndian.Uint16(name[2:4]))
	stringOffset := int(binary.BigEndian.Uint16(name[4:6]))
	for i := 0; i < count; i++ {
		p := 6 + i*12
		if p+12 > len(name) {
			break
		}
		platform := binary.BigEndian.Uint16(name[p : p+2])
		encoding := binary.BigEndian.Uint16(name[p+2 : p+4])
		nameID := binary.BigEndian.Uint16(name[p+6 : p+8])
		length := int(binary.BigEndian.Uint16(name[p+8 : p+10]))
		off := int(binary.BigEndian.Uint16(name[p+10 : p+12]))
		if nameID != 6 || length == 0 {
			continue
		}
		start := stringOffset + off
		if start+length > len(name) {
			continue
		}
		raw := name[start : start+length]
		if platform == 3 || platform == 0 {
			u := make([]uint16, 0, len(raw)/2)
			for j := 0; j+1 < len(raw); j += 2 {
				u = append(u, binary.BigEndian.Uint16(raw[j:j+2]))
			}
			s := string(utf16.Decode(u))
			if s != "" {
				return sanitizePSName(s)
			}
		} else if platform == 1 && encoding == 0 {
			if s := sanitizePSName(string(raw)); s != "" {
				return s
			}
		}
	}
	return ""
}

func sanitizePSName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (f *TrueType) buildDescriptor() Descriptor {
	d := f.desc
	scale := 1000.0 / float64(f.unitsPerEm)
	d.XMin = int(math.Round(float64(d.XMin) * scale))
	d.YMin = int(math.Round(float64(d.YMin) * scale))
	d.XMax = int(math.Round(float64(d.XMax) * scale))
	d.YMax = int(math.Round(float64(d.YMax) * scale))
	if d.MissingWidth == 0 {
		d.MissingWidth = 500
	}
	return d
}

// UnitsPerEm returns the font design units per em.
func (f *TrueType) UnitsPerEm() int { return f.unitsPerEm }

// PostScriptName returns the sanitized PostScript font name.
func (f *TrueType) PostScriptName() string { return f.psName }

// Descriptor returns the PDF font descriptor metrics in 1000-unit glyph space.
func (f *TrueType) Descriptor() Descriptor { return f.desc }

// NumGlyphs returns the source glyph count.
func (f *TrueType) NumGlyphs() int { return f.numGlyphs }

// GlyphIndex resolves a rune through the font's Unicode cmap.
func (f *TrueType) GlyphIndex(r rune) uint16 {
	if r < 0 {
		return 0
	}
	switch f.cmap.format {
	case cmap4:
		if r > 0xFFFF {
			return 0
		}
		return f.lookupCmap4(uint16(r))
	case cmap12:
		return f.lookupCmap12(r)
	default:
		return 0
	}
}

func (f *TrueType) lookupCmap4(code uint16) uint16 {
	for i, end := range f.cmap.endCode {
		if code > end {
			continue
		}
		start := f.cmap.startCode[i]
		if code < start {
			return 0
		}
		delta := f.cmap.idDelta[i]
		if f.cmap.idRangeOff[i] == 0 {
			return uint16(int(code) + int(delta))
		}
		// idRangeOffset is relative to its own location in the subtable.
		// Reconstruct the offset array position from the parsed layout.
		segCount := len(f.cmap.endCode)
		rangeArrayStart := 14 + 2*segCount + 2 + 2*segCount + 2*segCount
		addr := rangeArrayStart + i*2 + int(f.cmap.idRangeOff[i]) + int(code-start)*2
		sub := f.cmap.data[f.cmap.subOffset:]
		if addr < 0 || addr+2 > len(sub) {
			return 0
		}
		gid := binary.BigEndian.Uint16(sub[addr : addr+2])
		if gid == 0 {
			return 0
		}
		return uint16(int(gid) + int(delta))
	}
	return 0
}

func (f *TrueType) lookupCmap12(code rune) uint16 {
	groups := f.cmap.groups
	lo, hi := 0, len(groups)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		g := groups[mid]
		if code < g.start {
			hi = mid - 1
		} else if code > g.end {
			lo = mid + 1
		} else {
			return uint16(int(g.startGID) + int(code-g.start))
		}
	}
	return 0
}

// Advance returns the horizontal advance of a glyph in font design units.
func (f *TrueType) Advance(gid uint16) uint16 {
	if int(gid) >= len(f.advances) {
		return 0
	}
	return f.advances[gid]
}

// Width1000 returns the rune advance in 1000-unit glyph space.
func (f *TrueType) Width1000(r rune) int {
	gid := f.GlyphIndex(r)
	if gid == 0 {
		return f.desc.MissingWidth
	}
	adv := f.Advance(gid)
	if adv == 0 {
		return f.desc.MissingWidth
	}
	return int(math.Round(float64(adv) * 1000 / float64(f.unitsPerEm)))
}

// Width1000String measures a UTF-8 string in 1000-unit glyph space.
func (f *TrueType) Width1000String(s string) int {
	total := 0
	for _, r := range s {
		total += f.Width1000(r)
	}
	return total
}

// MarkUsed records a rune for later subsetting.
func (f *TrueType) MarkUsed(r rune) {
	f.usedRunes[r] = struct{}{}
}

// UsedRunes returns a copy of the rune set recorded by MarkUsed.
func (f *TrueType) UsedRunes() []rune {
	out := make([]rune, 0, len(f.usedRunes))
	for r := range f.usedRunes {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (f *TrueType) glyphData(gid uint16) ([]byte, error) {
	glyf, ok := f.table("glyf")
	if !ok {
		return nil, errors.New("pdfgen: font: missing glyf table")
	}
	if int(gid)+1 >= len(f.loca) {
		return nil, fmt.Errorf("pdfgen: font: glyph %d out of range", gid)
	}
	start, end := f.loca[gid], f.loca[gid+1]
	if start > end || uint64(end) > uint64(len(glyf)) {
		return nil, fmt.Errorf("pdfgen: font: invalid glyph %d bounds", gid)
	}
	return glyf[start:end], nil
}

func componentGlyphs(glyph []byte) []uint16 {
	if len(glyph) < 10 {
		return nil
	}
	contours := int16(binary.BigEndian.Uint16(glyph[0:2]))
	if contours >= 0 {
		return nil
	}
	var out []uint16
	pos := 10
	for pos+4 <= len(glyph) {
		flags := binary.BigEndian.Uint16(glyph[pos : pos+2])
		gid := binary.BigEndian.Uint16(glyph[pos+2 : pos+4])
		out = append(out, gid)
		pos += 4
		if flags&0x0001 != 0 { // ARG_1_AND_2_ARE_WORDS
			pos += 4
		} else {
			pos += 2
		}
		switch {
		case flags&0x0008 != 0: // WE_HAVE_A_SCALE
			pos += 2
		case flags&0x0040 != 0: // WE_HAVE_AN_X_AND_Y_SCALE
			pos += 4
		case flags&0x0080 != 0: // WE_HAVE_A_TWO_BY_TWO
			pos += 8
		}
		if flags&0x0020 == 0 { // MORE_COMPONENTS
			break
		}
		if pos < 0 || pos > len(glyph) {
			break
		}
	}
	return out
}

// Subset builds a valid TrueType font containing only glyphs referenced by the
// used rune set while preserving original glyph IDs (CIDs map to these GIDs).
func (f *TrueType) Subset() ([]byte, error) {
	usedGIDs := map[uint16]struct{}{0: {}}
	var collect func(gid uint16)
	collect = func(gid uint16) {
		if _, seen := usedGIDs[gid]; seen {
			return
		}
		usedGIDs[gid] = struct{}{}
		data, err := f.glyphData(gid)
		if err != nil {
			return
		}
		for _, comp := range componentGlyphs(data) {
			collect(comp)
		}
	}
	for _, r := range f.UsedRunes() {
		gid := f.GlyphIndex(r)
		if gid != 0 {
			collect(gid)
		} else {
			usedGIDs[0] = struct{}{}
		}
	}
	// Ensure composite components of glyph 0 are available too.
	if data, err := f.glyphData(0); err == nil {
		for _, comp := range componentGlyphs(data) {
			collect(comp)
		}
	}

	var maxGID uint16
	for gid := range usedGIDs {
		if gid > maxGID {
			maxGID = gid
		}
	}
	numGlyphs := int(maxGID) + 1
	if numGlyphs > f.numGlyphs {
		numGlyphs = f.numGlyphs
	}
	if numGlyphs < 1 {
		numGlyphs = 1
	}

	var glyf bytes.Buffer
	offsets := make([]uint32, numGlyphs+1)
	for gid := 0; gid < numGlyphs; gid++ {
		offsets[gid] = uint32(glyf.Len())
		if _, ok := usedGIDs[uint16(gid)]; ok {
			data, err := f.glyphData(uint16(gid))
			if err != nil {
				return nil, err
			}
			glyf.Write(data)
			for glyf.Len()%4 != 0 {
				glyf.WriteByte(0)
			}
		}
	}
	offsets[numGlyphs] = uint32(glyf.Len())

	loca := make([]byte, (numGlyphs+1)*4)
	for i, off := range offsets {
		binary.BigEndian.PutUint32(loca[i*4:i*4+4], off)
	}

	hmtx := make([]byte, numGlyphs*4)
	for gid := 0; gid < numGlyphs; gid++ {
		adv := f.Advance(uint16(gid))
		lsb := int16(0)
		if gid < len(f.lsb) {
			lsb = f.lsb[gid]
		}
		binary.BigEndian.PutUint16(hmtx[gid*4:gid*4+2], adv)
		binary.BigEndian.PutUint16(hmtx[gid*4+2:gid*4+4], uint16(lsb))
	}

	head, ok := f.table("head")
	if !ok {
		return nil, errors.New("pdfgen: font: missing head")
	}
	head = append([]byte(nil), head...)
	if len(head) < 54 {
		return nil, errors.New("pdfgen: font: truncated head")
	}
	head[8], head[9], head[10], head[11] = 0, 0, 0, 0
	binary.BigEndian.PutUint16(head[50:52], 1) // long loca offsets

	maxp, ok := f.table("maxp")
	if !ok || len(maxp) < 6 {
		return nil, errors.New("pdfgen: font: missing maxp")
	}
	maxp = append([]byte(nil), maxp...)
	binary.BigEndian.PutUint16(maxp[4:6], uint16(numGlyphs))

	hhea, ok := f.table("hhea")
	if !ok || len(hhea) < 36 {
		return nil, errors.New("pdfgen: font: missing hhea")
	}
	hhea = append([]byte(nil), hhea...)
	binary.BigEndian.PutUint16(hhea[34:36], uint16(numGlyphs))
	var maxAdvance uint16
	for gid := 0; gid < numGlyphs; gid++ {
		if adv := f.Advance(uint16(gid)); adv > maxAdvance {
			maxAdvance = adv
		}
	}
	binary.BigEndian.PutUint16(hhea[10:12], maxAdvance)

	tables := map[string][]byte{
		"head": head,
		"hhea": hhea,
		"maxp": maxp,
		"hmtx": hmtx,
		"loca": loca,
		"glyf": glyf.Bytes(),
	}
	tables["cmap"] = f.buildSubsetCmap(usedGIDs)
	for _, tag := range []string{"OS/2", "post", "name", "cvt ", "fpgm", "prep", "gasp"} {
		if data, ok := f.table(tag); ok && len(data) > 0 {
			tables[tag] = data
		}
	}
	return buildSFNT(tables)
}

func buildSFNT(tables map[string][]byte) ([]byte, error) {
	tags := make([]string, 0, len(tables))
	for tag := range tables {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	numTables := len(tags)
	searchRange := 0
	entrySelector := 0
	for (1 << (entrySelector + 1)) <= numTables {
		entrySelector++
	}
	if entrySelector > 0 {
		searchRange = (1 << entrySelector) * 16
	}
	rangeShift := numTables*16 - searchRange

	total := 12 + numTables*16
	offsets := make(map[string]int, numTables)
	for _, tag := range tags {
		offsets[tag] = total
		total += len(tables[tag])
		for total%4 != 0 {
			total++
		}
	}
	out := make([]byte, 0, total)
	out = appendUint32(out, 0x00010000)
	out = appendUint16(out, uint16(numTables))
	out = appendUint16(out, uint16(searchRange))
	out = appendUint16(out, uint16(entrySelector))
	out = appendUint16(out, uint16(rangeShift))
	for _, tag := range tags {
		data := tables[tag]
		out = append(out, []byte(tag)...)
		out = appendUint32(out, checksum(data))
		out = appendUint32(out, uint32(offsets[tag]))
		out = appendUint32(out, uint32(len(data)))
	}
	for _, tag := range tags {
		out = append(out, tables[tag]...)
		for len(out)%4 != 0 {
			out = append(out, 0)
		}
	}
	// Compute head checkSumAdjustment over the whole font.
	sum := checksum(out)
	adjust := uint32(0xB1B0AFBA) - sum
	headOff := offsets["head"]
	if headOff+12 > len(out) {
		return nil, errors.New("pdfgen: font: invalid assembled head table")
	}
	binary.BigEndian.PutUint32(out[headOff+8:headOff+12], adjust)
	return out, nil
}

func checksum(data []byte) uint32 {
	var sum uint32
	for i := 0; i < len(data); i += 4 {
		var word [4]byte
		copy(word[:], data[i:])
		sum += binary.BigEndian.Uint32(word[:])
	}
	return sum
}

func appendUint16(dst []byte, v uint16) []byte {
	var b [2]byte
	binary.BigEndian.PutUint16(b[:], v)
	return append(dst, b[:]...)
}

func appendUint32(dst []byte, v uint32) []byte {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return append(dst, b[:]...)
}

// buildSubsetCmap creates a compact format-4 cmap for the runes kept in the
// subset. Glyph IDs are preserved, so each entry maps its Unicode code point
// directly to the original glyph ID.
func (f *TrueType) buildSubsetCmap(usedGIDs map[uint16]struct{}) []byte {
	type segment struct {
		code, gid uint16
	}
	seen := make(map[uint16]struct{})
	var segs []segment
	for _, r := range f.UsedRunes() {
		if r < 0 || r > 0xFFFF {
			continue
		}
		gid := f.GlyphIndex(r)
		if gid == 0 {
			continue
		}
		if _, ok := usedGIDs[gid]; !ok {
			continue
		}
		code := uint16(r)
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		segs = append(segs, segment{code: code, gid: gid})
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].code < segs[j].code })
	segs = append(segs, segment{code: 0xFFFF, gid: 0})
	segCount := len(segs)
	length := 16 + 8*segCount
	sub := make([]byte, 0, length)
	sub = appendUint16(sub, 4)
	sub = appendUint16(sub, uint16(length))
	sub = appendUint16(sub, 0)
	sub = appendUint16(sub, uint16(segCount*2))
	searchRange := 1
	entrySelector := 0
	for searchRange*2 <= segCount {
		searchRange *= 2
		entrySelector++
	}
	searchRange *= 2
	sub = appendUint16(sub, uint16(searchRange))
	sub = appendUint16(sub, uint16(entrySelector))
	sub = appendUint16(sub, uint16(segCount*2-searchRange))
	for _, seg := range segs {
		sub = appendUint16(sub, seg.code)
	}
	sub = appendUint16(sub, 0) // reservedPad
	for _, seg := range segs {
		sub = appendUint16(sub, seg.code)
	}
	for _, seg := range segs {
		delta := uint16(int(seg.gid) - int(seg.code))
		sub = appendUint16(sub, delta)
	}
	for range segs {
		sub = appendUint16(sub, 0)
	}
	cmap := make([]byte, 0, 12+len(sub))
	cmap = appendUint16(cmap, 0)
	cmap = appendUint16(cmap, 1)
	cmap = appendUint16(cmap, 3)
	cmap = appendUint16(cmap, 1)
	cmap = appendUint32(cmap, 12)
	cmap = append(cmap, sub...)
	return cmap
}
