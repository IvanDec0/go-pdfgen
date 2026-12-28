package pdfcore

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
)

// ErrRepairNoPages reports that repair could not recover any page.
var ErrRepairNoPages = errors.New("pdfcore: repair recovered no pages")

// ErrRepairEncrypted reports that an encrypted document is too damaged to
// repair because the trailer ID required to derive the encryption key is gone.
var ErrRepairEncrypted = errors.New("pdfcore: encrypted document cannot be repaired without trailer ID")

// RepairWarningCode identifies the category of a repair warning.
type RepairWarningCode string

const (
	// RepairWarningStartXRef reports a missing, broken or out-of-range
	// startxref value.
	RepairWarningStartXRef RepairWarningCode = "startxref"
	// RepairWarningXRef reports a missing, corrupt or unusable cross-reference
	// table, xref stream or object stream.
	RepairWarningXRef RepairWarningCode = "xref"
	// RepairWarningTrailer reports a missing or reconstructed trailer entry.
	RepairWarningTrailer RepairWarningCode = "trailer"
	// RepairWarningCatalog reports catalog reconstruction or selection.
	RepairWarningCatalog RepairWarningCode = "catalog"
	// RepairWarningPageTree reports broken page tree nodes skipped during
	// recovery.
	RepairWarningPageTree RepairWarningCode = "page-tree"
	// RepairWarningStreamLength reports stream /Length values corrected by
	// scanning for endstream.
	RepairWarningStreamLength RepairWarningCode = "stream-length"
	// RepairWarningSkippedObjects reports malformed object candidates skipped
	// during the linear scan.
	RepairWarningSkippedObjects RepairWarningCode = "skipped-objects"
	// RepairWarningScanLimit reports that a repair bound was reached.
	RepairWarningScanLimit RepairWarningCode = "scan-limit"
)

// RepairWarning is a recoverable problem encountered while repairing a PDF.
type RepairWarning struct {
	Code    RepairWarningCode
	Message string
}

// RepairReport summarizes a repair pass over a damaged PDF. Counts are zero
// for clean opens (Repaired false). Warnings are bounded and deterministic;
// Repaired is true whenever the linear recovery path was used, including a
// fallback after an apparently valid but unusable cross-reference table.
type RepairReport struct {
	Repaired           bool
	ObjectsRecovered   int
	ObjectsSkipped     int
	CompressedObjects  int
	StreamLengthsFixed int
	PagesRecovered     int
	Warnings           []RepairWarning
}

const (
	maxRepairWarnings      = 64
	maxRepairScanSize      = 64 << 20
	maxRepairObjects       = 50_000
	maxRepairObjectNumber  = 100_000
	maxRepairTrailerTries  = 64
	maxRepairObjStmDecoded = 16 << 20
	maxRepairObjectStreamN = 20_000
	maxRepairPageTreeDepth = 64
	maxRepairPages         = 50_000
)

// RepairReport returns the recovery outcome for this file. It is empty for a
// clean open without WithRepair/Repair.
func (f *File) RepairReport() RepairReport {
	if f == nil {
		return RepairReport{}
	}
	out := f.repairReport
	out.Warnings = append([]RepairWarning(nil), f.repairReport.Warnings...)
	return out
}

func (f *File) addRepairWarning(code RepairWarningCode, message string) {
	if len(f.repairReport.Warnings) >= maxRepairWarnings {
		return
	}
	if len(message) > 240 {
		message = message[:237] + "..."
	}
	f.repairReport.Warnings = append(f.repairReport.Warnings, RepairWarning{Code: code, Message: message})
}

func (f *File) noteStreamLengthFix(num int) {
	if !f.repairMode || num <= 0 {
		return
	}
	if f.streamFixed == nil {
		f.streamFixed = make(map[int]bool)
	}
	if f.streamFixed[num] {
		return
	}
	f.streamFixed[num] = true
	f.repairReport.StreamLengthsFixed++
	if f.repairReport.StreamLengthsFixed == 1 {
		f.addRepairWarning(RepairWarningStreamLength, "one or more stream /Length values were corrected by scanning for endstream")
	}
}

func (f *File) resetParseState() {
	f.xref = make(map[int]xrefEntry)
	f.gens = make(map[int]int)
	f.objects = make(map[int]Object)
	f.loaded = make(map[int]bool)
	f.loading = make(map[int]bool)
	f.trailer = make(Dict)
	f.maxObj = 0
	f.crypt = nil
	f.encryptRef = nil
	f.encryptDict = nil
	f.encrypted = false
	f.encryptOptions = nil
	f.repaired = false
}

func (f *File) checkRepairEncryptionRequirement() error {
	obj, ok := f.trailer.Get("Encrypt")
	if !ok || IsNull(obj) {
		return nil
	}
	if len(f.firstFileID()) == 0 {
		return ErrRepairEncrypted
	}
	return nil
}

func (f *File) verifyRepairable() error {
	if err := f.MaterializeAll(); err != nil {
		return err
	}
	catalog, err := f.Catalog()
	if err != nil {
		return err
	}
	if pagesObj, ok := catalog.Get("Pages"); !ok || IsNull(pagesObj) {
		return errors.New("catalog has no Pages")
	}
	count, err := f.pageTreeLeafCount()
	if err != nil {
		return err
	}
	if count == 0 {
		return errors.New("page tree has no pages")
	}
	return nil
}

func (f *File) pageTreeLeafCount() (int, error) {
	catalog, err := f.Catalog()
	if err != nil {
		return 0, err
	}
	pagesObj, ok := catalog.Get("Pages")
	if !ok {
		return 0, errors.New("catalog is missing Pages")
	}
	visited := make(map[int]bool)
	var walk func(obj Object, depth int) (int, error)
	walk = func(obj Object, depth int) (int, error) {
		if depth > maxRepairPageTreeDepth {
			return 0, errors.New("page tree is too deep")
		}
		if ref, ok := obj.(Ref); ok {
			if visited[ref.Num] {
				return 0, errors.New("cycle in page tree")
			}
			visited[ref.Num] = true
		}
		resolved, err := f.Resolve(obj)
		if err != nil {
			return 0, err
		}
		if IsNull(resolved) {
			return 0, errors.New("page tree object is missing")
		}
		dict, ok := resolved.(Dict)
		if !ok {
			return 0, errors.New("page tree node is not a dictionary")
		}
		nodeType, _ := dict.NameValue("Type")
		kidsObj, hasKids := dict.Get("Kids")
		isPages := nodeType == "Pages" || (nodeType == "" && hasKids)
		if !isPages {
			return 1, nil
		}
		resolvedKids, err := f.Resolve(kidsObj)
		if err != nil {
			return 0, err
		}
		kids, ok := resolvedKids.(Array)
		if !ok {
			return 0, errors.New("page tree Kids is not an array")
		}
		total := 0
		for _, kid := range kids {
			count, err := walk(kid, depth+1)
			if err != nil {
				return 0, err
			}
			total += count
		}
		return total, nil
	}
	return walk(pagesObj, 0)
}

func (f *File) finishRepair() error {
	catalog, err := f.Catalog()
	if err != nil {
		return fmt.Errorf("%w: repaired catalog: %v", ErrRepairNoPages, err)
	}
	pagesObj, ok := catalog.Get("Pages")
	if !ok || IsNull(pagesObj) {
		return fmt.Errorf("%w: catalog has no Pages", ErrRepairNoPages)
	}
	visited := make(map[int]bool)
	stats := &repairTreeStats{}
	cleaned, count, keep, err := f.sanitizePageNode(pagesObj, visited, 0, stats)
	if err != nil {
		return err
	}
	if !keep || count == 0 {
		return fmt.Errorf("%w: no recoverable pages", ErrRepairNoPages)
	}
	if _, isRef := pagesObj.(Ref); !isRef {
		if cleanedDict, ok := cleaned.(Dict); ok {
			catalog["Pages"] = cleanedDict
			if rootRef, ok := f.trailer["Root"].(Ref); ok {
				f.SetObject(rootRef.Num, catalog)
			}
		}
	}
	f.repairReport.PagesRecovered = stats.pages
	if stats.dropped > 0 {
		f.addRepairWarning(RepairWarningPageTree, fmt.Sprintf("dropped %d broken page tree reference(s)", stats.dropped))
	}
	if stats.capped {
		f.addRepairWarning(RepairWarningScanLimit, fmt.Sprintf("page count capped at %d during repair", maxRepairPages))
	}
	return nil
}

type repairTreeStats struct {
	pages   int
	dropped int
	capped  bool
}

func (f *File) sanitizePageNode(obj Object, visited map[int]bool, depth int, stats *repairTreeStats) (Object, int, bool, error) {
	if depth > maxRepairPageTreeDepth {
		stats.dropped++
		return nil, 0, false, nil
	}
	var ref Ref
	hasRef := false
	if r, ok := obj.(Ref); ok {
		hasRef = true
		ref = r
		if ref.Num <= 0 || visited[ref.Num] {
			stats.dropped++
			return nil, 0, false, nil
		}
		visited[ref.Num] = true
		resolved, err := f.GetObject(ref.Num)
		if err != nil || IsNull(resolved) {
			stats.dropped++
			return nil, 0, false, nil
		}
		obj = resolved
	}
	dict, ok := obj.(Dict)
	if !ok {
		stats.dropped++
		return nil, 0, false, nil
	}
	nodeType, _ := dict.NameValue("Type")
	kidsObj, hasKids := dict.Get("Kids")
	isPages := nodeType == "Pages" || (nodeType == "" && hasKids)
	if !isPages {
		changed := false
		if contentsObj, ok := dict.Get("Contents"); ok {
			resolved, err := f.Resolve(contentsObj)
			if err != nil || IsNull(resolved) {
				delete(dict, "Contents")
				changed = true
			} else if arr, ok := resolved.(Array); ok {
				kept := make(Array, 0, len(arr))
				arrChanged := false
				for _, item := range arr {
					resolvedItem, err := f.Resolve(item)
					if err != nil || IsNull(resolvedItem) {
						arrChanged = true
						continue
					}
					kept = append(kept, item)
				}
				if arrChanged {
					changed = true
					if len(kept) == 0 {
						delete(dict, "Contents")
					} else {
						dict["Contents"] = kept
					}
				}
			}
		}
		if stats.pages >= maxRepairPages {
			stats.capped = true
			return nil, 0, false, nil
		}
		if changed && hasRef {
			f.SetObject(ref.Num, dict)
		}
		stats.pages++
		if hasRef {
			return ref, 1, true, nil
		}
		return dict, 1, true, nil
	}
	if !hasKids {
		stats.dropped++
		return nil, 0, false, nil
	}
	resolvedKids, err := f.Resolve(kidsObj)
	if err != nil {
		stats.dropped++
		return nil, 0, false, nil
	}
	kids, ok := resolvedKids.(Array)
	if !ok {
		stats.dropped++
		return nil, 0, false, nil
	}
	newKids := make(Array, 0, len(kids))
	total := 0
	for _, kid := range kids {
		cleanedKid, count, keep, err := f.sanitizePageNode(kid, visited, depth+1, stats)
		if err != nil {
			return nil, 0, false, err
		}
		if !keep || count == 0 || cleanedKid == nil {
			continue
		}
		newKids = append(newKids, cleanedKid)
		total += count
	}
	if total == 0 || len(newKids) == 0 {
		stats.dropped++
		return nil, 0, false, nil
	}
	dict["Kids"] = newKids
	dict["Count"] = Int(total)
	if hasRef {
		f.SetObject(ref.Num, dict)
		return ref, total, true, nil
	}
	return dict, total, true, nil
}

func (f *File) repair() error {
	f.resetParseState()
	f.repaired = true
	f.repairReport.Repaired = true
	f.repairReport.ObjectsRecovered = 0
	f.repairReport.ObjectsSkipped = 0
	f.repairReport.CompressedObjects = 0
	f.repairReport.PagesRecovered = 0
	scanData := f.data
	if len(scanData) > maxRepairScanSize {
		scanData = scanData[:maxRepairScanSize]
		f.addRepairWarning(RepairWarningScanLimit, fmt.Sprintf("repair scan limited to %d bytes", maxRepairScanSize))
	}
	xref := make(map[int]xrefEntry)
	objects := make(map[int]Object)
	offsets := make(map[int]int)
	maxObj := 0
	skipped := 0
	limitHit := false
	pos := 0
	for pos+3 < len(scanData) {
		idx := bytes.Index(scanData[pos:], []byte("obj"))
		if idx < 0 {
			break
		}
		objIdx := pos + idx
		pos = objIdx + 3
		if objIdx > 0 && !isWhitespace(scanData[objIdx-1]) && !isDelimiter(scanData[objIdx-1]) {
			continue
		}
		if objIdx+3 < len(scanData) && !isWhitespace(scanData[objIdx+3]) && !isDelimiter(scanData[objIdx+3]) {
			continue
		}
		j := objIdx - 1
		for j >= 0 && isWhitespace(scanData[j]) {
			j--
		}
		genEnd := j + 1
		for j >= 0 && isDigit(scanData[j]) {
			j--
		}
		if j == genEnd-1 {
			continue
		}
		genStart := j + 1
		for j >= 0 && isWhitespace(scanData[j]) {
			j--
		}
		numEnd := j + 1
		for j >= 0 && isDigit(scanData[j]) {
			j--
		}
		if j == numEnd-1 {
			continue
		}
		numStart := j + 1
		if numStart > 0 && !isWhitespace(scanData[numStart-1]) && !isDelimiter(scanData[numStart-1]) {
			continue
		}
		num, err1 := strconv.Atoi(string(scanData[numStart:numEnd]))
		gen, err2 := strconv.Atoi(string(scanData[genStart:genEnd]))
		if err1 != nil || err2 != nil || num <= 0 || num > maxRepairObjectNumber {
			continue
		}
		if _, exists := xref[num]; !exists && len(xref) >= maxRepairObjects {
			limitHit = true
			break
		}
		p := newParser(scanData, numStart)
		parsedNum, parsedGen, obj, err := p.parseIndirect()
		if err != nil || parsedNum != num || parsedGen != gen {
			skipped++
			continue
		}
		xref[num] = xrefEntry{kind: entryInUse, offset: int64(numStart), gen: parsedGen}
		objects[num] = obj
		offsets[num] = numStart
		if num > maxObj {
			maxObj = num
		}
		if p.streamRepaired {
			f.noteStreamLengthFix(num)
		}
		if p.pos > pos {
			pos = p.pos
		}
	}
	if limitHit {
		f.addRepairWarning(RepairWarningScanLimit, "object limit reached during repair scan")
	}
	if len(xref) == 0 {
		return fmt.Errorf("%w: repair found no objects", ErrRepairNoPages)
	}

	plainNums := make([]int, 0, len(objects))
	for num := range objects {
		plainNums = append(plainNums, num)
	}
	sort.Ints(plainNums)
	compressed := 0
	for _, stmNum := range plainNums {
		stream, ok := objects[stmNum].(*Stream)
		if !ok {
			continue
		}
		if typ, _ := stream.Dict.NameValue("Type"); typ != "ObjStm" {
			continue
		}
		added, skippedItems := f.expandRepairObjectStream(stmNum, stream, objects, xref, &maxObj)
		compressed += added
		skipped += skippedItems
		if len(xref) >= maxRepairObjects {
			f.addRepairWarning(RepairWarningScanLimit, "object limit reached while expanding object streams")
			break
		}
	}
	f.repairReport.CompressedObjects = compressed
	f.repairReport.ObjectsSkipped = skipped
	f.repairReport.ObjectsRecovered = len(xref)
	if skipped > 0 {
		f.addRepairWarning(RepairWarningSkippedObjects, fmt.Sprintf("skipped %d malformed object candidate(s)", skipped))
	}

	trailer := Dict{}
	trailerRootProvided := false
	searchEnd := len(scanData)
	for attempt := 0; attempt < maxRepairTrailerTries && searchEnd > 0; attempt++ {
		idx := bytes.LastIndex(scanData[:searchEnd], []byte("trailer"))
		if idx < 0 {
			break
		}
		searchEnd = idx
		p := newParser(scanData, idx+len("trailer"))
		if obj, err := p.parseObject(); err == nil {
			if dict, ok := obj.(Dict); ok {
				trailer = dict.Clone()
				if _, ok := trailer["Root"]; ok {
					trailerRootProvided = true
				}
				break
			}
		}
	}
	// Merge document-level keys from recovered xref streams, newest offset
	// first, without overriding a parsed trailer.
	streamNums := make([]int, 0)
	for _, num := range plainNums {
		if stream, ok := objects[num].(*Stream); ok {
			if typ, _ := stream.Dict.NameValue("Type"); typ == "XRef" {
				streamNums = append(streamNums, num)
			}
		}
	}
	sort.SliceStable(streamNums, func(i, j int) bool {
		if offsets[streamNums[i]] != offsets[streamNums[j]] {
			return offsets[streamNums[i]] > offsets[streamNums[j]]
		}
		return streamNums[i] > streamNums[j]
	})
	for _, num := range streamNums {
		stream := objects[num].(*Stream)
		for _, key := range []string{"Root", "Info", "Encrypt", "ID"} {
			if _, exists := trailer[key]; exists {
				continue
			}
			if value, ok := stream.Dict.Get(key); ok {
				trailer[key] = Clone(value)
				if key == "Root" {
					trailerRootProvided = true
				}
			}
		}
	}
	if _, ok := trailer["Encrypt"]; !ok {
		for _, num := range plainNums {
			dict, ok := objects[num].(Dict)
			if !ok {
				continue
			}
			filter, _ := dict.NameValue("Filter")
			if filter != "Standard" {
				continue
			}
			if _, hasO := dict.Get("O"); !hasO {
				continue
			}
			if _, hasU := dict.Get("U"); !hasU {
				continue
			}
			trailer["Encrypt"] = Ref{Num: num}
			break
		}
	}
	rootFound := false
	if rootObj, ok := trailer.Get("Root"); ok {
		if ref, ok := rootObj.(Ref); ok {
			if resolved := tempResolve(ref, objects); resolved != nil {
				if dict, ok := resolved.(Dict); ok {
					if typ, _ := dict.NameValue("Type"); typ == "Catalog" || typ == "" {
						rootFound = true
					}
				}
			}
		} else if dict, ok := rootObj.(Dict); ok {
			if typ, _ := dict.NameValue("Type"); typ == "Catalog" || typ == "" {
				rootFound = true
			}
		}
	}
	if !rootFound {
		bestNum := 0
		bestScore := -1
		bestOffset := -1
		for num, obj := range objects {
			dict, ok := obj.(Dict)
			if !ok {
				continue
			}
			typ, _ := dict.NameValue("Type")
			if typ != "Catalog" && typ != "" {
				continue
			}
			if typ == "" {
				if _, hasPages := dict.Get("Pages"); !hasPages {
					continue
				}
			}
			pagesObj, ok := dict.Get("Pages")
			score := 0
			if ok {
				if count, valid := tempPageTreeCount(pagesObj, objects); valid {
					score = 1
					if count > 0 {
						score = 2
					}
				}
			}
			off := offsets[num]
			if score > bestScore || (score == bestScore && (off > bestOffset || (off == bestOffset && num > bestNum))) {
				bestScore = score
				bestOffset = off
				bestNum = num
			}
		}
		if bestNum > 0 {
			trailer["Root"] = Ref{Num: bestNum}
			rootFound = true
			if !trailerRootProvided {
				f.addRepairWarning(RepairWarningTrailer, "trailer Root reconstructed from scanned catalog object")
			}
		}
	}
	if !rootFound {
		return fmt.Errorf("%w: repair could not find a catalog", ErrRepairNoPages)
	}
	trailer["Size"] = Int(maxObj + 1)
	f.xref = xref
	f.maxObj = maxObj
	f.trailer = trailer
	f.gens = make(map[int]int)
	return nil
}

func tempResolve(obj Object, objects map[int]Object) Object {
	for depth := 0; depth < 8; depth++ {
		ref, ok := obj.(Ref)
		if !ok {
			return obj
		}
		if ref.Num <= 0 {
			return Null{}
		}
		value, ok := objects[ref.Num]
		if !ok {
			return nil
		}
		obj = value
	}
	return Null{}
}

func tempDictInt(dict Dict, key string, objects map[int]Object) (int, bool) {
	value, ok := dict.Get(key)
	if !ok {
		return 0, false
	}
	resolved := tempResolve(value, objects)
	integer, ok := IsInteger(resolved)
	if !ok {
		return 0, false
	}
	return int(integer), true
}

func tempPageTreeCount(root Object, objects map[int]Object) (int, bool) {
	visited := make(map[int]bool)
	var walk func(obj Object, depth int) (int, bool)
	walk = func(obj Object, depth int) (int, bool) {
		if depth > maxRepairPageTreeDepth {
			return 0, false
		}
		if ref, ok := obj.(Ref); ok {
			if visited[ref.Num] {
				return 0, false
			}
			visited[ref.Num] = true
		}
		resolved := tempResolve(obj, objects)
		if resolved == nil {
			return 0, false
		}
		dict, ok := resolved.(Dict)
		if !ok {
			return 0, false
		}
		nodeType, _ := dict.NameValue("Type")
		kidsObj, hasKids := dict.Get("Kids")
		isPages := nodeType == "Pages" || (nodeType == "" && hasKids)
		if !isPages {
			return 1, true
		}
		resolvedKids := tempResolve(kidsObj, objects)
		kids, ok := resolvedKids.(Array)
		if !ok {
			return 0, false
		}
		total := 0
		for _, kid := range kids {
			count, ok := walk(kid, depth+1)
			if !ok {
				continue
			}
			total += count
			if total > maxRepairPages {
				return maxRepairPages, true
			}
		}
		return total, true
	}
	return walk(root, 0)
}

func (f *File) decodeTempStream(stream *Stream, objects map[int]Object) ([]byte, error) {
	filterRaw, ok := stream.Dict.Get("Filter")
	if !ok {
		filterRaw, _ = stream.Dict.Get("F")
	}
	var filters []string
	if filterRaw != nil {
		switch value := tempResolve(filterRaw, objects).(type) {
		case Name:
			filters = []string{string(value)}
		case Array:
			for _, item := range value {
				name, ok := tempResolve(item, objects).(Name)
				if !ok {
					return nil, errors.New("filter entry is not a name")
				}
				filters = append(filters, string(name))
			}
		case Null, nil:
		default:
			return nil, errors.New("invalid Filter entry")
		}
	}
	var parms []Dict
	parmsRaw, ok := stream.Dict.Get("DecodeParms")
	if !ok {
		parmsRaw, _ = stream.Dict.Get("DP")
	}
	if parmsRaw != nil {
		switch value := tempResolve(parmsRaw, objects).(type) {
		case Dict:
			parms = []Dict{value}
		case Array:
			for _, item := range value {
				if dict, ok := tempResolve(item, objects).(Dict); ok {
					parms = append(parms, dict)
				} else {
					parms = append(parms, nil)
				}
			}
		}
	}
	return DecodeFiltersLimit(stream.Data, filters, parms, maxRepairObjStmDecoded)
}

func (f *File) expandRepairObjectStream(stmNum int, stream *Stream, objects map[int]Object, xref map[int]xrefEntry, maxObj *int) (int, int) {
	data, err := f.decodeTempStream(stream, objects)
	if err != nil {
		return 0, 0
	}
	n, okN := tempDictInt(stream.Dict, "N", objects)
	first, okFirst := tempDictInt(stream.Dict, "First", objects)
	if !okN || !okFirst || n <= 0 || n > maxRepairObjectStreamN || first < 0 || first > len(data) {
		return 0, 0
	}
	header := newParser(data, 0)
	type item struct {
		num    int
		offset int
	}
	items := make([]item, n)
	for i := 0; i < n; i++ {
		num, ok := header.parseIntToken()
		if !ok {
			return 0, 0
		}
		header.skipSpace()
		offset, ok := header.parseIntToken()
		if !ok {
			return 0, 0
		}
		header.skipSpace()
		items[i] = item{num: num, offset: offset}
	}
	added := 0
	skipped := 0
	for index, it := range items {
		if it.num <= 0 || it.num > maxRepairObjectNumber {
			skipped++
			continue
		}
		if _, exists := xref[it.num]; exists {
			continue
		}
		if len(xref) >= maxRepairObjects {
			break
		}
		start := first + it.offset
		if start < 0 || start > len(data) {
			skipped++
			continue
		}
		itemParser := newParser(data, start)
		value, err := itemParser.parseObject()
		if err != nil {
			skipped++
			continue
		}
		objects[it.num] = value
		xref[it.num] = xrefEntry{kind: entryCompressed, objStm: stmNum, index: index}
		if it.num > *maxObj {
			*maxObj = it.num
		}
		added++
	}
	return added, skipped
}
