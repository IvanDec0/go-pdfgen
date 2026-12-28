package pdfcore

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// OpenOptions configures reading a PDF.
type OpenOptions struct {
	Password string
	// Repair enables a linear object scan when the cross-reference data is
	// missing or corrupt.
	Repair bool
}

type entryKind int

const (
	entryFree entryKind = iota
	entryInUse
	entryCompressed
)

type xrefEntry struct {
	kind   entryKind
	offset int64
	gen    int
	objStm int
	index  int
}

// File is a parsed PDF document. Objects are loaded lazily from the original
// bytes and cached; modifications are kept in memory until Bytes is called.
type File struct {
	data    []byte
	version string
	xref    map[int]xrefEntry
	trailer Dict
	gens    map[int]int

	objects map[int]Object
	loaded  map[int]bool
	loading map[int]bool

	maxObj int

	crypt          *cryptHandler
	encryptRef     *Ref
	encryptDict    Dict
	encrypted      bool
	encryptOptions *EncryptOptions

	repaired bool
}

// Version returns the PDF header version (for example "1.7").
func (f *File) Version() string { return f.version }

// Trailer returns the document trailer dictionary.
func (f *File) Trailer() Dict { return f.trailer }

// Encrypted reports whether the document has an /Encrypt dictionary.
func (f *File) Encrypted() bool { return f.encrypted }

// EncryptDict returns the /Encrypt dictionary when present.
func (f *File) EncryptDict() Dict { return f.encryptDict }

// EncryptRef returns the object number of the /Encrypt dictionary when present.
func (f *File) EncryptRef() (Ref, bool) {
	if f.encryptRef == nil {
		return Ref{}, false
	}
	return *f.encryptRef, true
}

// Permissions returns the decoded permission flags for an encrypted document.
// For unencrypted documents every permission is reported as allowed.
func (f *File) Permissions() Permissions {
	if !f.encrypted || f.encryptDict == nil {
		return DefaultPermissions()
	}
	value, _ := f.encryptDict.IntValue("P")
	return PermissionsFromValue(int32(value))
}

// Open parses a PDF document from memory.
func Open(data []byte, opts OpenOptions) (*File, error) {
	if len(data) == 0 {
		return nil, errors.New("pdfcore: empty input")
	}
	f := &File{
		data:    data,
		xref:    make(map[int]xrefEntry),
		gens:    make(map[int]int),
		objects: make(map[int]Object),
		loaded:  make(map[int]bool),
		loading: make(map[int]bool),
		trailer: make(Dict),
	}
	version, err := readHeaderVersion(data)
	if err != nil {
		return nil, err
	}
	f.version = version

	start, err := findStartXref(data)
	if err != nil {
		if !opts.Repair {
			return nil, err
		}
		if rerr := f.repair(); rerr != nil {
			return nil, rerr
		}
	} else if err := f.loadXrefChain(start); err != nil {
		if !opts.Repair {
			return nil, err
		}
		f.xref = make(map[int]xrefEntry)
		f.trailer = make(Dict)
		if rerr := f.repair(); rerr != nil {
			return nil, rerr
		}
	}
	if _, ok := f.trailer["Root"]; !ok {
		if !opts.Repair {
			return nil, errors.New("pdfcore: trailer is missing Root")
		}
		if rerr := f.repair(); rerr != nil {
			return nil, rerr
		}
	}
	if err := f.initEncryption(opts.Password); err != nil {
		return nil, err
	}
	return f, nil
}

// NewFile creates an empty PDF 1.7 document with a catalog and an empty page
// tree.
func NewFile() *File {
	f := &File{
		version: "1.7",
		xref:    make(map[int]xrefEntry),
		gens:    make(map[int]int),
		objects: make(map[int]Object),
		loaded:  make(map[int]bool),
		loading: make(map[int]bool),
		trailer: make(Dict),
	}
	catalogRef := Ref{Num: 1}
	pagesRef := Ref{Num: 2}
	f.objects[1] = Dict{"Type": Name("Catalog"), "Pages": pagesRef}
	f.objects[2] = Dict{"Type": Name("Pages"), "Kids": Array{}, "Count": Int(0)}
	f.loaded[1], f.loaded[2] = true, true
	f.xref[1] = xrefEntry{kind: entryInUse}
	f.xref[2] = xrefEntry{kind: entryInUse}
	f.maxObj = 2
	f.trailer = Dict{"Root": catalogRef, "Size": Int(3)}
	return f
}

func readHeaderVersion(data []byte) (string, error) {
	limit := len(data)
	if limit > 1024 {
		limit = 1024
	}
	idx := bytes.Index(data[:limit], []byte("%PDF-"))
	if idx < 0 {
		return "", errors.New("pdfcore: missing PDF header")
	}
	rest := data[idx+5:]
	end := 0
	for end < len(rest) && end < 8 {
		c := rest[end]
		if (c >= '0' && c <= '9') || c == '.' {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return "", errors.New("pdfcore: invalid PDF header version")
	}
	return string(rest[:end]), nil
}

func findStartXref(data []byte) (int, error) {
	searchStart := len(data) - 4096
	if searchStart < 0 {
		searchStart = 0
	}
	idx := bytes.LastIndex(data[searchStart:], []byte("startxref"))
	if idx < 0 {
		return 0, errors.New("pdfcore: missing startxref")
	}
	p := newParser(data, searchStart+idx+len("startxref"))
	p.skipSpace()
	offset, ok := p.parseIntToken()
	if !ok || offset < 0 || offset >= len(data) {
		return 0, errors.New("pdfcore: invalid startxref offset")
	}
	return offset, nil
}

func (f *File) loadXrefChain(start int) error {
	offset := start
	seen := make(map[int]bool)
	newest := true
	for offset >= 0 && offset < len(f.data) {
		if seen[offset] {
			return errors.New("pdfcore: circular xref chain")
		}
		seen[offset] = true
		entries, trailer, err := f.parseXrefSection(offset)
		if err != nil {
			return err
		}
		for num, entry := range entries {
			if _, exists := f.xref[num]; !exists {
				f.xref[num] = entry
				if num > f.maxObj {
					f.maxObj = num
				}
			}
		}
		// Hybrid-reference files carry an additional xref stream.
		if xrefStm, ok := trailer.IntValue("XRefStm"); ok && xrefStm >= 0 && int(xrefStm) < len(f.data) && !seen[int(xrefStm)] {
			seen[int(xrefStm)] = true
			if stmEntries, _, serr := f.parseXrefSection(int(xrefStm)); serr == nil {
				for num, entry := range stmEntries {
					if _, exists := f.xref[num]; !exists {
						f.xref[num] = entry
						if num > f.maxObj {
							f.maxObj = num
						}
					}
				}
			}
		}
		if newest {
			f.trailer = trailer.Clone()
			newest = false
		} else {
			for key, value := range trailer {
				if _, exists := f.trailer[key]; !exists {
					f.trailer[key] = value
				}
			}
		}
		prev, ok := trailer.IntValue("Prev")
		if !ok {
			break
		}
		offset = int(prev)
	}
	if size, ok := f.trailer.IntValue("Size"); ok && int(size)-1 > f.maxObj {
		f.maxObj = int(size) - 1
	}
	return nil
}

func (f *File) parseXrefSection(offset int) (map[int]xrefEntry, Dict, error) {
	if offset < 0 || offset >= len(f.data) {
		return nil, nil, fmt.Errorf("pdfcore: xref offset %d out of range", offset)
	}
	p := newParser(f.data, offset)
	p.skipSpace()
	if p.peekKeyword("xref") {
		return f.parseClassicXref(p)
	}
	return f.parseXrefStream(offset)
}

func (f *File) parseClassicXref(p *parser) (map[int]xrefEntry, Dict, error) {
	if !p.consumeKeyword("xref") {
		return nil, nil, errors.New("pdfcore: expected xref keyword")
	}
	entries := make(map[int]xrefEntry)
	for {
		p.skipSpace()
		if p.eof() {
			return nil, nil, errors.New("pdfcore: unterminated xref table")
		}
		if p.consumeKeyword("trailer") {
			obj, err := p.parseObject()
			if err != nil {
				return nil, nil, err
			}
			trailer, ok := obj.(Dict)
			if !ok {
				return nil, nil, errors.New("pdfcore: trailer is not a dictionary")
			}
			return entries, trailer, nil
		}
		start, ok := p.parseIntToken()
		if !ok {
			return nil, nil, fmt.Errorf("pdfcore: invalid xref subsection at %d", p.pos)
		}
		p.skipSpace()
		count, ok := p.parseIntToken()
		if !ok || count < 0 {
			return nil, nil, fmt.Errorf("pdfcore: invalid xref subsection count at %d", p.pos)
		}
		for i := 0; i < count; i++ {
			p.skipSpace()
			offsetValue, ok := p.parseIntToken()
			if !ok {
				return nil, nil, fmt.Errorf("pdfcore: invalid xref entry at %d", p.pos)
			}
			p.skipSpace()
			genValue, ok := p.parseIntToken()
			if !ok {
				return nil, nil, fmt.Errorf("pdfcore: invalid xref generation at %d", p.pos)
			}
			p.skipSpace()
			if p.eof() {
				return nil, nil, ErrTruncated
			}
			status := p.data[p.pos]
			p.pos++
			num := int(start) + i
			switch status {
			case 'n':
				entries[num] = xrefEntry{kind: entryInUse, offset: int64(offsetValue), gen: int(genValue)}
			case 'f':
				entries[num] = xrefEntry{kind: entryFree, gen: int(genValue)}
			default:
				return nil, nil, fmt.Errorf("pdfcore: invalid xref status %q", status)
			}
		}
	}
}

func (f *File) parseXrefStream(offset int) (map[int]xrefEntry, Dict, error) {
	p := newParser(f.data, offset)
	num, _, obj, err := p.parseIndirect()
	if err != nil {
		return nil, nil, fmt.Errorf("pdfcore: xref stream: %w", err)
	}
	_ = num
	stream, ok := obj.(*Stream)
	if !ok {
		return nil, nil, errors.New("pdfcore: xref object is not a stream")
	}
	data, err := f.decodeStreamDirect(stream)
	if err != nil {
		return nil, nil, err
	}
	wArray, ok := stream.Dict.ArrayValue("W")
	if !ok || len(wArray) != 3 {
		return nil, nil, errors.New("pdfcore: xref stream missing valid W array")
	}
	w := [3]int{}
	for i := 0; i < 3; i++ {
		value, ok := IsInteger(wArray[i])
		if !ok || value < 0 {
			return nil, nil, errors.New("pdfcore: invalid xref stream W entry")
		}
		w[i] = int(value)
	}
	if w[0]+w[1]+w[2] == 0 {
		return nil, nil, errors.New("pdfcore: empty xref stream row width")
	}
	size, _ := stream.Dict.IntValue("Size")
	var index []int
	if arr, ok := stream.Dict.ArrayValue("Index"); ok {
		for _, item := range arr {
			value, ok := IsInteger(item)
			if !ok {
				return nil, nil, errors.New("pdfcore: invalid xref stream Index")
			}
			index = append(index, int(value))
		}
	}
	if len(index) == 0 {
		index = []int{0, int(size)}
	}
	if len(index)%2 != 0 {
		return nil, nil, errors.New("pdfcore: xref stream Index has odd length")
	}
	entries := make(map[int]xrefEntry)
	rowWidth := w[0] + w[1] + w[2]
	pos := 0
	for i := 0; i < len(index); i += 2 {
		start := index[i]
		count := index[i+1]
		for j := 0; j < count; j++ {
			if pos+rowWidth > len(data) {
				break
			}
			row := data[pos : pos+rowWidth]
			pos += rowWidth
			field := func(width int) int {
				value := 0
				for k := 0; k < width; k++ {
					value = value<<8 | int(row[k])
				}
				row = row[width:]
				return value
			}
			kind := 1
			if w[0] > 0 {
				kind = field(w[0])
			}
			f1 := field(w[1])
			f2 := field(w[2])
			num := start + j
			switch kind {
			case 0:
				entries[num] = xrefEntry{kind: entryFree, gen: f2}
			case 1:
				entries[num] = xrefEntry{kind: entryInUse, offset: int64(f1), gen: f2}
			case 2:
				entries[num] = xrefEntry{kind: entryCompressed, objStm: f1, index: f2}
			default:
				entries[num] = xrefEntry{kind: entryFree, gen: f2}
			}
		}
	}
	return entries, stream.Dict, nil
}

func (f *File) decodeStreamDirect(stream *Stream) ([]byte, error) {
	filters, parms, err := f.streamFilterSpec(stream.Dict)
	if err != nil {
		return nil, err
	}
	return DecodeFilters(stream.Data, filters, parms)
}

func (f *File) streamFilterSpec(dict Dict) ([]string, []Dict, error) {
	filterObj, _ := dict.Get("Filter")
	if filterObj == nil {
		if alias, ok := dict.Get("F"); ok {
			filterObj = alias
		}
	}
	if filterObj == nil {
		return nil, nil, nil
	}
	filterObj, err := f.resolveValue(filterObj)
	if err != nil {
		return nil, nil, err
	}
	var filters []string
	switch value := filterObj.(type) {
	case Name:
		filters = []string{string(value)}
	case Array:
		for _, item := range value {
			item, err := f.resolveValue(item)
			if err != nil {
				return nil, nil, err
			}
			name, ok := item.(Name)
			if !ok {
				return nil, nil, errors.New("pdfcore: filter entry is not a name")
			}
			filters = append(filters, string(name))
		}
	case Null:
		return nil, nil, nil
	default:
		return nil, nil, errors.New("pdfcore: invalid Filter entry")
	}
	parmsObj, _ := dict.Get("DecodeParms")
	if parmsObj == nil {
		parmsObj, _ = dict.Get("DP")
	}
	var parms []Dict
	if parmsObj != nil {
		parmsObj, err = f.resolveValue(parmsObj)
		if err != nil {
			return nil, nil, err
		}
		switch value := parmsObj.(type) {
		case Dict:
			parms = []Dict{value}
		case Array:
			for _, item := range value {
				item, err := f.resolveValue(item)
				if err != nil {
					return nil, nil, err
				}
				if d, ok := item.(Dict); ok {
					parms = append(parms, d)
				} else {
					parms = append(parms, nil)
				}
			}
		}
	}
	return filters, parms, nil
}

func (f *File) initEncryption(password string) error {
	encObj, ok := f.trailer.Get("Encrypt")
	if !ok {
		return nil
	}
	var ref *Ref
	switch value := encObj.(type) {
	case Ref:
		copyRef := value
		ref = &copyRef
	case Dict:
		// Direct dictionary is legal in some writers.
	default:
		return errors.New("pdfcore: invalid Encrypt entry")
	}
	var dict Dict
	if ref != nil {
		obj, err := f.getObjectRaw(ref.Num)
		if err != nil {
			return err
		}
		d, ok := obj.(Dict)
		if !ok {
			return errors.New("pdfcore: Encrypt object is not a dictionary")
		}
		dict = d
	} else {
		dict = encObj.(Dict)
	}
	fileID := f.firstFileID()
	handler, err := newDecryptHandler(dict, fileID, password)
	if err != nil {
		return err
	}
	f.crypt = handler
	f.encryptRef = ref
	f.encryptDict = dict
	f.encrypted = true
	// Re-read the encrypt object without decryption is unnecessary; cache it.
	if ref != nil {
		f.objects[ref.Num] = dict
		f.loaded[ref.Num] = true
	}
	return nil
}

func (f *File) firstFileID() []byte {
	idObj, ok := f.trailer.Get("ID")
	if !ok {
		return nil
	}
	arr, ok := idObj.(Array)
	if !ok || len(arr) == 0 {
		return nil
	}
	if s, ok := arr[0].(String); ok {
		return s.Value
	}
	return nil
}

func (f *File) getObjectRaw(num int) (Object, error) {
	entry, ok := f.xref[num]
	if !ok || entry.kind == entryFree {
		return Null{}, nil
	}
	if entry.kind == entryCompressed {
		return f.loadCompressed(num, entry)
	}
	p := newParser(f.data, int(entry.offset))
	parsedNum, _, obj, err := p.parseIndirect()
	if err != nil {
		return nil, fmt.Errorf("pdfcore: object %d: %w", num, err)
	}
	if parsedNum != num {
		// Tolerate a mismatched object number: use the xref target.
	}
	return obj, nil
}

// GetObject loads and caches an indirect object, decrypting it when needed.
func (f *File) GetObject(num int) (Object, error) {
	if f.loaded[num] {
		return f.objects[num], nil
	}
	if f.loading[num] {
		return nil, fmt.Errorf("pdfcore: circular object reference %d", num)
	}
	f.loading[num] = true
	defer delete(f.loading, num)

	entry, ok := f.xref[num]
	if !ok || entry.kind == entryFree {
		f.objects[num] = Null{}
		f.loaded[num] = true
		return Null{}, nil
	}
	if entry.kind == entryCompressed {
		if err := f.loadObjectStream(entry.objStm); err != nil {
			return nil, err
		}
		if !f.loaded[num] {
			f.objects[num] = Null{}
			f.loaded[num] = true
		}
		return f.objects[num], nil
	}

	p := newParser(f.data, int(entry.offset))
	p.lengthLookup = func(ref Ref) (int, bool) {
		obj, err := f.GetObject(ref.Num)
		if err != nil {
			return 0, false
		}
		value, ok := IsInteger(obj)
		return int(value), ok && value >= 0
	}
	_, _, obj, err := p.parseIndirect()
	if err != nil {
		return nil, fmt.Errorf("pdfcore: object %d: %w", num, err)
	}
	if f.crypt != nil && !(f.encryptRef != nil && f.encryptRef.Num == num) && !f.isExcludedFromEncryption(obj) {
		obj = f.decryptObject(obj, num, entry.gen)
	}
	f.objects[num] = obj
	f.loaded[num] = true
	f.gens[num] = entry.gen
	return obj, nil
}

func (f *File) isExcludedFromEncryption(obj Object) bool {
	stream, ok := obj.(*Stream)
	if !ok {
		return false
	}
	streamType, _ := stream.Dict.NameValue("Type")
	if streamType == "XRef" {
		return true
	}
	if streamType == "Metadata" && f.crypt != nil && !f.crypt.encryptMetadata {
		return true
	}
	return false
}

func (f *File) decryptObject(obj Object, num, gen int) Object {
	switch v := obj.(type) {
	case String:
		return String{Value: f.crypt.decryptString(num, gen, v.Value), Hex: v.Hex}
	case Array:
		out := make(Array, len(v))
		for i, item := range v {
			out[i] = f.decryptObject(item, num, gen)
		}
		return out
	case Dict:
		out := make(Dict, len(v))
		for key, value := range v {
			out[key] = f.decryptObject(value, num, gen)
		}
		return out
	case *Stream:
		out := &Stream{Dict: make(Dict, len(v.Dict)), Data: f.crypt.decryptStream(num, gen, v.Data)}
		for key, value := range v.Dict {
			out.Dict[key] = f.decryptObject(value, num, gen)
		}
		return out
	default:
		return obj
	}
}

func (f *File) loadCompressed(num int, entry xrefEntry) (Object, error) {
	if err := f.loadObjectStream(entry.objStm); err != nil {
		return nil, err
	}
	if f.loaded[num] {
		return f.objects[num], nil
	}
	return Null{}, nil
}

func (f *File) loadObjectStream(objStm int) error {
	obj, err := f.GetObject(objStm)
	if err != nil {
		return err
	}
	stream, ok := obj.(*Stream)
	if !ok {
		return fmt.Errorf("pdfcore: object stream %d is not a stream", objStm)
	}
	if streamType, _ := stream.Dict.NameValue("Type"); streamType != "ObjStm" {
		return fmt.Errorf("pdfcore: object %d is not an object stream", objStm)
	}
	data, err := f.DecodeStream(stream)
	if err != nil {
		return err
	}
	n, _ := stream.Dict.IntValue("N")
	first, _ := stream.Dict.IntValue("First")
	header := newParser(data, 0)
	type item struct {
		num    int
		offset int
	}
	items := make([]item, 0, n)
	for i := 0; i < int(n); i++ {
		objNum, ok := header.parseIntToken()
		if !ok {
			return errors.New("pdfcore: corrupt object stream header")
		}
		header.skipSpace()
		offset, ok := header.parseIntToken()
		if !ok {
			return errors.New("pdfcore: corrupt object stream header")
		}
		header.skipSpace()
		items = append(items, item{num: objNum, offset: int(offset)})
	}
	for _, it := range items {
		if f.loaded[it.num] {
			continue
		}
		start := int(first) + it.offset
		if start < 0 || start > len(data) {
			return fmt.Errorf("pdfcore: object %d offset out of range in object stream", it.num)
		}
		itemParser := newParser(data, start)
		value, err := itemParser.parseObject()
		if err != nil {
			return fmt.Errorf("pdfcore: object %d in object stream: %w", it.num, err)
		}
		f.objects[it.num] = value
		f.loaded[it.num] = true
		f.xref[it.num] = xrefEntry{kind: entryCompressed, objStm: objStm}
	}
	return nil
}

// Resolve dereferences indirect references until a direct object is reached.
func (f *File) Resolve(obj Object) (Object, error) {
	return f.resolveDepth(obj, 0)
}

func (f *File) resolveValue(obj Object) (Object, error) { return f.Resolve(obj) }

func (f *File) resolveDepth(obj Object, depth int) (Object, error) {
	if depth > 32 {
		return nil, errors.New("pdfcore: reference chain too deep")
	}
	ref, ok := obj.(Ref)
	if !ok {
		return obj, nil
	}
	value, err := f.GetObject(ref.Num)
	if err != nil {
		return nil, err
	}
	if _, isRef := value.(Ref); isRef {
		return f.resolveDepth(value, depth+1)
	}
	return value, nil
}

// Catalog returns the document catalog dictionary.
func (f *File) Catalog() (Dict, error) {
	rootObj, ok := f.trailer.Get("Root")
	if !ok {
		return nil, errors.New("pdfcore: missing Root")
	}
	obj, err := f.Resolve(rootObj)
	if err != nil {
		return nil, err
	}
	dict, ok := obj.(Dict)
	if !ok {
		return nil, errors.New("pdfcore: catalog is not a dictionary")
	}
	return dict, nil
}

// Info returns the document information dictionary, or nil when absent.
func (f *File) Info() (Dict, error) {
	infoObj, ok := f.trailer.Get("Info")
	if !ok {
		return nil, nil
	}
	obj, err := f.Resolve(infoObj)
	if err != nil {
		return nil, err
	}
	dict, ok := obj.(Dict)
	if !ok {
		return nil, nil
	}
	return dict, nil
}

// DecodeStream decodes a stream's filter pipeline.
func (f *File) DecodeStream(stream *Stream) ([]byte, error) {
	filters, parms, err := f.streamFilterSpec(stream.Dict)
	if err != nil {
		return nil, err
	}
	return DecodeFilters(stream.Data, filters, parms)
}

// DecodeStreamLimit decodes a stream's filter pipeline and fails with
// ErrStreamLimit when the decoded bytes exceed limit. A limit <= 0 means
// unlimited.
func (f *File) DecodeStreamLimit(stream *Stream, limit int) ([]byte, error) {
	filters, parms, err := f.streamFilterSpec(stream.Dict)
	if err != nil {
		return nil, err
	}
	return DecodeFiltersLimit(stream.Data, filters, parms, limit)
}

// SetObject stores an object under num and marks it loaded.
func (f *File) SetObject(num int, obj Object) {
	f.objects[num] = obj
	f.loaded[num] = true
	if _, ok := f.xref[num]; !ok {
		f.xref[num] = xrefEntry{kind: entryInUse}
	}
	if num > f.maxObj {
		f.maxObj = num
	}
}

// AddObject appends a new indirect object and returns its reference.
func (f *File) AddObject(obj Object) Ref {
	f.maxObj++
	ref := Ref{Num: f.maxObj}
	f.SetObject(ref.Num, obj)
	return ref
}

// Reserve allocates an object number for later use.
func (f *File) Reserve() Ref {
	f.maxObj++
	ref := Ref{Num: f.maxObj}
	f.xref[ref.Num] = xrefEntry{kind: entryInUse}
	return ref
}

// DeleteObject removes an object from the document.
func (f *File) DeleteObject(num int) {
	delete(f.objects, num)
	delete(f.loaded, num)
	f.xref[num] = xrefEntry{kind: entryFree}
}

// MaterializeAll loads every in-use object from the original file.
func (f *File) MaterializeAll() error {
	nums := make([]int, 0, len(f.xref))
	for num, entry := range f.xref {
		if entry.kind != entryFree {
			nums = append(nums, num)
		}
	}
	sort.Ints(nums)
	for _, num := range nums {
		if _, err := f.GetObject(num); err != nil {
			return err
		}
	}
	return nil
}

// ObjectNumbers returns the sorted list of indirect object numbers.
func (f *File) ObjectNumbers() []int {
	seen := make(map[int]bool)
	for num := range f.objects {
		seen[num] = true
	}
	for num, entry := range f.xref {
		if entry.kind != entryFree {
			seen[num] = true
		}
	}
	out := make([]int, 0, len(seen))
	for num := range seen {
		out = append(out, num)
	}
	sort.Ints(out)
	return out
}

// repair performs a linear scan for indirect objects and reconstructs a usable
// cross-reference table and trailer. It is intentionally forgiving.
func (f *File) repair() error {
	if f.repaired {
		return errors.New("pdfcore: repair failed")
	}
	f.repaired = true
	f.xref = make(map[int]xrefEntry)
	objects := make(map[int]Object)
	gens := make(map[int]int)
	maxObj := 0
	// Scan for "N G obj" at token boundaries.
	for i := 0; i+3 < len(f.data); i++ {
		if f.data[i] != 'o' || f.data[i+1] != 'b' || f.data[i+2] != 'j' {
			continue
		}
		if i > 0 && !isWhitespace(f.data[i-1]) && !isDelimiter(f.data[i-1]) {
			continue
		}
		if i+3 < len(f.data) && !isWhitespace(f.data[i+3]) && !isDelimiter(f.data[i+3]) {
			continue
		}
		// Walk backwards to find "num gen".
		j := i - 1
		for j >= 0 && isWhitespace(f.data[j]) {
			j--
		}
		genEnd := j + 1
		for j >= 0 && isDigit(f.data[j]) {
			j--
		}
		if j == genEnd-1 {
			continue
		}
		genStart := j + 1
		for j >= 0 && isWhitespace(f.data[j]) {
			j--
		}
		numEnd := j + 1
		for j >= 0 && isDigit(f.data[j]) {
			j--
		}
		if j == numEnd-1 {
			continue
		}
		numStart := j + 1
		num, err1 := strconv.Atoi(string(f.data[numStart:numEnd]))
		gen, err2 := strconv.Atoi(string(f.data[genStart:genEnd]))
		if err1 != nil || err2 != nil {
			continue
		}
		p := newParser(f.data, numStart)
		parsedNum, parsedGen, obj, err := p.parseIndirect()
		if err != nil || parsedNum != num || parsedGen != gen {
			continue
		}
		f.xref[num] = xrefEntry{kind: entryInUse, offset: int64(numStart), gen: parsedGen}
		objects[num] = obj
		gens[num] = parsedGen
		if num > maxObj {
			maxObj = num
		}
	}
	if len(f.xref) == 0 {
		return errors.New("pdfcore: repair found no objects")
	}
	f.objects = objects
	f.loaded = make(map[int]bool)
	for num := range objects {
		f.loaded[num] = true
	}
	f.gens = gens
	f.maxObj = maxObj
	// Find the last trailer dictionary.
	trailer := Dict{}
	if idx := bytes.LastIndex(f.data, []byte("trailer")); idx >= 0 {
		p := newParser(f.data, idx+len("trailer"))
		if obj, err := p.parseObject(); err == nil {
			if d, ok := obj.(Dict); ok {
				trailer = d
			}
		}
	}
	if _, ok := trailer["Root"]; !ok {
		for num, obj := range objects {
			dict, ok := obj.(Dict)
			if !ok {
				continue
			}
			if t, _ := dict.NameValue("Type"); t == "Catalog" {
				trailer["Root"] = Ref{Num: num}
				break
			}
			if stream, ok := obj.(*Stream); ok {
				if t, _ := stream.Dict.NameValue("Type"); t == "XRef" {
					for key, value := range stream.Dict {
						if key == "Root" || key == "Info" || key == "Encrypt" || key == "ID" {
							if _, exists := trailer[key]; !exists {
								trailer[key] = value
							}
						}
					}
				}
			}
		}
	}
	if _, ok := trailer["Root"]; !ok {
		return errors.New("pdfcore: repair could not find a catalog")
	}
	f.trailer = trailer
	return nil
}

// isObjectStream reports whether obj is an object stream.
func isObjectStream(obj Object) bool {
	stream, ok := obj.(*Stream)
	if !ok {
		return false
	}
	t, _ := stream.Dict.NameValue("Type")
	return t == "ObjStm"
}

// isXRefStream reports whether obj is a cross-reference stream.
func isXRefStream(obj Object) bool {
	stream, ok := obj.(*Stream)
	if !ok {
		return false
	}
	t, _ := stream.Dict.NameValue("Type")
	return t == "XRef"
}

// HasObject reports whether num exists and is not free.
func (f *File) HasObject(num int) bool {
	if _, ok := f.objects[num]; ok {
		return true
	}
	entry, ok := f.xref[num]
	return ok && entry.kind != entryFree
}

// SummaryString returns a short human-readable description for diagnostics.
func (f *File) SummaryString() string {
	return fmt.Sprintf("PDF %s, %d objects, encrypted=%t", strings.TrimSpace(f.version), f.maxObj, f.encrypted)
}
