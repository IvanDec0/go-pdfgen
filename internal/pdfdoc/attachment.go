package pdfdoc

import (
	"errors"
	"fmt"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Attachment is a document-level embedded file.
type Attachment struct {
	Name        string
	Description string
	MIMEType    string
	ModDate     string
	Data        []byte
}

// ErrAttachmentNotFound reports a missing embedded file.
var ErrAttachmentNotFound = errors.New("pdfdoc: attachment not found")

// Attachments returns all embedded files sorted by name.
func (d *Document) Attachments() ([]Attachment, error) {
	entries, err := d.embeddedFileEntries()
	if err != nil {
		return nil, err
	}
	out := make([]Attachment, 0, len(entries))
	for _, entry := range entries {
		attachment, err := d.readAttachment(entry.name, entry.spec)
		if err != nil {
			return nil, err
		}
		out = append(out, attachment)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

type embeddedEntry struct {
	name string
	spec pdfcore.Object
}

func (d *Document) embeddedFileEntries() ([]embeddedEntry, error) {
	namesObj, ok := d.catalog.Get("Names")
	if !ok {
		return nil, nil
	}
	resolvedNames, err := d.file.Resolve(namesObj)
	if err != nil {
		return nil, err
	}
	names, ok := resolvedNames.(pdfcore.Dict)
	if !ok {
		return nil, nil
	}
	embeddedObj, ok := names.Get("EmbeddedFiles")
	if !ok {
		return nil, nil
	}
	var entries []embeddedEntry
	seen := make(map[string]bool)
	if err := d.walkEmbeddedTree(embeddedObj, &entries, seen, 0); err != nil {
		return nil, err
	}
	return entries, nil
}

func (d *Document) walkEmbeddedTree(nodeObj pdfcore.Object, entries *[]embeddedEntry, seen map[string]bool, depth int) error {
	if depth > 32 {
		return nil
	}
	resolved, err := d.file.Resolve(nodeObj)
	if err != nil {
		return err
	}
	node, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil
	}
	if names, ok := node.ArrayValue("Names"); ok {
		for i := 0; i+1 < len(names); i += 2 {
			key := ""
			if s, ok := names[i].(pdfcore.String); ok {
				key = pdfcore.DecodeTextString(s.Value)
			}
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			*entries = append(*entries, embeddedEntry{name: key, spec: names[i+1]})
		}
	}
	if kids, ok := node.ArrayValue("Kids"); ok {
		for _, kid := range kids {
			if err := d.walkEmbeddedTree(kid, entries, seen, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *Document) readAttachment(name string, specObj pdfcore.Object) (Attachment, error) {
	resolved, err := d.file.Resolve(specObj)
	if err != nil {
		return Attachment{}, err
	}
	spec, ok := resolved.(pdfcore.Dict)
	if !ok {
		return Attachment{}, fmt.Errorf("pdfdoc: attachment %q is not a file specification", name)
	}
	attachment := Attachment{Name: name}
	if fileName, ok := spec.TextValue("UF"); ok && fileName != "" {
		attachment.Name = fileName
	} else if fileName, ok := spec.TextValue("F"); ok && fileName != "" {
		attachment.Name = fileName
	}
	if desc, ok := spec.TextValue("Desc"); ok {
		attachment.Description = desc
	}
	efObj, ok := spec.Get("EF")
	if !ok {
		return attachment, nil
	}
	resolvedEF, err := d.file.Resolve(efObj)
	if err != nil {
		return Attachment{}, err
	}
	ef, ok := resolvedEF.(pdfcore.Dict)
	if !ok {
		return attachment, nil
	}
	streamObj, ok := ef.Get("UF")
	if !ok {
		streamObj, ok = ef.Get("F")
	}
	if !ok {
		return attachment, nil
	}
	resolvedStream, err := d.file.Resolve(streamObj)
	if err != nil {
		return Attachment{}, err
	}
	stream, ok := resolvedStream.(*pdfcore.Stream)
	if !ok {
		return attachment, nil
	}
	data, err := d.file.DecodeStream(stream)
	if err != nil {
		return Attachment{}, err
	}
	attachment.Data = data
	if subtype, ok := stream.Dict.NameValue("Subtype"); ok {
		attachment.MIMEType = subtype
	}
	if paramsObj, ok := stream.Dict.Get("Params"); ok {
		if params, err := d.file.Resolve(paramsObj); err == nil {
			if paramsDict, ok := params.(pdfcore.Dict); ok {
				if modDate, ok := paramsDict.TextValue("ModDate"); ok {
					attachment.ModDate = modDate
				}
			}
		}
	}
	return attachment, nil
}

// AddAttachment adds or replaces an embedded file by name.
func (d *Document) AddAttachment(attachment Attachment) error {
	if attachment.Name == "" {
		return errors.New("pdfdoc: attachment name is required")
	}
	existing, err := d.embeddedFileEntries()
	if err != nil {
		return err
	}
	streamDict := pdfcore.Dict{
		"Type":   pdfcore.Name("EmbeddedFile"),
		"Filter": pdfcore.Name("FlateDecode"),
		"Params": pdfcore.Dict{"Size": pdfcore.Int(len(attachment.Data))},
	}
	if attachment.MIMEType != "" {
		streamDict["Subtype"] = pdfcore.Name(attachment.MIMEType)
	}
	if attachment.ModDate != "" {
		params := streamDict["Params"].(pdfcore.Dict)
		params["ModDate"] = pdfcore.EncodeTextString(attachment.ModDate)
	}
	stream := &pdfcore.Stream{Dict: streamDict, Data: deflate(attachment.Data)}
	streamRef := d.file.AddObject(stream)
	spec := pdfcore.Dict{
		"Type": pdfcore.Name("Filespec"),
		"F":    pdfcore.EncodeTextString(attachment.Name),
		"UF":   pdfcore.EncodeTextString(attachment.Name),
		"EF":   pdfcore.Dict{"F": streamRef, "UF": streamRef},
	}
	if attachment.Description != "" {
		spec["Desc"] = pdfcore.EncodeTextString(attachment.Description)
	}
	specRef := d.file.AddObject(spec)

	updated := make([]embeddedEntry, 0, len(existing)+1)
	replaced := false
	for _, entry := range existing {
		name := entry.name
		if resolved, err := d.file.Resolve(entry.spec); err == nil {
			if dict, ok := resolved.(pdfcore.Dict); ok {
				if fileName, ok := dict.TextValue("UF"); ok && fileName != "" {
					name = fileName
				} else if fileName, ok := dict.TextValue("F"); ok && fileName != "" {
					name = fileName
				}
			}
		}
		if name == attachment.Name {
			updated = append(updated, embeddedEntry{name: attachment.Name, spec: specRef})
			replaced = true
			continue
		}
		updated = append(updated, entry)
	}
	if !replaced {
		updated = append(updated, embeddedEntry{name: attachment.Name, spec: specRef})
	}
	if err := d.writeEmbeddedTree(updated); err != nil {
		return err
	}
	d.dirty = true
	return nil
}

// RemoveAttachment removes an embedded file by name.
func (d *Document) RemoveAttachment(name string) error {
	existing, err := d.embeddedFileEntries()
	if err != nil {
		return err
	}
	kept := make([]embeddedEntry, 0, len(existing))
	found := false
	for _, entry := range existing {
		if entry.name == name {
			found = true
			continue
		}
		kept = append(kept, entry)
	}
	if !found {
		return fmt.Errorf("%w: %s", ErrAttachmentNotFound, name)
	}
	if err := d.writeEmbeddedTree(kept); err != nil {
		return err
	}
	d.dirty = true
	return nil
}

// ExtractAttachment returns the bytes of one embedded file.
func (d *Document) ExtractAttachment(name string) ([]byte, error) {
	attachments, err := d.Attachments()
	if err != nil {
		return nil, err
	}
	for _, attachment := range attachments {
		if attachment.Name == name {
			return attachment.Data, nil
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrAttachmentNotFound, name)
}

func (d *Document) writeEmbeddedTree(entries []embeddedEntry) error {
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	namesArray := make(pdfcore.Array, 0, len(entries)*2)
	for _, entry := range entries {
		namesArray = append(namesArray, pdfcore.EncodeTextString(entry.name), entry.spec)
	}
	treeDict := pdfcore.Dict{"Names": namesArray}
	treeRef := d.file.AddObject(treeDict)

	var namesDict pdfcore.Dict
	if namesObj, ok := d.catalog.Get("Names"); ok {
		if resolved, err := d.file.Resolve(namesObj); err == nil {
			if existing, ok := resolved.(pdfcore.Dict); ok {
				namesDict = existing
			}
		}
	}
	if namesDict == nil {
		namesDict = make(pdfcore.Dict)
	}
	namesDict["EmbeddedFiles"] = treeRef
	namesRef := d.file.AddObject(namesDict)
	d.catalog["Names"] = namesRef
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	return nil
}
