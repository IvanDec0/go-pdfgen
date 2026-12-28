package pdfsign

import (
	"bytes"
	"crypto/x509"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Verify verifies every signature found in input. It works on arbitrary PDF
// bytes, including files with incremental revisions (/Prev chains). The
// returned error is reserved for document-level failures such as malformed
// PDFs or encrypted input; malformed individual signatures are reported as a
// SignatureReport with Error and Warnings set.
func Verify(input []byte, opts VerifyOptions) ([]SignatureReport, error) {
	file, err := pdfcore.Open(input, pdfcore.OpenOptions{})
	if err != nil {
		if errors.Is(err, pdfcore.ErrEncrypted) || errors.Is(err, pdfcore.ErrWrongPassword) {
			return nil, fmt.Errorf("%w: %v", ErrEncrypted, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
	}
	if file.Encrypted() {
		return nil, ErrEncrypted
	}
	catalog, err := file.Catalog()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
	}
	reg := collectPageRegistry(file, catalog)
	slots := collectSignatureSlots(file, catalog, reg)
	reports := make([]SignatureReport, 0, len(slots))
	verifyNow := opts.CurrentTime
	if verifyNow.IsZero() {
		verifyNow = time.Now().UTC()
	} else {
		verifyNow = verifyNow.UTC()
	}
	for _, slot := range slots {
		reports = append(reports, verifySignatureSlot(file, input, slot, opts, verifyNow))
	}
	return reports, nil
}

// Page/annotation registry.

type annotationEntry struct {
	ref  pdfcore.Ref
	page int
}

type pageRegistry struct {
	refToPage   map[int]int
	annotToPage map[int]int
	annots      []annotationEntry
}

func collectPageRegistry(file *pdfcore.File, catalog pdfcore.Dict) pageRegistry {
	reg := pageRegistry{
		refToPage:   make(map[int]int),
		annotToPage: make(map[int]int),
	}
	obj, ok := catalog.Get("Pages")
	if !ok || pdfcore.IsNull(obj) {
		return reg
	}
	visited := make(map[int]bool)
	pageNum := 0
	walkPageNode(file, obj, &reg, visited, &pageNum, 0)
	return reg
}

func walkPageNode(file *pdfcore.File, obj pdfcore.Object, reg *pageRegistry, visited map[int]bool, pageNum *int, depth int) {
	if depth > 64 || obj == nil || *pageNum > 200000 {
		return
	}
	var ref pdfcore.Ref
	hasRef := false
	if r, ok := obj.(pdfcore.Ref); ok {
		ref = r
		hasRef = true
		if visited[r.Num] {
			return
		}
		visited[r.Num] = true
	}
	resolved, err := file.Resolve(obj)
	if err != nil {
		return
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return
	}
	kidsObj, hasKids := dict.Get("Kids")
	var kids pdfcore.Array
	if hasKids && !pdfcore.IsNull(kidsObj) {
		if resolvedKids, err := file.Resolve(kidsObj); err == nil {
			kids, _ = resolvedKids.(pdfcore.Array)
		}
	}
	nodeType, _ := dict.NameValue("Type")
	isPages := nodeType == "Pages" || (nodeType == "" && len(kids) > 0)
	if isPages && len(kids) > 0 {
		for _, kid := range kids {
			walkPageNode(file, kid, reg, visited, pageNum, depth+1)
		}
		return
	}
	(*pageNum)++
	if hasRef {
		reg.refToPage[ref.Num] = *pageNum
	}
	reg.registerAnnots(file, dict, *pageNum)
}

func (reg *pageRegistry) registerAnnots(file *pdfcore.File, pageDict pdfcore.Dict, page int) {
	obj, ok := pageDict.Get("Annots")
	if !ok || pdfcore.IsNull(obj) {
		return
	}
	resolved, err := file.Resolve(obj)
	if err != nil {
		return
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		return
	}
	for _, item := range arr {
		if ref, ok := item.(pdfcore.Ref); ok {
			if _, exists := reg.annotToPage[ref.Num]; !exists {
				reg.annotToPage[ref.Num] = page
			}
			reg.annots = append(reg.annots, annotationEntry{ref: ref, page: page})
		}
	}
}

// Discovery.

type widgetHint struct {
	ref    pdfcore.Ref
	hasRef bool
	dict   pdfcore.Dict
}

type signatureSlot struct {
	fieldName   string
	fieldRef    pdfcore.Ref
	hasFieldRef bool
	fieldDict   pdfcore.Dict
	sigObj      pdfcore.Object
	sigRef      pdfcore.Ref
	hasSigRef   bool
	page        int
}

func collectSignatureSlots(file *pdfcore.File, catalog pdfcore.Dict, reg pageRegistry) []signatureSlot {
	var slots []signatureSlot
	emitted := make(map[int]bool)
	if acroObj, ok := catalog.Get("AcroForm"); ok && !pdfcore.IsNull(acroObj) {
		if resolved, err := file.Resolve(acroObj); err == nil {
			if acro, ok := resolved.(pdfcore.Dict); ok {
				if fieldsObj, ok := acro.Get("Fields"); ok {
					if fieldsResolved, err := file.Resolve(fieldsObj); err == nil {
						if fields, ok := fieldsResolved.(pdfcore.Array); ok {
							stack := make(map[int]bool)
							for _, field := range fields {
								walkSignatureField(file, field, "", "", nil, reg, emitted, &slots, stack, 0)
							}
						}
					}
				}
			}
		}
	}
	// Catch signature widgets not reachable from AcroForm /Fields.
	for _, entry := range reg.annots {
		if emitted[entry.ref.Num] {
			continue
		}
		dict, ref, hasRef, ok := resolveFieldNode(file, entry.ref)
		if !ok {
			continue
		}
		if hasRef && emitted[ref.Num] {
			continue
		}
		fieldName := ""
		if partial, ok := dict.TextValue("T"); ok {
			fieldName = partial
		}
		ft, _ := dict.NameValue("FT")
		vObj, hasV := dict.Get("V")
		if !hasV || pdfcore.IsNull(vObj) {
			ft = ""
			vObj = nil
		}
		var parentRef pdfcore.Ref
		hasParentRef := false
		if parentObj, ok := dict.Get("Parent"); ok {
			if pr, isRef := parentObj.(pdfcore.Ref); isRef {
				if emitted[pr.Num] {
					continue
				}
				if pdict, pref, pHasRef, ok := resolveFieldNode(file, parentObj); ok {
					parentRef = pref
					hasParentRef = pHasRef
					if pt, ok := pdict.NameValue("FT"); ok && ft == "" {
						ft = pt
					}
					if !hasV {
						if pv, ok := pdict.Get("V"); ok && !pdfcore.IsNull(pv) {
							vObj = pv
							hasV = true
						}
					}
					if fieldName == "" {
						if pt, ok := pdict.TextValue("T"); ok {
							fieldName = pt
						}
					}
				}
			}
		}
		if ft != "Sig" || !hasV || pdfcore.IsNull(vObj) {
			continue
		}
		slot := signatureSlot{
			fieldName:   fieldName,
			fieldRef:    ref,
			hasFieldRef: hasRef,
			fieldDict:   dict,
			sigObj:      vObj,
			page:        entry.page,
		}
		if sigRef, ok := vObj.(pdfcore.Ref); ok {
			slot.sigRef = sigRef
			slot.hasSigRef = true
		} else if hasRef {
			slot.sigRef = ref
			slot.hasSigRef = true
		}
		slots = append(slots, slot)
		if hasRef {
			emitted[ref.Num] = true
		}
		if hasParentRef {
			emitted[parentRef.Num] = true
		}
	}
	return slots
}

func resolveFieldNode(file *pdfcore.File, obj pdfcore.Object) (pdfcore.Dict, pdfcore.Ref, bool, bool) {
	if obj == nil {
		return nil, pdfcore.Ref{}, false, false
	}
	ref, hasRef := obj.(pdfcore.Ref)
	resolved, err := file.Resolve(obj)
	if err != nil {
		return nil, pdfcore.Ref{}, false, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, pdfcore.Ref{}, false, false
	}
	return dict, ref, hasRef, true
}

func walkSignatureField(file *pdfcore.File, obj pdfcore.Object, parentName, inheritedFT string, inheritedV pdfcore.Object, reg pageRegistry, emitted map[int]bool, slots *[]signatureSlot, stack map[int]bool, depth int) {
	if depth > 64 || obj == nil {
		return
	}
	dict, ref, hasRef, ok := resolveFieldNode(file, obj)
	if !ok {
		return
	}
	if hasRef {
		if stack[ref.Num] {
			return
		}
		stack[ref.Num] = true
		defer delete(stack, ref.Num)
		if emitted[ref.Num] {
			return
		}
	}
	name := parentName
	if partial, ok := dict.TextValue("T"); ok && partial != "" {
		if parentName == "" {
			name = partial
		} else {
			name = parentName + "." + partial
		}
	}
	ft := inheritedFT
	if value, ok := dict.NameValue("FT"); ok && value != "" {
		ft = value
	}
	vObj := inheritedV
	if value, ok := dict.Get("V"); ok && !pdfcore.IsNull(value) {
		vObj = value
	}

	var childFields []pdfcore.Object
	var widgets []widgetHint
	if kidsObj, ok := dict.Get("Kids"); ok {
		if kidsResolved, err := file.Resolve(kidsObj); err == nil {
			if kids, ok := kidsResolved.(pdfcore.Array); ok {
				for _, kid := range kids {
					kidDict, kidRef, kidHasRef, ok := resolveFieldNode(file, kid)
					if !ok {
						continue
					}
					_, hasT := kidDict.Get("T")
					_, hasKids := kidDict.Get("Kids")
					subtype, _ := kidDict.NameValue("Subtype")
					if hasT || (hasKids && subtype != "Widget") {
						childFields = append(childFields, kid)
					} else {
						widgets = append(widgets, widgetHint{ref: kidRef, hasRef: kidHasRef, dict: kidDict})
					}
				}
			}
		}
	}

	currentEmitted := false
	if ft == "Sig" && vObj != nil && !pdfcore.IsNull(vObj) {
		page := pageForField(file, dict, ref, hasRef, widgets, reg)
		slot := signatureSlot{
			fieldName:   name,
			fieldRef:    ref,
			hasFieldRef: hasRef,
			fieldDict:   dict,
			sigObj:      vObj,
			page:        page,
		}
		if sigRef, ok := vObj.(pdfcore.Ref); ok {
			slot.sigRef = sigRef
			slot.hasSigRef = true
		} else if hasRef {
			slot.sigRef = ref
			slot.hasSigRef = true
		}
		*slots = append(*slots, slot)
		currentEmitted = true
		if hasRef {
			emitted[ref.Num] = true
		}
	}

	childV := vObj
	if currentEmitted {
		childV = nil
	}
	for _, child := range childFields {
		walkSignatureField(file, child, name, ft, childV, reg, emitted, slots, stack, depth+1)
	}

	if !currentEmitted {
		for _, widget := range widgets {
			if hasRef && emitted[widget.ref.Num] {
				continue
			}
			kidV, hasV := widget.dict.Get("V")
			if !hasV || pdfcore.IsNull(kidV) {
				continue
			}
			kidFT, _ := widget.dict.NameValue("FT")
			if kidFT == "" {
				kidFT = ft
			}
			if kidFT != "Sig" {
				continue
			}
			kidName := name
			if partial, ok := widget.dict.TextValue("T"); ok && partial != "" {
				if name == "" {
					kidName = partial
				} else {
					kidName = name + "." + partial
				}
			}
			page := 0
			if p, ok := widget.dict.RefValue("P"); ok {
				page = reg.refToPage[p.Num]
			}
			if page == 0 && widget.hasRef {
				page = reg.annotToPage[widget.ref.Num]
				if page == 0 {
					page = reg.refToPage[widget.ref.Num]
				}
			}
			slot := signatureSlot{
				fieldName:   kidName,
				fieldRef:    widget.ref,
				hasFieldRef: widget.hasRef,
				fieldDict:   widget.dict,
				sigObj:      kidV,
				page:        page,
			}
			if sigRef, ok := kidV.(pdfcore.Ref); ok {
				slot.sigRef = sigRef
				slot.hasSigRef = true
			} else if widget.hasRef {
				slot.sigRef = widget.ref
				slot.hasSigRef = true
			}
			*slots = append(*slots, slot)
			if widget.hasRef {
				emitted[widget.ref.Num] = true
			}
		}
	}
}

func pageForField(file *pdfcore.File, dict pdfcore.Dict, ref pdfcore.Ref, hasRef bool, widgets []widgetHint, reg pageRegistry) int {
	if p, ok := dict.RefValue("P"); ok {
		if n := reg.refToPage[p.Num]; n > 0 {
			return n
		}
	}
	if hasRef {
		if n := reg.annotToPage[ref.Num]; n > 0 {
			return n
		}
		if n := reg.refToPage[ref.Num]; n > 0 {
			return n
		}
	}
	for _, widget := range widgets {
		if widget.hasRef {
			if n := reg.annotToPage[widget.ref.Num]; n > 0 {
				return n
			}
			if n := reg.refToPage[widget.ref.Num]; n > 0 {
				return n
			}
		}
		if p, ok := widget.dict.RefValue("P"); ok {
			if n := reg.refToPage[p.Num]; n > 0 {
				return n
			}
		}
	}
	_ = file
	return 0
}

// Verification of one signature.

func verifySignatureSlot(file *pdfcore.File, data []byte, slot signatureSlot, opts VerifyOptions, verifyNow time.Time) SignatureReport {
	var report SignatureReport
	report.FieldName = slot.fieldName
	report.Page = slot.page

	var rawSigObj pdfcore.Object = slot.sigObj
	if ref, ok := rawSigObj.(pdfcore.Ref); ok {
		resolved, err := file.Resolve(ref)
		if err != nil {
			report.Error = "could not resolve signature dictionary: " + err.Error()
			addWarning(&report.Warnings, WarningMalformedCMS, report.Error)
			return report
		}
		rawSigObj = resolved
	}
	sigDict, ok := rawSigObj.(pdfcore.Dict)
	if !ok {
		report.Error = "signature value is not a dictionary"
		addWarning(&report.Warnings, WarningMalformedCMS, report.Error)
		return report
	}

	report.Filter, _ = sigDict.NameValue("Filter")
	report.SubFilter, _ = sigDict.NameValue("SubFilter")
	report.Name, _ = sigDict.TextValue("Name")
	report.Reason, _ = sigDict.TextValue("Reason")
	report.Location, _ = sigDict.TextValue("Location")
	report.ContactInfo, _ = sigDict.TextValue("ContactInfo")

	var pdfSigningTime time.Time
	hasPDFSigningTime := false
	if m, ok := sigDict.TextValue("M"); ok {
		if parsed, ok := parsePDFDate(m); ok {
			pdfSigningTime = parsed
			hasPDFSigningTime = true
		}
	}

	contents, err := signatureContents(file, sigDict)
	if err != nil {
		report.Error = "malformed Contents: " + err.Error()
		addWarning(&report.Warnings, WarningMalformedContents, report.Error)
		return report
	}
	report.ContentsLength = len(contents)

	byteRange, err := parseByteRange(file, sigDict, len(data))
	if err != nil {
		report.Error = "malformed ByteRange: " + err.Error()
		addWarning(&report.Warnings, WarningMalformedByteRange, report.Error)
		return report
	}
	report.ByteRange = byteRange
	gapStart := byteRange[1]
	end0 := byteRange[0] + byteRange[1]
	start1 := byteRange[2]
	end1 := byteRange[2] + byteRange[3]
	report.TrailingChanges = len(data) - end1
	report.CoversWholeDocument = end1 == len(data)

	rawRef, hasRawRef := slotSignatureRawRef(slot)
	rawStart, rawEnd, located := 0, 0, false
	if hasRawRef {
		if offset, ok := file.ObjectOffset(rawRef.Num); ok {
			rawStart, rawEnd, located = findContentsRawRegion(data, offset)
		}
	}
	contentsRangeValid := false
	if located {
		if gapStart == rawStart && start1 == rawEnd {
			contentsRangeValid = true
		} else if rawEnd-rawStart >= 2 && data[rawStart] == '<' && data[rawEnd-1] == '>' &&
			gapStart == rawStart+1 && start1 == rawEnd-1 {
			contentsRangeValid = true
		}
	} else {
		decoded, ok := decodeGapContents(data[gapStart:start1])
		contentsRangeValid = ok && bytes.Equal(decoded, contents)
	}
	report.ContentsRangeValid = contentsRangeValid
	if !contentsRangeValid {
		report.Error = "ByteRange gap does not match the /Contents region"
		addWarning(&report.Warnings, WarningContentsMismatch, report.Error)
		return report
	}
	report.ByteRangeValid = true
	if report.TrailingChanges > 0 {
		addWarning(&report.Warnings, WarningTrailingChanges,
			fmt.Sprintf("%d byte(s) follow the signed ByteRange", report.TrailingChanges))
	}

	cms := verifyCMS(contents, [][]byte{data[byteRange[0]:end0], data[start1:end1]})
	report.CMSSize = cms.cmsSize
	report.DigestAlgorithm = cms.digestName
	report.DigestValid = cms.digestValid
	report.SignedAttributesValid = cms.signedAttrsValid
	report.SignatureValid = cms.cryptoValid && cms.signedAttrsValid && !cms.encapsulated && cms.parseError == ""
	report.Warnings = append(report.Warnings, cms.warnings...)
	if cms.parseError != "" && report.Error == "" {
		report.Error = cms.parseError
	}

	signingTime := verifyNow
	hasSigningTime := false
	if cms.hasSigningTime {
		signingTime = cms.signingTime
		hasSigningTime = true
	} else if hasPDFSigningTime {
		signingTime = pdfSigningTime
		hasSigningTime = true
	}
	if hasSigningTime {
		report.SigningTime = signingTime
		report.HasSigningTime = true
	} else {
		report.SigningTime = verifyNow
		report.HasSigningTime = false
	}

	if cms.signingCert != nil {
		cert := cms.signingCert
		report.SignerSubject = cert.Subject.String()
		report.SignerIssuer = cert.Issuer.String()
		if cert.SerialNumber != nil {
			report.SerialNumber = strings.ToUpper(cert.SerialNumber.Text(16))
		}
		report.CertNotBefore = cert.NotBefore
		report.CertNotAfter = cert.NotAfter
		verifyAt := signingTime
		if !hasSigningTime {
			verifyAt = verifyNow
		}
		if verifyAt.Before(cert.NotBefore) {
			addWarning(&report.Warnings, WarningCertificateNotYetValid,
				"signer certificate was not yet valid at the signing time")
		} else if verifyAt.After(cert.NotAfter) {
			addWarning(&report.Warnings, WarningCertificateExpired,
				"signer certificate was expired at the signing time")
		} else {
			report.CertValidAtSigningTime = true
		}
		verifyChain(&report, cert, cms.parsedCMS, opts, verifyAt)
	}

	addWarning(&report.Warnings, WarningNoTimestamp,
		"no verified RFC 3161 signature timestamp is present (PAdES B-B)")
	addWarning(&report.Warnings, WarningRevocationNotChecked,
		"certificate revocation was not checked (no OCSP or CRL access)")
	return report
}

func slotSignatureRawRef(slot signatureSlot) (pdfcore.Ref, bool) {
	if slot.hasSigRef {
		return slot.sigRef, true
	}
	if slot.hasFieldRef {
		return slot.fieldRef, true
	}
	return pdfcore.Ref{}, false
}

func signatureContents(file *pdfcore.File, sigDict pdfcore.Dict) ([]byte, error) {
	obj, ok := sigDict.Get("Contents")
	if !ok {
		return nil, errors.New("missing Contents entry")
	}
	resolved, err := file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	s, ok := resolved.(pdfcore.String)
	if !ok {
		return nil, errors.New("Contents is not a string")
	}
	return s.Value, nil
}

func parseByteRange(file *pdfcore.File, sigDict pdfcore.Dict, dataLen int) ([]int, error) {
	obj, ok := sigDict.Get("ByteRange")
	if !ok {
		return nil, errors.New("missing ByteRange entry")
	}
	resolved, err := file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		return nil, errors.New("ByteRange is not an array")
	}
	if len(arr) != 4 {
		return nil, fmt.Errorf("ByteRange must contain 4 integers, got %d", len(arr))
	}
	values := make([]int64, 4)
	for i, item := range arr {
		resolvedItem, err := file.Resolve(item)
		if err != nil {
			return nil, err
		}
		v, ok := pdfcore.IsInteger(resolvedItem)
		if !ok {
			return nil, fmt.Errorf("ByteRange element %d is not an integer", i)
		}
		if v < 0 || v > int64(dataLen) {
			return nil, fmt.Errorf("ByteRange element %d (%d) is out of range", i, v)
		}
		values[i] = v
	}
	b0, l0, b1, l1 := values[0], values[1], values[2], values[3]
	if b0 != 0 {
		return nil, errors.New("ByteRange must start at byte 0")
	}
	if l0 <= 0 || l1 <= 0 {
		return nil, errors.New("ByteRange lengths must be positive")
	}
	end0 := b0 + l0
	if end0 > int64(dataLen) {
		return nil, errors.New("first ByteRange extends past end of file")
	}
	if b1 < end0 {
		return nil, errors.New("ByteRange ranges overlap or are out of order")
	}
	if l1 > int64(dataLen)-b1 {
		return nil, errors.New("second ByteRange extends past end of file")
	}
	return []int{int(b0), int(l0), int(b1), int(l1)}, nil
}

func findContentsRawRegion(data []byte, objectOffset int) (int, int, bool) {
	if objectOffset < 0 || objectOffset >= len(data) {
		return 0, 0, false
	}
	limit := len(data)
	if idx := bytes.Index(data[objectOffset:], []byte("endobj")); idx >= 0 {
		limit = objectOffset + idx
	}
	search := objectOffset
	for search < limit {
		rel := bytes.Index(data[search:limit], []byte("/Contents"))
		if rel < 0 {
			return 0, 0, false
		}
		pos := search + rel
		after := pos + len("/Contents")
		if after < len(data) && !isPDFWhitespace(data[after]) && !isPDFDelimiter(data[after]) {
			search = pos + 1
			continue
		}
		p := skipPDFSpace(data, after, limit)
		if p >= limit {
			return 0, 0, false
		}
		if data[p] == '<' && p+1 < limit && data[p+1] != '<' {
			q := p + 1
			for q < limit {
				c := data[q]
				if c == '>' {
					return p, q + 1, true
				}
				if isPDFWhitespace(c) || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
					q++
					continue
				}
				return 0, 0, false
			}
			return 0, 0, false
		}
		if data[p] == '(' {
			q := p + 1
			depth := 1
			for q < limit {
				c := data[q]
				if c == '\\' {
					q += 2
					continue
				}
				if c == '(' {
					depth++
				} else if c == ')' {
					depth--
					if depth == 0 {
						return p, q + 1, true
					}
				}
				q++
			}
			return 0, 0, false
		}
		search = pos + 1
	}
	return 0, 0, false
}

func isPDFWhitespace(c byte) bool {
	switch c {
	case 0x00, '\t', '\n', '\f', '\r', ' ':
		return true
	}
	return false
}

func isPDFDelimiter(c byte) bool {
	switch c {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func skipPDFSpace(data []byte, pos, limit int) int {
	for pos < limit {
		c := data[pos]
		if isPDFWhitespace(c) {
			pos++
			continue
		}
		if c == '%' {
			for pos < limit && data[pos] != '\n' && data[pos] != '\r' {
				pos++
			}
			continue
		}
		break
	}
	return pos
}

func decodeGapContents(gap []byte) ([]byte, bool) {
	start, end := 0, len(gap)
	for start < end && isPDFWhitespace(gap[start]) {
		start++
	}
	for end > start && isPDFWhitespace(gap[end-1]) {
		end--
	}
	trimmed := gap[start:end]
	if len(trimmed) == 0 {
		return nil, false
	}
	if len(trimmed) >= 2 && trimmed[0] == '<' && trimmed[1] != '<' && trimmed[len(trimmed)-1] == '>' {
		return decodeHexWithWhitespace(trimmed[1 : len(trimmed)-1])
	}
	if trimmed[0] == '(' && trimmed[len(trimmed)-1] == ')' {
		obj, err := pdfcore.ParseObject(trimmed)
		if err != nil {
			return nil, false
		}
		s, ok := obj.(pdfcore.String)
		if !ok {
			return nil, false
		}
		return s.Value, true
	}
	return decodeHexWithWhitespace(trimmed)
}

func decodeHexWithWhitespace(data []byte) ([]byte, bool) {
	var digits []byte
	for _, c := range data {
		if isPDFWhitespace(c) {
			continue
		}
		if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			digits = append(digits, c)
			continue
		}
		return nil, false
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	out := make([]byte, len(digits)/2)
	for i := 0; i < len(out); i++ {
		out[i] = hexNibble(digits[i*2])<<4 | hexNibble(digits[i*2+1])
	}
	return out, true
}

func hexNibble(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	default:
		return 0
	}
}

func verifyChain(report *SignatureReport, cert *x509.Certificate, parsed *parsedCMS, opts VerifyOptions, verifyAt time.Time) {
	if opts.Roots == nil {
		addWarning(&report.Warnings, WarningNoTrustRoots,
			"no trust roots were provided; certificate chain trust was not established")
		return
	}
	intermediates := x509.NewCertPool()
	if opts.Intermediates != nil {
		intermediates = opts.Intermediates.Clone()
	}
	if parsed != nil {
		for _, embedded := range parsed.certificates {
			if embedded == nil || bytes.Equal(embedded.Raw, cert.Raw) {
				continue
			}
			intermediates.AddCert(embedded)
		}
	}
	_, err := cert.Verify(x509.VerifyOptions{
		Roots:         opts.Roots,
		Intermediates: intermediates,
		CurrentTime:   verifyAt,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err == nil {
		report.ChainTrusted = true
		return
	}
	var unknownErr x509.UnknownAuthorityError
	if errors.As(err, &unknownErr) {
		addWarning(&report.Warnings, WarningUntrustedRoot, "certificate chain is not trusted: "+err.Error())
		return
	}
	var invalidErr x509.CertificateInvalidError
	if errors.As(err, &invalidErr) && invalidErr.Reason == x509.Expired {
		if !hasWarning(report.Warnings, WarningCertificateExpired) &&
			!hasWarning(report.Warnings, WarningCertificateNotYetValid) {
			addWarning(&report.Warnings, WarningCertificateExpired,
				"certificate chain verification failed: "+err.Error())
		}
		return
	}
	if hasWarning(report.Warnings, WarningCertificateExpired) || hasWarning(report.Warnings, WarningCertificateNotYetValid) {
		return
	}
	addWarning(&report.Warnings, WarningCertificateInvalid, "certificate chain verification failed: "+err.Error())
}

func parsePDFDate(value string) (time.Time, bool) {
	s := strings.TrimSpace(value)
	if strings.HasPrefix(s, "D:") || strings.HasPrefix(s, "d:") {
		s = s[2:]
	} else {
		return time.Time{}, false
	}
	s = strings.ReplaceAll(s, "'", "")
	location := time.UTC
	if strings.HasSuffix(s, "Z") || strings.HasSuffix(s, "z") {
		s = s[:len(s)-1]
	} else if len(s) > 8 {
		if idx := strings.IndexAny(s[8:], "+-"); idx >= 0 {
			offsetText := s[8+idx:]
			s = s[:8+idx]
			sign := 1
			if strings.HasPrefix(offsetText, "-") {
				sign = -1
			}
			offsetText = strings.TrimLeft(offsetText, "+-")
			offsetText = strings.ReplaceAll(offsetText, ":", "")
			if len(offsetText) >= 4 {
				hh := int((offsetText[0]-'0')*10 + (offsetText[1] - '0'))
				mm := int((offsetText[2]-'0')*10 + (offsetText[3] - '0'))
				if hh <= 23 && mm <= 59 {
					location = time.FixedZone("", sign*(hh*3600+mm*60))
				}
			}
		}
	}
	if len(s) < 4 {
		return time.Time{}, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return time.Time{}, false
		}
	}
	if len(s) > 14 {
		s = s[:14]
	}
	read := func(start, length, fallback int) int {
		if len(s) < start+length {
			return fallback
		}
		v := 0
		for i := 0; i < length; i++ {
			v = v*10 + int(s[start+i]-'0')
		}
		return v
	}
	year := read(0, 4, 0)
	month := read(4, 2, 1)
	day := read(6, 2, 1)
	hour := read(8, 2, 0)
	minute := read(10, 2, 0)
	second := read(12, 2, 0)
	if year < 1 || month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || minute > 59 || second > 60 {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, location)
	return t.UTC(), true
}
