package pdfcore

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sort"
)

// WriteOptions controls how a document is serialized.
type WriteOptions struct {
	// Decrypt writes the document without encryption even when it was opened
	// encrypted. It is ignored when Encrypt is set.
	Decrypt bool
	// Encrypt re-encrypts the output with a fresh security handler.
	Encrypt *EncryptOptions
	// Version overrides the output PDF header version when non-empty.
	Version string
}

// Bytes serializes the document to PDF bytes.
func (f *File) Bytes(opts WriteOptions) ([]byte, error) {
	if err := f.MaterializeAll(); err != nil {
		return nil, err
	}

	out := make(map[int]Object)
	outGens := make(map[int]int)
	for num, obj := range f.objects {
		if obj == nil {
			continue
		}
		if isObjectStream(obj) || isXRefStream(obj) {
			continue
		}
		if f.encrypted && f.encryptRef != nil && num == f.encryptRef.Num {
			// Handled below according to the output encryption policy.
			continue
		}
		out[num] = Clone(obj)
		outGens[num] = f.gens[num]
	}
	maxObj := f.maxObj
	for num := range out {
		if num > maxObj {
			maxObj = num
		}
	}

	trailer := f.trailer.Clone()
	for _, key := range []string{"Prev", "XRefStm", "Type", "W", "Index", "Length", "Filter", "DecodeParms", "Encrypt"} {
		delete(trailer, key)
	}

	// Ensure Root and Info are indirect references so the trailer stays small.
	if rootObj, ok := trailer["Root"]; ok {
		if _, isRef := rootObj.(Ref); !isRef {
			ref := nextRef(maxObj)
			maxObj = ref.Num
			out[ref.Num] = Clone(rootObj)
			trailer["Root"] = ref
		}
	}
	if infoObj, ok := trailer["Info"]; ok {
		if _, isRef := infoObj.(Ref); !isRef {
			ref := nextRef(maxObj)
			maxObj = ref.Num
			out[ref.Num] = Clone(infoObj)
			trailer["Info"] = ref
		}
	}
	if _, ok := trailer["Root"]; !ok {
		return nil, errors.New("pdfcore: cannot write document without Root")
	}

	var handler *cryptHandler
	switch {
	case opts.Encrypt != nil:
		encryptRef := nextRef(maxObj)
		maxObj = encryptRef.Num
		encOpts := *opts.Encrypt
		if len(encOpts.FileID) == 0 {
			if id := f.firstFileID(); len(id) == 16 {
				encOpts.FileID = id
			}
		}
		h, dict, fileID, err := newEncryptHandler(encOpts, encryptRef)
		if err != nil {
			return nil, err
		}
		handler = h
		out[encryptRef.Num] = dict
		outGens[encryptRef.Num] = 0
		trailer["Encrypt"] = encryptRef
		trailer["ID"] = Array{String{Value: fileID, Hex: true}, String{Value: fileID, Hex: true}}
	case f.encrypted && !opts.Decrypt:
		// Preserve the original encryption dictionary and key so existing
		// passwords and permissions keep working.
		if f.crypt == nil || f.encryptDict == nil {
			return nil, errors.New("pdfcore: encrypted document has no security handler")
		}
		handler = f.crypt
		encryptRef := Ref{Num: maxObj + 1}
		if f.encryptRef != nil {
			encryptRef = *f.encryptRef
		} else {
			maxObj++
		}
		out[encryptRef.Num] = f.encryptDict.Clone()
		outGens[encryptRef.Num] = 0
		trailer["Encrypt"] = encryptRef
		if _, ok := trailer["ID"]; !ok {
			if id := f.firstFileID(); len(id) > 0 {
				trailer["ID"] = Array{String{Value: id, Hex: true}, String{Value: id, Hex: true}}
			} else {
				id := make([]byte, 16)
				_, _ = rand.Read(id)
				trailer["ID"] = Array{String{Value: id, Hex: true}, String{Value: id, Hex: true}}
			}
		}
	default:
		// Unencrypted output.
		delete(trailer, "ID")
	}

	if handler != nil {
		for num, obj := range out {
			if trailerEncryptIs(trailer, num) {
				continue
			}
			out[num] = encryptObject(obj, num, outGens[num], handler)
		}
	}

	trailer["Size"] = Int(maxObj + 1)
	version := f.version
	if opts.Version != "" {
		version = opts.Version
	}
	if version == "" {
		version = "1.7"
	}

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "%%PDF-%s\n", version)
	buf.Write([]byte{'%', 0xE2, 0xE3, 0xCF, 0xD3, '\n'})

	nums := make([]int, 0, len(out))
	for num := range out {
		nums = append(nums, num)
	}
	sort.Ints(nums)
	offsets := make(map[int]int, len(nums))
	for _, num := range nums {
		offsets[num] = buf.Len()
		fmt.Fprintf(&buf, "%d %d obj\n", num, outGens[num])
		if err := WriteObject(&buf, out[num]); err != nil {
			return nil, err
		}
		buf.WriteString("\nendobj\n")
	}

	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", maxObj+1)
	buf.WriteString("0000000000 65535 f \n")
	for num := 1; num <= maxObj; num++ {
		if offset, ok := offsets[num]; ok {
			fmt.Fprintf(&buf, "%010d %05d n \n", offset, outGens[num])
		} else {
			fmt.Fprintf(&buf, "%010d %05d f \n", 0, 0)
		}
	}
	buf.WriteString("trailer\n")
	if err := WriteObject(&buf, trailer); err != nil {
		return nil, err
	}
	buf.WriteString("\nstartxref\n")
	fmt.Fprintf(&buf, "%d\n%%%%EOF\n", xrefOffset)
	return buf.Bytes(), nil
}

func nextRef(maxObj int) Ref {
	return Ref{Num: maxObj + 1}
}

func trailerEncryptIs(trailer Dict, num int) bool {
	obj, ok := trailer.Get("Encrypt")
	if !ok {
		return false
	}
	ref, ok := obj.(Ref)
	return ok && ref.Num == num
}

func encryptObject(obj Object, num, gen int, h *cryptHandler) Object {
	switch v := obj.(type) {
	case String:
		return String{Value: h.encryptString(num, gen, v.Value), Hex: true}
	case Array:
		out := make(Array, len(v))
		for i, item := range v {
			out[i] = encryptObject(item, num, gen, h)
		}
		return out
	case Dict:
		out := make(Dict, len(v))
		for key, value := range v {
			out[key] = encryptObject(value, num, gen, h)
		}
		return out
	case *Stream:
		if v == nil {
			return Null{}
		}
		streamType, _ := v.Dict.NameValue("Type")
		data := v.Data
		if !(streamType == "Metadata" && !h.encryptMetadata) {
			data = h.encryptStream(num, gen, data)
		}
		dict := make(Dict, len(v.Dict))
		for key, value := range v.Dict {
			dict[key] = encryptObject(value, num, gen, h)
		}
		return &Stream{Dict: dict, Data: data}
	default:
		return obj
	}
}

// WriteFile serializes the document and writes it to path.
func (f *File) WriteFile(path string, opts WriteOptions) error {
	data, err := f.Bytes(opts)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
