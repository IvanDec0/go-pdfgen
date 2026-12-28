package pdfdoc

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	pdffont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

const (
	maxFontCMapBytes   = 4 << 20
	maxCIDWidthEntries = 1 << 20
	maxCIDWidthRanges  = 1 << 16
)

type fontWarning struct {
	Code    TextWarningCode
	Font    string
	Message string
}

type cidWidthRange struct {
	lo, hi uint32
	width  float64
}

type loadedFont struct {
	resourceName string
	baseFont     string
	subtype      string
	rawBaseFont  string

	unsupportedCode TextWarningCode
	unsupportedMsg  string
	vertical        bool
	type0           bool
	identity        bool
	cmapFallback    int

	// Simple font state.
	enc          [256]string
	firstChar    int
	widths       []float64
	hasWidths    bool
	missingWidth float64
	coreFace     *pdffont.CoreFace

	// Type0/CID font state.
	cidSingles   map[uint32]float64
	cidRanges    []cidWidthRange
	defaultWidth float64

	ascent  float64
	descent float64

	toUnicode *toUnicodeCMap
	warnings  []fontWarning
}

func (f *loadedFont) warningFont() string {
	if f.baseFont != "" {
		return f.baseFont
	}
	return f.resourceName
}

func (f *loadedFont) addWarning(code TextWarningCode, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fontName := f.warningFont()
	for _, existing := range f.warnings {
		if existing.Code == code && existing.Message == msg {
			return
		}
	}
	f.warnings = append(f.warnings, fontWarning{Code: code, Font: fontName, Message: msg})
}

func (f *loadedFont) unavailable(code TextWarningCode, msg string) {
	f.unsupportedCode = code
	f.unsupportedMsg = msg
	f.addWarning(code, "%s", msg)
}

func stripSubsetPrefix(name string) string {
	if len(name) > 7 && name[6] == '+' {
		allUpper := true
		for i := 0; i < 6; i++ {
			if name[i] < 'A' || name[i] > 'Z' {
				allUpper = false
				break
			}
		}
		if allUpper {
			return name[7:]
		}
	}
	return name
}

func coreFaceForBaseFont(base string) (pdffont.CoreFace, bool) {
	name := strings.ToLower(strings.TrimSpace(stripSubsetPrefix(base)))
	switch name {
	case "helvetica":
		return pdffont.CoreFaceFor("helvetica", "")
	case "helvetica-bold":
		return pdffont.CoreFaceFor("helvetica", "B")
	case "helvetica-oblique":
		return pdffont.CoreFaceFor("helvetica", "I")
	case "helvetica-boldoblique":
		return pdffont.CoreFaceFor("helvetica", "BI")
	case "times-roman", "times":
		return pdffont.CoreFaceFor("times", "")
	case "times-bold":
		return pdffont.CoreFaceFor("times", "B")
	case "times-italic":
		return pdffont.CoreFaceFor("times", "I")
	case "times-bolditalic":
		return pdffont.CoreFaceFor("times", "BI")
	case "courier":
		return pdffont.CoreFaceFor("courier", "")
	case "courier-bold":
		return pdffont.CoreFaceFor("courier", "B")
	case "courier-oblique":
		return pdffont.CoreFaceFor("courier", "I")
	case "courier-boldoblique":
		return pdffont.CoreFaceFor("courier", "BI")
	case "zapfdingbats":
		return pdffont.CoreFaceFor("zapfdingbats", "")
	}
	return pdffont.CoreFace{}, false
}

func (f *loadedFont) widthForSimple(code int) float64 {
	if code < 0 {
		code = 0
	}
	if f.hasWidths {
		idx := code - f.firstChar
		if idx >= 0 && idx < len(f.widths) {
			return f.widths[idx]
		}
	}
	if f.missingWidth > 0 {
		return f.missingWidth
	}
	if f.coreFace != nil && code >= 0 && code < len(f.coreFace.Widths) {
		return float64(f.coreFace.Widths[code])
	}
	return 500
}

func (f *loadedFont) widthForCID(cid uint32) float64 {
	if f.cidSingles != nil {
		if width, ok := f.cidSingles[cid]; ok {
			return width
		}
	}
	for _, r := range f.cidRanges {
		if cid >= r.lo && cid <= r.hi {
			return r.width
		}
	}
	return f.defaultWidth
}

func (f *loadedFont) textForSimple(code int) (string, bool) {
	if f.toUnicode != nil {
		if dst, ok := f.toUnicode.lookup(1, uint32(code)); ok {
			return dst, true
		}
	}
	if code >= 0 && code < len(f.enc) && f.enc[code] != "" {
		return f.enc[code], true
	}
	return "", false
}

// loadFontResource resolves a font resource from a resources dictionary. It
// never returns nil; missing or malformed fonts produce a placeholder with a
// warning so extraction can continue and report the issue.
func (d *Document) loadFontResource(resources pdfcore.Dict, resourceName string, cache map[int]*loadedFont) *loadedFont {
	entry, ok := d.resourceEntry(resources, "Font", resourceName)
	if !ok {
		lf := &loadedFont{resourceName: resourceName}
		lf.unavailable(TextWarningMissingFont, fmt.Sprintf("font resource %q was not found", resourceName))
		return lf
	}
	if ref, isRef := entry.(pdfcore.Ref); isRef {
		if cached, exists := cache[ref.Num]; exists {
			cached.resourceName = resourceName
			return cached
		}
		lf := d.parseFontResource(resourceName, entry)
		cache[ref.Num] = lf
		return lf
	}
	return d.parseFontResource(resourceName, entry)
}

func (d *Document) resourceEntry(resources pdfcore.Dict, subdict, name string) (pdfcore.Object, bool) {
	if resources == nil {
		return nil, false
	}
	subObj, ok := resources.Get(subdict)
	if !ok {
		return nil, false
	}
	resolved, err := d.file.Resolve(subObj)
	if err != nil {
		return nil, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, false
	}
	entry, ok := dict.Get(name)
	return entry, ok
}

func (d *Document) resolveFontEntry(obj pdfcore.Object) (pdfcore.Dict, bool) {
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	return dict, ok
}

func (d *Document) parseFontResource(resourceName string, entry pdfcore.Object) *loadedFont {
	lf := &loadedFont{resourceName: resourceName, ascent: 800, descent: -200}
	fontDict, ok := d.resolveFontEntry(entry)
	if !ok {
		lf.unavailable(TextWarningMissingFont, fmt.Sprintf("font resource %q is not a dictionary", resourceName))
		return lf
	}
	subtype, _ := fontDict.NameValue("Subtype")
	baseFont, _ := fontDict.NameValue("BaseFont")
	if baseFont == "" {
		baseFont, _ = fontDict.TextValue("BaseFont")
	}
	lf.rawBaseFont = baseFont
	lf.baseFont = stripSubsetPrefix(baseFont)
	lf.subtype = subtype
	if subtype == "Type3" {
		lf.unavailable(TextWarningType3Font, "Type3 fonts are not supported for text extraction")
		return lf
	}
	lf.toUnicode = d.loadToUnicode(fontDict, lf)
	if subtype == "Type0" {
		d.parseType0Font(fontDict, lf)
	} else {
		d.parseSimpleFont(fontDict, lf)
	}
	return lf
}

func (d *Document) loadToUnicode(fontDict pdfcore.Dict, lf *loadedFont) *toUnicodeCMap {
	obj, ok := fontDict.Get("ToUnicode")
	if !ok {
		return nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		lf.addWarning(TextWarningInvalidToUnicode, "ToUnicode stream could not be resolved")
		return nil
	}
	stream, ok := resolved.(*pdfcore.Stream)
	if !ok {
		lf.addWarning(TextWarningInvalidToUnicode, "ToUnicode entry is not a stream")
		return nil
	}
	data, err := d.file.DecodeStreamLimit(stream, maxFontCMapBytes)
	if err != nil {
		lf.addWarning(TextWarningInvalidToUnicode, "ToUnicode stream could not be decoded: %v", err)
		return nil
	}
	cmap, err := parseToUnicodeCMap(data)
	if err != nil {
		lf.addWarning(TextWarningInvalidToUnicode, "ToUnicode CMap is invalid: %v", err)
		return nil
	}
	return cmap
}

func (d *Document) parseSimpleFont(fontDict pdfcore.Dict, lf *loadedFont) {
	lf.type0 = false
	if lf.subtype != "" && lf.subtype != "Type1" && lf.subtype != "TrueType" && lf.subtype != "MMType1" {
		lf.unavailable(TextWarningUnsupportedFont, fmt.Sprintf("font subtype %q is not supported", lf.subtype))
		return
	}
	if face, ok := coreFaceForBaseFont(lf.rawBaseFont); ok {
		copyFace := face
		lf.coreFace = &copyFace
		lf.ascent = float64(face.Ascent)
		lf.descent = float64(face.Descent)
	} else {
		lf.ascent = 800
		lf.descent = -200
	}
	baseEncoding := "StandardEncoding"
	var differences pdfcore.Array
	if encObj, ok := fontDict.Get("Encoding"); ok {
		if enc := d.resolveObject(encObj); enc != nil {
			switch value := enc.(type) {
			case pdfcore.Name:
				baseEncoding = string(value)
			case pdfcore.Dict:
				if nameObj, ok := value.Get("BaseEncoding"); ok {
					if resolved := d.resolveObject(nameObj); resolved != nil {
						if name, ok := resolved.(pdfcore.Name); ok {
							baseEncoding = string(name)
						}
					}
				}
				if diffObj, ok := value.Get("Differences"); ok {
					if resolved := d.resolveObject(diffObj); resolved != nil {
						if arr, ok := resolved.(pdfcore.Array); ok {
							differences = arr
						}
					}
				}
			default:
				lf.addWarning(TextWarningUnsupportedEncoding, "font encoding entry is not a name or dictionary; using StandardEncoding")
			}
		}
	}
	lf.enc = baseEncodingTable(baseEncoding)
	if !baseEncodingTableKnown(baseEncoding) {
		lf.addWarning(TextWarningUnsupportedEncoding, "unsupported base encoding %q; using StandardEncoding", baseEncoding)
		lf.enc = baseEncodingTable("StandardEncoding")
	}
	if len(differences) > 0 {
		code := -1
		for _, item := range differences {
			resolved := d.resolveObject(item)
			switch value := resolved.(type) {
			case pdfcore.Int:
				code = int(value)
			case pdfcore.Real:
				code = int(value)
			case pdfcore.Name:
				if code >= 0 && code < 256 {
					if uni, ok := glyphNameToUnicode(string(value)); ok {
						lf.enc[code] = uni
					} else {
						lf.enc[code] = ""
					}
				}
				code++
			}
		}
	}
	if first, ok := d.resolveInt(fontDict, "FirstChar"); ok {
		lf.firstChar = int(first)
		if lf.firstChar < 0 || lf.firstChar > 255 {
			lf.firstChar = 0
		}
	}
	if widthsObj, ok := fontDict.Get("Widths"); ok {
		if resolved := d.resolveObject(widthsObj); resolved != nil {
			if arr, ok := resolved.(pdfcore.Array); ok {
				maxLen := len(arr)
				if maxLen > 256-lf.firstChar {
					maxLen = 256 - lf.firstChar
				}
				if maxLen > 0 {
					lf.widths = make([]float64, 0, maxLen)
					valid := true
					for i := 0; i < len(arr) && i < maxLen; i++ {
						item := d.resolveObject(arr[i])
						value, ok := pdfcore.IsNumber(item)
						if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
							valid = false
							break
						}
						lf.widths = append(lf.widths, value)
					}
					lf.hasWidths = valid && len(lf.widths) > 0
				}
			}
		}
	}
	if descriptor, ok := d.resolveDictEntry(fontDict, "FontDescriptor"); ok {
		d.applyFontDescriptor(descriptor, lf)
	}
	if lf.ascent <= 0 || math.IsNaN(lf.ascent) || math.IsInf(lf.ascent, 0) {
		lf.ascent = 800
	}
	if lf.descent >= lf.ascent || lf.descent > 0 || math.IsNaN(lf.descent) || math.IsInf(lf.descent, 0) {
		lf.descent = -200
	}
}

func (d *Document) parseType0Font(fontDict pdfcore.Dict, lf *loadedFont) {
	lf.type0 = true
	lf.defaultWidth = 1000
	lf.ascent = 800
	lf.descent = -200
	encodingName := ""
	if encObj, ok := fontDict.Get("Encoding"); ok {
		if resolved := d.resolveObject(encObj); resolved != nil {
			switch value := resolved.(type) {
			case pdfcore.Name:
				encodingName = string(value)
			case *pdfcore.Stream:
				// Embedded CMap programs are not interpreted; ToUnicode, if
				// present, still provides code splitting and Unicode mappings.
			default:
				lf.addWarning(TextWarningUnsupportedCMap, "Type0 encoding entry is not a CMap name")
			}
		}
	}
	lf.identity = encodingName == "Identity-H" || encodingName == "Identity-V"
	if encodingName == "Identity-V" {
		lf.vertical = true
		lf.unavailable(TextWarningVerticalWriting, "vertical writing (Identity-V) is not supported")
	} else if encodingName == "Identity-H" {
		lf.cmapFallback = 2
	} else {
		if lf.toUnicode == nil {
			lf.unavailable(TextWarningUnsupportedCMap, fmt.Sprintf("unsupported Type0 encoding %q without ToUnicode", encodingName))
		} else {
			lf.addWarning(TextWarningUnsupportedCMap, "Type0 encoding %q is not Identity-H; decoded with ToUnicode and approximate widths", encodingName)
			if strings.HasSuffix(encodingName, "-V") {
				lf.vertical = true
				lf.unavailable(TextWarningVerticalWriting, "vertical writing is not supported")
			}
			if lf.toUnicode != nil && len(lf.toUnicode.lengths) > 0 {
				lf.cmapFallback = lf.toUnicode.lengths[0]
			} else {
				lf.cmapFallback = 2
			}
		}
	}
	if lf.cmapFallback == 0 {
		lf.cmapFallback = 2
	}
	if lf.identity && !lf.vertical && lf.toUnicode == nil {
		lf.addWarning(TextWarningMissingToUnicode, "missing ToUnicode CMap; decoding Identity-H codes as UTF-16BE code units")
	}

	if descObj, ok := fontDict.Get("DescendantFonts"); ok {
		if resolved := d.resolveObject(descObj); resolved != nil {
			if arr, ok := resolved.(pdfcore.Array); ok && len(arr) > 0 {
				if desc, ok := d.resolveFontEntry(arr[0]); ok {
					if descBase, _ := desc.NameValue("BaseFont"); descBase != "" && lf.rawBaseFont == "" {
						lf.rawBaseFont = descBase
						lf.baseFont = stripSubsetPrefix(descBase)
					}
					if dw, ok := d.resolveFloat(desc, "DW"); ok && dw >= 0 && !math.IsNaN(dw) && !math.IsInf(dw, 0) {
						lf.defaultWidth = dw
					}
					if descriptor, ok := d.resolveDictEntry(desc, "FontDescriptor"); ok {
						d.applyFontDescriptor(descriptor, lf)
					}
					if wObj, ok := desc.Get("W"); ok {
						d.parseCIDWidths(wObj, lf)
					}
				} else {
					lf.addWarning(TextWarningUnsupportedFont, "Type0 DescendantFonts[0] is not a dictionary")
				}
			} else {
				lf.addWarning(TextWarningUnsupportedFont, "Type0 DescendantFonts is missing or empty")
			}
		}
	} else {
		lf.addWarning(TextWarningUnsupportedFont, "Type0 font has no DescendantFonts")
	}
	if lf.ascent <= 0 || math.IsNaN(lf.ascent) || math.IsInf(lf.ascent, 0) {
		lf.ascent = 800
	}
	if lf.descent >= lf.ascent || lf.descent > 0 || math.IsNaN(lf.descent) || math.IsInf(lf.descent, 0) {
		lf.descent = -200
	}
}

func (d *Document) parseCIDWidths(obj pdfcore.Object, lf *loadedFont) {
	resolved := d.resolveObject(obj)
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		lf.addWarning(TextWarningUnsupportedFont, "CIDFont W entry is not an array")
		return
	}
	entries := 0
	for i := 0; i < len(arr); {
		if entries >= maxCIDWidthEntries {
			lf.addWarning(TextWarningUnsupportedFont, "CIDFont W array was truncated at the extraction limit")
			return
		}
		firstObj := d.resolveObject(arr[i])
		first, ok := pdfcore.IsInteger(firstObj)
		if !ok || first < 0 || first > 0xFFFFFFFF {
			lf.addWarning(TextWarningUnsupportedFont, "CIDFont W array has an invalid starting CID")
			return
		}
		if i+1 >= len(arr) {
			return
		}
		next := d.resolveObject(arr[i+1])
		if widthArr, ok := next.(pdfcore.Array); ok {
			for _, widthObj := range widthArr {
				if entries >= maxCIDWidthEntries || first > 0xFFFFFFFF {
					lf.addWarning(TextWarningUnsupportedFont, "CIDFont W array was truncated at the extraction limit")
					return
				}
				width, ok := pdfcore.IsNumber(d.resolveObject(widthObj))
				if !ok || math.IsNaN(width) || math.IsInf(width, 0) {
					continue
				}
				if lf.cidSingles == nil {
					lf.cidSingles = make(map[uint32]float64)
				}
				lf.cidSingles[uint32(first)] = width
				first++
				entries++
			}
			i += 2
			continue
		}
		if i+2 >= len(arr) {
			return
		}
		lastObj := d.resolveObject(arr[i+1])
		last, ok := pdfcore.IsInteger(lastObj)
		if !ok || last < first || last > 0xFFFFFFFF {
			lf.addWarning(TextWarningUnsupportedFont, "CIDFont W range is invalid")
			return
		}
		width, ok := pdfcore.IsNumber(d.resolveObject(arr[i+2]))
		if !ok || math.IsNaN(width) || math.IsInf(width, 0) {
			i += 3
			continue
		}
		if len(lf.cidRanges) >= maxCIDWidthRanges {
			lf.addWarning(TextWarningUnsupportedFont, "CIDFont W ranges were truncated at the extraction limit")
			return
		}
		lf.cidRanges = append(lf.cidRanges, cidWidthRange{lo: uint32(first), hi: uint32(last), width: width})
		entries++
		i += 3
	}
}

func (d *Document) applyFontDescriptor(descriptor pdfcore.Dict, lf *loadedFont) {
	if bboxObj, ok := descriptor.Get("FontBBox"); ok {
		if resolved := d.resolveObject(bboxObj); resolved != nil {
			if arr, ok := resolved.(pdfcore.Array); ok && len(arr) == 4 {
				values := make([]float64, 4)
				valid := true
				for i := range arr {
					value, ok := pdfcore.IsNumber(d.resolveObject(arr[i]))
					if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
						valid = false
						break
					}
					values[i] = value
				}
				if valid {
					if values[3] > 0 {
						lf.ascent = values[3]
					}
					if values[1] < 0 {
						lf.descent = values[1]
					}
				}
			}
		}
	}
	if ascent, ok := d.resolveFloat(descriptor, "Ascent"); ok && ascent != 0 && !math.IsNaN(ascent) && !math.IsInf(ascent, 0) {
		lf.ascent = ascent
	}
	if descent, ok := d.resolveFloat(descriptor, "Descent"); ok && descent != 0 && !math.IsNaN(descent) && !math.IsInf(descent, 0) {
		lf.descent = descent
	}
	if missing, ok := d.resolveFloat(descriptor, "MissingWidth"); ok && missing > 0 && !math.IsNaN(missing) && !math.IsInf(missing, 0) {
		lf.missingWidth = missing
	}
}

func (d *Document) resolveObject(obj pdfcore.Object) pdfcore.Object {
	if obj == nil {
		return nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return obj
	}
	return resolved
}

func (d *Document) resolveInt(dict pdfcore.Dict, key string) (int64, bool) {
	obj, ok := dict.Get(key)
	if !ok {
		return 0, false
	}
	return pdfcore.IsInteger(d.resolveObject(obj))
}

func (d *Document) resolveFloat(dict pdfcore.Dict, key string) (float64, bool) {
	obj, ok := dict.Get(key)
	if !ok {
		return 0, false
	}
	return pdfcore.IsNumber(d.resolveObject(obj))
}

func (d *Document) resolveDictEntry(dict pdfcore.Dict, key string) (pdfcore.Dict, bool) {
	obj, ok := dict.Get(key)
	if !ok {
		return nil, false
	}
	resolved := d.resolveObject(obj)
	value, ok := resolved.(pdfcore.Dict)
	return value, ok
}

func baseEncodingTableKnown(name string) bool {
	switch name {
	case "StandardEncoding", "WinAnsiEncoding", "MacRomanEncoding":
		return true
	}
	return false
}

var (
	winAnsiTable    [256]string
	standardTable   [256]string
	macRomanTable   [256]string
	encodingsReady  bool
	standardUnicode = map[byte]rune{
		0x27: '\u2019', 0x60: '\u2018',
		0xA1: '\u00A1', 0xA2: '\u00A2', 0xA3: '\u00A3', 0xA4: '\u2044',
		0xA5: '\u00A5', 0xA6: '\u0192', 0xA7: '\u00A7', 0xA8: '\u00A4',
		0xA9: '\u0027', 0xAA: '\u201C', 0xAB: '\u00AB', 0xAC: '\u2039',
		0xAD: '\u203A', 0xAE: '\uFB01', 0xAF: '\uFB02', 0xB1: '\u2013',
		0xB2: '\u2020', 0xB3: '\u2021', 0xB4: '\u00B7', 0xB6: '\u00B6',
		0xB7: '\u2022', 0xB8: '\u201A', 0xB9: '\u201E', 0xBA: '\u201D',
		0xBB: '\u00BB', 0xBC: '\u2026', 0xBD: '\u2030', 0xBF: '\u00BF',
		0xC1: '\u0060', 0xC2: '\u00B4', 0xC3: '\u02C6', 0xC4: '\u02DC',
		0xC5: '\u00AF', 0xC6: '\u02D8', 0xC7: '\u02D9', 0xC8: '\u00A8',
		0xCA: '\u02DA', 0xCB: '\u00B8', 0xCD: '\u02DD', 0xCE: '\u02DB',
		0xCF: '\u02C7', 0xD0: '\u2014', 0xE1: '\u00C6', 0xE3: '\u00AA',
		0xE8: '\u0141', 0xE9: '\u00D8', 0xEA: '\u0152', 0xEB: '\u00BA',
		0xF1: '\u00E6', 0xF5: '\u0131', 0xF8: '\u0142', 0xF9: '\u00F8',
		0xFA: '\u0153', 0xFB: '\u00DF',
	}
	macRomanUnicode = [128]rune{
		0x00C4, 0x00C5, 0x00C7, 0x00C9, 0x00D1, 0x00D6, 0x00DC, 0x00E1,
		0x00E0, 0x00E2, 0x00E4, 0x00E3, 0x00E5, 0x00E7, 0x00E9, 0x00E8,
		0x00EA, 0x00EB, 0x00ED, 0x00EC, 0x00EE, 0x00EF, 0x00F1, 0x00F3,
		0x00F2, 0x00F4, 0x00F6, 0x00F5, 0x00FA, 0x00F9, 0x00FB, 0x00FC,
		0x2020, 0x00B0, 0x00A2, 0x00A3, 0x00A7, 0x2022, 0x00B6, 0x00DF,
		0x00AE, 0x00A9, 0x2122, 0x00B4, 0x00A8, 0x2260, 0x00C6, 0x00D8,
		0x221E, 0x00B1, 0x2264, 0x2265, 0x00A5, 0x00B5, 0x2202, 0x2211,
		0x220F, 0x03C0, 0x222B, 0x00AA, 0x00BA, 0x03A9, 0x00E6, 0x00F8,
		0x00BF, 0x00A1, 0x00AC, 0x221A, 0x0192, 0x2248, 0x2206, 0x00AB,
		0x00BB, 0x2026, 0x00A0, 0x00C0, 0x00C3, 0x00D5, 0x0152, 0x0153,
		0x2013, 0x2014, 0x201C, 0x201D, 0x2018, 0x2019, 0x00F7, 0x25CA,
		0x00FF, 0x0178, 0x2044, 0x20AC, 0x2039, 0x203A, 0xFB01, 0xFB02,
		0x2021, 0x00B7, 0x201A, 0x201E, 0x2030, 0x00C2, 0x00CA, 0x00C1,
		0x00CB, 0x00C8, 0x00CD, 0x00CE, 0x00CF, 0x00CC, 0x00D3, 0x00D4,
		0xF8FF, 0x00D2, 0x00DA, 0x00DB, 0x00D9, 0x0131, 0x02C6, 0x02DC,
		0x00AF, 0x02D8, 0x02D9, 0x02DA, 0x00B8, 0x02DD, 0x02DB, 0x02C7,
	}
)

func initEncodings() {
	if encodingsReady {
		return
	}
	encodingsReady = true
	for i := 0; i < 256; i++ {
		b := byte(i)
		// WinAnsi / Windows-1252.
		switch {
		case i >= 0x20 && i <= 0x7E:
			winAnsiTable[i] = string(rune(i))
		case i == 0xA0 || i >= 0xA1:
			winAnsiTable[i] = string(rune(i))
		case i >= 0x80 && i <= 0x9F:
			if r := pdffont.WinAnsiRune(b); r != unicode.ReplacementChar {
				winAnsiTable[i] = string(r)
			}
		}
		// StandardEncoding.
		switch {
		case i >= 0x20 && i <= 0x7E:
			standardTable[i] = string(rune(i))
		}
		if r, ok := standardUnicode[b]; ok {
			standardTable[i] = string(r)
		}
		// MacRomanEncoding.
		switch {
		case i >= 0x20 && i <= 0x7E:
			macRomanTable[i] = string(rune(i))
		case i >= 0x80:
			macRomanTable[i] = string(macRomanUnicode[i-0x80])
		}
	}
}

func baseEncodingTable(name string) [256]string {
	initEncodings()
	switch name {
	case "WinAnsiEncoding":
		return winAnsiTable
	case "MacRomanEncoding":
		return macRomanTable
	default:
		return standardTable
	}
}

func glyphNameToUnicode(name string) (string, bool) {
	if name == "" {
		return "", false
	}
	if base := strings.SplitN(name, ".", 2)[0]; base != name {
		name = base
	}
	if value, ok := glyphNames[name]; ok {
		return value, true
	}
	switch {
	case strings.HasPrefix(name, "uni") && len(name) >= 7 && (len(name)-3)%4 == 0:
		raw := make([]byte, 0, len(name)-3)
		for i := 3; i < len(name); i += 4 {
			value, err := strconv.ParseUint(name[i:i+4], 16, 16)
			if err != nil {
				return "", false
			}
			raw = append(raw, byte(value>>8), byte(value))
		}
		return decodeUTF16BE(raw), true
	case strings.HasPrefix(name, "u") && len(name) >= 5 && len(name) <= 7:
		value, err := strconv.ParseUint(name[1:], 16, 32)
		if err != nil || value > unicode.MaxRune || (value >= 0xD800 && value <= 0xDFFF) {
			return "", false
		}
		return string(rune(value)), true
	}
	return "", false
}

var glyphNames = map[string]string{
	"space": " ", "exclam": "!", "quotedbl": "\"", "numbersign": "#", "dollar": "$",
	"percent": "%", "ampersand": "&", "quotesingle": "'", "parenleft": "(",
	"parenright": ")", "asterisk": "*", "plus": "+", "comma": ",", "hyphen": "-",
	"period": ".", "slash": "/", "zero": "0", "one": "1", "two": "2", "three": "3",
	"four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
	"colon": ":", "semicolon": ";", "less": "<", "equal": "=", "greater": ">",
	"question": "?", "at": "@", "bracketleft": "[", "backslash": "\\",
	"bracketright": "]", "asciicircum": "^", "underscore": "_", "grave": "`",
	"braceleft": "{", "bar": "|", "braceright": "}", "asciitilde": "~",
	"quoteright": "\u2019", "quoteleft": "\u2018", "quotesinglbase": "\u201A",
	"quotedblleft": "\u201C", "quotedblright": "\u201D", "quotedblbase": "\u201E",
	"endash": "\u2013", "emdash": "\u2014", "bullet": "\u2022", "ellipsis": "\u2026",
	"dagger": "\u2020", "daggerdbl": "\u2021", "perthousand": "\u2030",
	"guilsinglleft": "\u2039", "guilsinglright": "\u203A", "guillemotleft": "\u00AB",
	"guillemotright": "\u00BB", "florin": "\u0192",
	"fraction": "\u2044", "Euro": "\u20AC", "trademark": "\u2122", "minus": "\u2212",
	"exclamdown": "\u00A1", "cent": "\u00A2", "sterling": "\u00A3", "currency": "\u00A4",
	"yen": "\u00A5", "brokenbar": "\u00A6", "section": "\u00A7", "dieresis": "\u00A8",
	"copyright": "\u00A9", "ordfeminine": "\u00AA", "logicalnot": "\u00AC",
	"registered": "\u00AE", "macron": "\u00AF", "degree": "\u00B0", "plusminus": "\u00B1",
	"twosuperior": "\u00B2", "threesuperior": "\u00B3", "acute": "\u00B4", "mu": "\u00B5",
	"paragraph": "\u00B6", "periodcentered": "\u00B7", "cedilla": "\u00B8",
	"onesuperior": "\u00B9", "ordmasculine": "\u00BA",
	"onequarter": "\u00BC", "onehalf": "\u00BD", "threequarters": "\u00BE",
	"questiondown": "\u00BF", "Agrave": "\u00C0", "Aacute": "\u00C1",
	"Acircumflex": "\u00C2", "Atilde": "\u00C3", "Adieresis": "\u00C4", "Aring": "\u00C5",
	"AE": "\u00C6", "Ccedilla": "\u00C7", "Egrave": "\u00C8", "Eacute": "\u00C9",
	"Ecircumflex": "\u00CA", "Edieresis": "\u00CB", "Igrave": "\u00CC", "Iacute": "\u00CD",
	"Icircumflex": "\u00CE", "Idieresis": "\u00CF", "Eth": "\u00D0", "Ntilde": "\u00D1",
	"Ograve": "\u00D2", "Oacute": "\u00D3", "Ocircumflex": "\u00D4", "Otilde": "\u00D5",
	"Odieresis": "\u00D6", "multiply": "\u00D7", "Oslash": "\u00D8", "Ugrave": "\u00D9",
	"Uacute": "\u00DA", "Ucircumflex": "\u00DB", "Udieresis": "\u00DC", "Yacute": "\u00DD",
	"Thorn": "\u00DE", "germandbls": "\u00DF", "agrave": "\u00E0", "aacute": "\u00E1",
	"acircumflex": "\u00E2", "atilde": "\u00E3", "adieresis": "\u00E4", "aring": "\u00E5",
	"ae": "\u00E6", "ccedilla": "\u00E7", "egrave": "\u00E8", "eacute": "\u00E9",
	"ecircumflex": "\u00EA", "edieresis": "\u00EB", "igrave": "\u00EC", "iacute": "\u00ED",
	"icircumflex": "\u00EE", "idieresis": "\u00EF", "eth": "\u00F0", "ntilde": "\u00F1",
	"ograve": "\u00F2", "oacute": "\u00F3", "ocircumflex": "\u00F4", "otilde": "\u00F5",
	"odieresis": "\u00F6", "divide": "\u00F7", "oslash": "\u00F8", "ugrave": "\u00F9",
	"uacute": "\u00FA", "ucircumflex": "\u00FB", "udieresis": "\u00FC", "yacute": "\u00FD",
	"thorn": "\u00FE", "ydieresis": "\u00FF", "OE": "\u0152", "oe": "\u0153",
	"Scaron": "\u0160", "scaron": "\u0161", "Zcaron": "\u017D", "zcaron": "\u017E",
	"Ydieresis": "\u0178", "Lslash": "\u0141", "lslash": "\u0142", "dotlessi": "\u0131",
	"circumflex": "\u02C6", "tilde": "\u02DC", "breve": "\u02D8", "dotaccent": "\u02D9",
	"ring": "\u02DA", "ogonek": "\u02DB", "hungarumlaut": "\u02DD", "caron": "\u02C7",
	"fi": "\uFB01", "fl": "\uFB02", "ff": "\uFB00", "ffi": "\uFB03", "ffl": "\uFB04",
	"nbspace": "\u00A0", "sfthyphen": "\u00AD", "nbsp": "\u00A0",
	// Uppercase names for the remaining Latin-1 letters are covered above.
}

func init() {
	initEncodings()
	// Make sure ASCII letters resolve through the glyph-name table as well.
	for r := 'A'; r <= 'Z'; r++ {
		glyphNames[string(r)] = string(r)
	}
	for r := 'a'; r <= 'z'; r++ {
		glyphNames[string(r)] = string(r)
	}
}
