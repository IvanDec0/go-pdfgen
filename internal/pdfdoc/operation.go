package pdfdoc

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// OperationWarningCode identifies the catalog structure affected by a page
// operation warning.
type OperationWarningCode string

const (
	OperationWarningOutlines      OperationWarningCode = "outlines"
	OperationWarningDestinations  OperationWarningCode = "destinations"
	OperationWarningAttachments   OperationWarningCode = "attachments"
	OperationWarningForms         OperationWarningCode = "forms"
	OperationWarningOutputIntents OperationWarningCode = "output-intents"
	OperationWarningPageLabels    OperationWarningCode = "page-labels"
	OperationWarningStructure     OperationWarningCode = "structure"
	OperationWarningNames         OperationWarningCode = "names"
	OperationWarningActions       OperationWarningCode = "actions"
	OperationWarningAnnotations   OperationWarningCode = "annotations"
)

// OperationWarning describes a recoverable problem while carrying catalog
// structures across a page operation.
type OperationWarning struct {
	Code    OperationWarningCode
	Message string
}

// OperationReport describes which catalog structures a page operation
// preserved or dropped and lists bounded, deterministic warnings. Preserved
// and Dropped contain sorted unique structure names such as "outlines",
// "destinations", "attachments", "javascript", "forms", "output-intents",
// "page-labels", "structure" and "actions". Partial losses are reported in
// Warnings while the structure name remains in Preserved.
type OperationReport struct {
	Operation string
	Preserved []string
	Dropped   []string
	Warnings  []OperationWarning
}

const maxOperationWarnings = 64

func (r *OperationReport) preserve(name string) {
	if name == "" {
		return
	}
	for i, existing := range r.Dropped {
		if existing == name {
			r.Dropped = append(r.Dropped[:i], r.Dropped[i+1:]...)
			break
		}
	}
	for _, existing := range r.Preserved {
		if existing == name {
			return
		}
	}
	r.Preserved = append(r.Preserved, name)
}

func (r *OperationReport) drop(name string) {
	if name == "" {
		return
	}
	for _, existing := range r.Preserved {
		if existing == name {
			return
		}
	}
	for _, existing := range r.Dropped {
		if existing == name {
			return
		}
	}
	r.Dropped = append(r.Dropped, name)
}

func (r *OperationReport) warn(code OperationWarningCode, format string, args ...any) {
	if len(r.Warnings) >= maxOperationWarnings {
		return
	}
	message := fmt.Sprintf(format, args...)
	if len(message) > 240 {
		message = message[:237] + "..."
	}
	r.Warnings = append(r.Warnings, OperationWarning{Code: code, Message: message})
}

func (r *OperationReport) normalize() {
	r.Preserved = sortedUniqueStrings(r.Preserved)
	r.Dropped = sortedUniqueStrings(r.Dropped)
}

func (r OperationReport) clone() OperationReport {
	out := OperationReport{Operation: r.Operation}
	out.Preserved = append([]string(nil), r.Preserved...)
	out.Dropped = append([]string(nil), r.Dropped...)
	out.Warnings = append([]OperationWarning(nil), r.Warnings...)
	return out
}

func sortedMapKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func sortedUniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// OperationReport returns the report for the most recent page operation on
// this document. Construction operations (ExtractPages, Merge, MergeWithRanges,
// NUp) store the report on the returned document; in-place operations
// (RemovePages, ReorderPages) store it on the mutated document.
func (d *Document) OperationReport() OperationReport {
	if d == nil {
		return OperationReport{}
	}
	return d.lastReport.clone()
}

// labelAt returns the computed label properties for a zero-based page index.
func labelAt(labels []PageLabelRange, index int) (style, prefix string, number int, ok bool) {
	if index < 0 {
		return "", "", 0, false
	}
	var current *PageLabelRange
	for i := range labels {
		if labels[i].StartPage <= index {
			current = &labels[i]
			continue
		}
		break
	}
	if current == nil {
		return "", "", 0, false
	}
	number = current.StartNumber
	if number == 0 {
		number = 1
	}
	if current.Style != "" {
		number += index - current.StartPage
	}
	return current.Style, current.Prefix, number, true
}

// remapPageLabels maps source label ranges through newToOld, where each entry
// is the zero-based source page index for the corresponding new page (or -1
// for an unlabeled/derived page). Consecutive pages with compatible labels are
// coalesced into a single range.
func remapPageLabels(labels []PageLabelRange, newToOld []int) []PageLabelRange {
	if len(labels) == 0 || len(newToOld) == 0 {
		return nil
	}
	var out []PageLabelRange
	type runState struct {
		active   bool
		style    string
		prefix   string
		next     int
		startNum int
	}
	var run runState
	for newIndex, oldIndex := range newToOld {
		if oldIndex < 0 {
			run.active = false
			continue
		}
		style, prefix, number, ok := labelAt(labels, oldIndex)
		if !ok {
			run.active = false
			continue
		}
		if run.active && style == run.style && prefix == run.prefix {
			if style == "" || number == run.next {
				run.next++
				continue
			}
		}
		out = append(out, PageLabelRange{
			StartPage:   newIndex,
			Style:       style,
			Prefix:      prefix,
			StartNumber: number,
		})
		run = runState{
			active:   true,
			style:    style,
			prefix:   prefix,
			next:     number + 1,
			startNum: number,
		}
	}
	return out
}

func canonicalObjectHash(doc *Document, obj pdfcore.Object) string {
	h := sha256.New()
	active := make(map[int]bool)
	budget := 4096
	var write func(o pdfcore.Object, depth int)
	write = func(o pdfcore.Object, depth int) {
		if budget <= 0 {
			h.Write([]byte("<budget>"))
			return
		}
		budget--
		if depth > 24 {
			h.Write([]byte("<depth>"))
			return
		}
		if o == nil {
			h.Write([]byte("nil"))
			return
		}
		if ref, ok := o.(pdfcore.Ref); ok {
			if active[ref.Num] {
				fmt.Fprintf(h, "<cycle:%d>", ref.Num)
				return
			}
			active[ref.Num] = true
			resolved, err := doc.file.Resolve(ref)
			if err != nil {
				fmt.Fprintf(h, "<err:%d>", ref.Num)
				delete(active, ref.Num)
				return
			}
			write(resolved, depth+1)
			delete(active, ref.Num)
			return
		}
		switch v := o.(type) {
		case pdfcore.Null:
			h.Write([]byte("null"))
		case pdfcore.Bool:
			fmt.Fprintf(h, "b:%t", bool(v))
		case pdfcore.Int:
			fmt.Fprintf(h, "i:%d", int64(v))
		case pdfcore.Real:
			fmt.Fprintf(h, "r:%s", pdfcore.FormatReal(float64(v)))
		case pdfcore.Name:
			fmt.Fprintf(h, "n:%q", string(v))
		case pdfcore.String:
			fmt.Fprintf(h, "s:%t:%x", v.Hex, v.Value)
		case pdfcore.Array:
			h.Write([]byte("["))
			for _, item := range v {
				write(item, depth+1)
				h.Write([]byte{0})
			}
			h.Write([]byte("]"))
		case pdfcore.Dict:
			h.Write([]byte("<<"))
			for _, key := range sortedDictKeys(v) {
				fmt.Fprintf(h, "%q=", key)
				write(v[key], depth+1)
				h.Write([]byte{0})
			}
			h.Write([]byte(">>"))
		case *pdfcore.Stream:
			if v == nil {
				h.Write([]byte("nullstream"))
				return
			}
			h.Write([]byte("stream:"))
			write(v.Dict, depth+1)
			data := v.Data
			if decoded, err := doc.file.DecodeStreamLimit(v, 1<<20); err == nil {
				data = decoded
			}
			fmt.Fprintf(h, ":%x", sha256.Sum256(data))
		default:
			fmt.Fprintf(h, "?%T", v)
		}
	}
	write(obj, 0)
	return fmt.Sprintf("%x", h.Sum(nil))
}

type nameTreeEntry struct {
	key   string
	value pdfcore.Object
}

const (
	maxNameTreeDepth   = 32
	maxNameTreeNodes   = 4096
	maxNameTreeEntries = 100_000
)

// collectNameTree flattens a PDF name tree (Nums and/or Kids, with bounded
// traversal) into key/value entries in traversal order.
func (d *Document) collectNameTree(rootObj pdfcore.Object) ([]nameTreeEntry, error) {
	var out []nameTreeEntry
	visited := make(map[int]bool)
	nodes := 0
	var walk func(obj pdfcore.Object, depth int) error
	walk = func(obj pdfcore.Object, depth int) error {
		if depth > maxNameTreeDepth {
			return fmt.Errorf("name tree is too deep")
		}
		if nodes >= maxNameTreeNodes {
			return fmt.Errorf("name tree has too many nodes")
		}
		nodes++
		if ref, ok := obj.(pdfcore.Ref); ok {
			if visited[ref.Num] {
				return fmt.Errorf("cycle in name tree at object %d", ref.Num)
			}
			visited[ref.Num] = true
		}
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			return err
		}
		if pdfcore.IsNull(resolved) {
			return nil
		}
		node, ok := resolved.(pdfcore.Dict)
		if !ok {
			return fmt.Errorf("name tree node is not a dictionary")
		}
		if numsObj, ok := node.Get("Names"); ok {
			resolvedNums, err := d.file.Resolve(numsObj)
			if err != nil {
				return err
			}
			if nums, ok := resolvedNums.(pdfcore.Array); ok {
				for i := 0; i+1 < len(nums); i += 2 {
					if len(out) >= maxNameTreeEntries {
						return fmt.Errorf("name tree has too many entries")
					}
					key := ""
					switch k := nums[i].(type) {
					case pdfcore.String:
						key = pdfcore.DecodeTextString(k.Value)
					case pdfcore.Name:
						key = string(k)
					}
					if key == "" {
						continue
					}
					out = append(out, nameTreeEntry{key: key, value: nums[i+1]})
				}
			}
		}
		if kidsObj, ok := node.Get("Kids"); ok {
			resolvedKids, err := d.file.Resolve(kidsObj)
			if err != nil {
				return err
			}
			if kids, ok := resolvedKids.(pdfcore.Array); ok {
				for _, kid := range kids {
					if err := walk(kid, depth+1); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := walk(rootObj, 0); err != nil {
		return nil, err
	}
	return out, nil
}

// lookupNamedDestinationValue resolves a named destination from the catalog
// /Dests dictionary or /Names/Dests name tree.
func (d *Document) lookupNamedDestinationValue(name string) (pdfcore.Object, bool) {
	if destsObj, ok := d.catalog.Get("Dests"); ok {
		if resolved, err := d.file.Resolve(destsObj); err == nil {
			if dests, ok := resolved.(pdfcore.Dict); ok {
				if value, ok := dests.Get(name); ok {
					return value, true
				}
			}
		}
	}
	namesObj, ok := d.catalog.Get("Names")
	if !ok {
		return nil, false
	}
	resolvedNames, err := d.file.Resolve(namesObj)
	if err != nil {
		return nil, false
	}
	names, ok := resolvedNames.(pdfcore.Dict)
	if !ok {
		return nil, false
	}
	destsObj, ok := names.Get("Dests")
	if !ok {
		return nil, false
	}
	return d.lookupNameTree(destsObj, name, 0)
}

// namedDestinationNames collects every named destination key from catalog
// /Dests and /Names/Dests, sorted and deduplicated.
func (d *Document) namedDestinationNames() ([]string, error) {
	seen := make(map[string]bool)
	var names []string
	if destsObj, ok := d.catalog.Get("Dests"); ok {
		resolved, err := d.file.Resolve(destsObj)
		if err != nil {
			return nil, err
		}
		if !pdfcore.IsNull(resolved) {
			dests, ok := resolved.(pdfcore.Dict)
			if !ok {
				return nil, fmt.Errorf("catalog Dests is not a dictionary")
			}
			for key := range dests {
				if !seen[key] {
					seen[key] = true
					names = append(names, key)
				}
			}
		}
	}
	if namesObj, ok := d.catalog.Get("Names"); ok {
		resolved, err := d.file.Resolve(namesObj)
		if err != nil {
			return nil, err
		}
		if namesDict, ok := resolved.(pdfcore.Dict); ok {
			if destsObj, ok := namesDict.Get("Dests"); ok {
				entries, err := d.collectNameTree(destsObj)
				if err != nil {
					return nil, err
				}
				for _, entry := range entries {
					if entry.key != "" && !seen[entry.key] {
						seen[entry.key] = true
						names = append(names, entry.key)
					}
				}
			}
		}
	}
	sort.Strings(names)
	return names, nil
}

func uniqueSuffixedName(base string, used map[string]bool) string {
	if base == "" {
		base = "item"
	}
	if !used[base] {
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s_%d", base, n)
		if !used[candidate] {
			return candidate
		}
	}
}

func uniqueAttachmentName(base string, usedNames, usedKeys map[string]bool) string {
	if base == "" {
		base = "attachment"
	}
	stem, ext := base, ""
	if idx := strings.LastIndex(base, "."); idx > 0 {
		stem, ext = base[:idx], base[idx:]
	}
	candidate := base
	for n := 2; ; n++ {
		if !usedNames[candidate] && !usedKeys[candidate] {
			return candidate
		}
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}
