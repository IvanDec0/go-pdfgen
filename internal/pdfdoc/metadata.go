package pdfdoc

import (
	"bytes"
	"compress/zlib"
	"sort"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Metadata is the document information dictionary.
type Metadata struct {
	Title        string
	Author       string
	Subject      string
	Keywords     string
	Creator      string
	Producer     string
	CreationDate string
	ModDate      string
}

// Metadata reads the document information dictionary.
func (d *Document) Metadata() (Metadata, error) {
	info, err := d.file.Info()
	if err != nil {
		return Metadata{}, err
	}
	if info == nil {
		return Metadata{}, nil
	}
	text := func(key string) string {
		value, _ := info.TextValue(key)
		return value
	}
	return Metadata{
		Title:        text("Title"),
		Author:       text("Author"),
		Subject:      text("Subject"),
		Keywords:     text("Keywords"),
		Creator:      text("Creator"),
		Producer:     text("Producer"),
		CreationDate: text("CreationDate"),
		ModDate:      text("ModDate"),
	}, nil
}

// Title returns the document title or an empty string.
func (d *Document) Title() string {
	info, err := d.file.Info()
	if err != nil || info == nil {
		return ""
	}
	title, _ := info.TextValue("Title")
	return title
}

// SetMetadata updates the document information dictionary.
func (d *Document) SetMetadata(meta Metadata) error {
	info, err := d.ensureInfo()
	if err != nil {
		return err
	}
	set := func(key, value string) {
		if value == "" {
			delete(info, key)
			return
		}
		info[key] = pdfcore.EncodeTextString(value)
	}
	set("Title", meta.Title)
	set("Author", meta.Author)
	set("Subject", meta.Subject)
	set("Keywords", meta.Keywords)
	set("Creator", meta.Creator)
	set("Producer", meta.Producer)
	set("CreationDate", meta.CreationDate)
	set("ModDate", meta.ModDate)
	d.dirty = true
	return nil
}

func (d *Document) ensureInfo() (pdfcore.Dict, error) {
	info, err := d.file.Info()
	if err != nil {
		return nil, err
	}
	if info != nil {
		if ref, ok := d.file.Trailer()["Info"].(pdfcore.Ref); ok {
			d.file.SetObject(ref.Num, info)
		}
		return info, nil
	}
	info = make(pdfcore.Dict)
	ref := d.file.AddObject(info)
	d.file.Trailer()["Info"] = ref
	return info, nil
}

// AddKeywords appends comma-separated keywords to the document information
// dictionary, skipping duplicates case-insensitively.
func (d *Document) AddKeywords(keywords []string) error {
	info, err := d.ensureInfo()
	if err != nil {
		return err
	}
	existing, _ := info.TextValue("Keywords")
	list := splitKeywords(existing)
	seen := make(map[string]bool, len(list))
	for _, kw := range list {
		seen[strings.ToLower(kw)] = true
	}
	for _, kw := range keywords {
		kw = strings.TrimSpace(kw)
		if kw == "" || seen[strings.ToLower(kw)] {
			continue
		}
		seen[strings.ToLower(kw)] = true
		list = append(list, kw)
	}
	info["Keywords"] = pdfcore.EncodeTextString(strings.Join(list, ", "))
	d.dirty = true
	return nil
}

// RemoveKeywords removes matching keywords case-insensitively.
func (d *Document) RemoveKeywords(keywords []string) error {
	info, err := d.file.Info()
	if err != nil || info == nil {
		return err
	}
	remove := make(map[string]bool, len(keywords))
	for _, kw := range keywords {
		remove[strings.ToLower(strings.TrimSpace(kw))] = true
	}
	existing, _ := info.TextValue("Keywords")
	kept := make([]string, 0)
	for _, kw := range splitKeywords(existing) {
		if !remove[strings.ToLower(kw)] {
			kept = append(kept, kw)
		}
	}
	if len(kept) == 0 {
		delete(info, "Keywords")
	} else {
		info["Keywords"] = pdfcore.EncodeTextString(strings.Join(kept, ", "))
	}
	if ref, ok := d.file.Trailer()["Info"].(pdfcore.Ref); ok {
		d.file.SetObject(ref.Num, info)
	}
	d.dirty = true
	return nil
}

func splitKeywords(value string) []string {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

var standardInfoKeys = map[string]bool{
	"Title": true, "Author": true, "Subject": true, "Keywords": true,
	"Creator": true, "Producer": true, "CreationDate": true, "ModDate": true,
	"Trapped": true,
}

// Properties returns custom document information entries.
func (d *Document) Properties() (map[string]string, error) {
	info, err := d.file.Info()
	if err != nil || info == nil {
		return map[string]string{}, err
	}
	out := make(map[string]string)
	for key := range info {
		if standardInfoKeys[key] {
			continue
		}
		if value, ok := info.TextValue(key); ok {
			out[key] = value
		}
	}
	return out, nil
}

// AddProperty sets a custom document information entry.
func (d *Document) AddProperty(key, value string) error {
	info, err := d.ensureInfo()
	if err != nil {
		return err
	}
	info[key] = pdfcore.EncodeTextString(value)
	d.dirty = true
	return nil
}

// RemoveProperty deletes a custom document information entry.
func (d *Document) RemoveProperty(key string) error {
	info, err := d.file.Info()
	if err != nil || info == nil {
		return err
	}
	delete(info, key)
	if ref, ok := d.file.Trailer()["Info"].(pdfcore.Ref); ok {
		d.file.SetObject(ref.Num, info)
	}
	d.dirty = true
	return nil
}

// XMP returns the decoded XMP metadata packet from the catalog, if present.
func (d *Document) XMP() ([]byte, error) {
	obj, ok := d.catalog.Get("Metadata")
	if !ok {
		return nil, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	stream, ok := resolved.(*pdfcore.Stream)
	if !ok {
		return nil, nil
	}
	return d.file.DecodeStream(stream)
}

// SetXMP replaces the catalog XMP metadata stream. Passing nil removes it.
func (d *Document) SetXMP(xmp []byte) error {
	if len(xmp) == 0 {
		delete(d.catalog, "Metadata")
		d.file.SetObject(d.catalogRef.Num, d.catalog)
		d.dirty = true
		return nil
	}
	stream := &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":    pdfcore.Name("Metadata"),
			"Subtype": pdfcore.Name("XML"),
			"Filter":  pdfcore.Name("FlateDecode"),
		},
		Data: deflate(xmp),
	}
	ref := d.file.AddObject(stream)
	d.catalog["Metadata"] = ref
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}

func deflate(data []byte) []byte {
	var buf bytes.Buffer
	w, _ := zlib.NewWriterLevel(&buf, zlib.BestSpeed)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Bytes()
}

// SortedProperties is a small helper for deterministic callers.
func SortedProperties(props map[string]string) []string {
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// SetKeywords replaces the document keyword list.
func (d *Document) SetKeywords(keywords []string) error {
	info, err := d.ensureInfo()
	if err != nil {
		return err
	}
	cleaned := make([]string, 0, len(keywords))
	for _, keyword := range keywords {
		trimmed := strings.TrimSpace(keyword)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		delete(info, "Keywords")
	} else {
		info["Keywords"] = pdfcore.EncodeTextString(strings.Join(cleaned, ", "))
	}
	d.dirty = true
	return nil
}
