package pdfdoc

import (
	"errors"
	"fmt"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// ErrScrubIncomplete reports that metadata cleanup could not verify the
// removal of a targeted reference. The document should not be trusted as
// sanitized.
var ErrScrubIncomplete = errors.New("pdfdoc: scrub incomplete")

// ScrubOptions controls which optional structures ScrubMetadata preserves.
// The zero value is the privacy-maximum policy: it removes the Info
// dictionary, XMP metadata, document JavaScript, OpenAction/additional
// actions, all annotations, form fields, document attachments and page
// thumbnails. Set KeepAnnotations or KeepAttachments only when those
// structures are intentionally retained. Form fields are always removed
// (their values and actions can carry user data); page content streams are
// never modified.
type ScrubOptions struct {
	// KeepAnnotations preserves non-widget page annotations and strips their
	// JavaScript actions and /AA entries. Form widget annotations are still
	// removed because form fields are removed.
	KeepAnnotations bool
	// KeepAttachments preserves document-level embedded files (the
	// /Names/EmbeddedFiles name tree) and associated file arrays.
	KeepAttachments bool
}

// ScrubReport summarizes what ScrubMetadata removed. Counts are zero when the
// corresponding structure was absent or intentionally kept.
type ScrubReport struct {
	// RemovedInfoEntries is the number of removed /Info dictionary entries.
	RemovedInfoEntries int
	// RemovedInfoKeys lists removed /Info keys sorted lexicographically.
	RemovedInfoKeys []string
	// RemovedXMP reports whether catalog /Metadata was removed.
	RemovedXMP bool
	// RemovedJavaScript counts JavaScript actions detected and removed.
	RemovedJavaScript int
	// RemovedOpenAction reports whether catalog /OpenAction was removed.
	RemovedOpenAction bool
	// RemovedAdditionalActions counts /AA dictionaries detected and removed.
	RemovedAdditionalActions int
	// RemovedAnnotations counts page annotations removed (including widgets).
	RemovedAnnotations int
	// RemovedAttachments counts document-level embedded files removed.
	RemovedAttachments int
	// RemovedAttachmentNames lists removed embedded file names sorted.
	RemovedAttachmentNames []string
	// RemovedFormFields counts terminal AcroForm fields removed.
	RemovedFormFields int
	// RemovedThumbnails counts page /Thumb streams removed.
	RemovedThumbnails int
	// PrunedObjects counts unreachable indirect objects deleted by pruning.
	PrunedObjects int
}

// ScrubMetadata removes the privacy-sensitive document structures described
// by ScrubOptions and rewrites the document as a reachable-object-only graph,
// so removed strings, streams and annotations cannot remain in serialized
// output bytes. The operation works on decrypted in-memory objects: encrypted
// documents opened with the correct password are supported and are saved with
// their original encryption unless Decrypt was called or SaveOptions.Decrypt
// is used. Page content streams and page count are preserved.
//
// The zero value of ScrubOptions removes the trailer /Info dictionary,
// catalog /Metadata (XMP), catalog/page/form/annotation JavaScript and /AA
// actions, catalog /OpenAction, catalog /AcroForm, all page annotations and
// widgets, the /Names/EmbeddedFiles tree (and associated-file arrays), and
// page /Thumb streams. A final verification pass returns ErrScrubIncomplete
// if any targeted reference survives.
func (d *Document) ScrubMetadata(opts ScrubOptions) (ScrubReport, error) {
	if d == nil || d.file == nil || d.catalog == nil {
		return ScrubReport{}, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	report := ScrubReport{}
	removedRefs := make(map[int]bool)

	// Scan actions before removing structures for the report counts.
	actions := d.scanDocumentActions()
	report.RemovedJavaScript = actions.jsCount
	report.RemovedAdditionalActions = actions.aaCount
	report.RemovedOpenAction = actions.hasOpenAction

	// Info dictionary.
	if info, err := d.file.Info(); err == nil && info != nil {
		keys := sortedDictKeys(info)
		report.RemovedInfoEntries = len(keys)
		report.RemovedInfoKeys = keys
	}
	if obj, ok := d.file.Trailer().Get("Info"); ok {
		if ref, ok := obj.(pdfcore.Ref); ok {
			removedRefs[ref.Num] = true
		}
		delete(d.file.Trailer(), "Info")
		d.dirty = true
	}

	// Catalog XMP metadata stream.
	if obj, ok := d.catalog.Get("Metadata"); ok {
		if ref, ok := obj.(pdfcore.Ref); ok {
			removedRefs[ref.Num] = true
		}
		if !pdfcore.IsNull(obj) {
			report.RemovedXMP = true
		}
		delete(d.catalog, "Metadata")
		d.dirty = true
	}

	// Catalog OpenAction and additional actions.
	if obj, ok := d.catalog.Get("OpenAction"); ok {
		if !pdfcore.IsNull(obj) {
			report.RemovedOpenAction = true
		}
		d.countJSActions(obj, 0, removedRefs)
		delete(d.catalog, "OpenAction")
		d.dirty = true
	}
	if obj, ok := d.catalog.Get("AA"); ok {
		d.collectAdditionalActionJSRefs(obj, removedRefs)
		delete(d.catalog, "AA")
		d.dirty = true
	}

	// Document attachments and their names.
	if !opts.KeepAttachments {
		entries, err := d.embeddedFileEntries()
		if err == nil {
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, d.attachmentDisplayName(entry))
				d.collectAttachmentRefs(entry, removedRefs)
			}
			sort.Strings(names)
			report.RemovedAttachments = len(entries)
			report.RemovedAttachmentNames = names
		}
	}

	// Catalog Names: always drop document JavaScript; drop EmbeddedFiles unless
	// the caller keeps attachments.
	namesToRemove := []string{"JavaScript"}
	if !opts.KeepAttachments {
		namesToRemove = append(namesToRemove, "EmbeddedFiles")
	}
	if _, err := d.mutateCatalogNames(namesToRemove...); err != nil {
		return report, fmt.Errorf("pdfdoc: scrub catalog Names: %w", err)
	}
	if !opts.KeepAttachments {
		removeAssociatedFiles(d.catalog, removedRefs)
	}

	// AcroForm fields and widgets are always removed.
	if obj, ok := d.catalog.Get("AcroForm"); ok {
		if ref, ok := obj.(pdfcore.Ref); ok {
			removedRefs[ref.Num] = true
		}
		resolved, err := d.file.Resolve(obj)
		if err == nil {
			if acroForm, ok := resolved.(pdfcore.Dict); ok {
				formRefs := make(map[int]bool)
				count, _ := d.scanFormFields(acroForm, nil, formRefs)
				report.RemovedFormFields = count
				for num := range formRefs {
					removedRefs[num] = true
				}
			}
		}
		delete(d.catalog, "AcroForm")
		d.dirty = true
	}

	// Page-level structures.
	for pageIndex, page := range d.pages {
		pageChanged := false
		// Thumbnails.
		if obj, ok := page.Dict.Get("Thumb"); ok {
			if !pdfcore.IsNull(obj) {
				report.RemovedThumbnails++
			}
			if ref, ok := obj.(pdfcore.Ref); ok {
				removedRefs[ref.Num] = true
			}
			delete(page.Dict, "Thumb")
			pageChanged = true
		}
		// Page additional actions.
		if obj, ok := page.Dict.Get("AA"); ok {
			d.collectAdditionalActionJSRefs(obj, removedRefs)
			delete(page.Dict, "AA")
			pageChanged = true
		}
		// Page associated files.
		if !opts.KeepAttachments && removeAssociatedFiles(page.Dict, removedRefs) {
			pageChanged = true
		}
		// Annotations and widgets.
		if obj, ok := page.Dict.Get("Annots"); ok {
			resolved, err := d.file.Resolve(obj)
			if err != nil {
				return report, fmt.Errorf("pdfdoc: scrub page %d annotations: %w", pageIndex+1, err)
			}
			if pdfcore.IsNull(resolved) {
				delete(page.Dict, "Annots")
				pageChanged = true
			} else if arr, ok := resolved.(pdfcore.Array); ok {
				if !opts.KeepAnnotations {
					for _, item := range arr {
						report.RemovedAnnotations++
						if ref, ok := item.(pdfcore.Ref); ok {
							removedRefs[ref.Num] = true
						}
					}
					delete(page.Dict, "Annots")
					pageChanged = true
				} else {
					kept := make(pdfcore.Array, 0, len(arr))
					removedAny := false
					for annotIndex, item := range arr {
						drop := false
						if ref, ok := item.(pdfcore.Ref); ok {
							drop = removedRefs[ref.Num]
						}
						resolvedItem, err := d.file.Resolve(item)
						if err != nil {
							return report, fmt.Errorf("pdfdoc: scrub page %d annotation %d: %w", pageIndex+1, annotIndex+1, err)
						}
						annot, isDict := resolvedItem.(pdfcore.Dict)
						if isDict {
							if subtype, _ := annot.NameValue("Subtype"); subtype == "Widget" {
								drop = true
							}
						}
						// Form widget references were added to removedRefs above.
						if ref, ok := item.(pdfcore.Ref); ok && removedRefs[ref.Num] {
							drop = true
						}
						if drop {
							report.RemovedAnnotations++
							if ref, ok := item.(pdfcore.Ref); ok {
								removedRefs[ref.Num] = true
							}
							removedAny = true
							continue
						}
						if isDict {
							annotChanged := false
							if !opts.KeepAttachments && removeAssociatedFiles(annot, removedRefs) {
								annotChanged = true
							}
							if aaObj, ok := annot.Get("AA"); ok {
								d.collectAdditionalActionJSRefs(aaObj, removedRefs)
								delete(annot, "AA")
								annotChanged = true
							}
							if aObj, ok := annot.Get("A"); ok {
								if d.countJSActions(aObj, 0, removedRefs) > 0 {
									delete(annot, "A")
									annotChanged = true
								}
							}
							if annotChanged {
								if ref, ok := item.(pdfcore.Ref); ok {
									d.file.SetObject(ref.Num, annot)
								}
								pageChanged = true
							}
						}
						kept = append(kept, item)
					}
					if len(kept) == 0 {
						delete(page.Dict, "Annots")
						pageChanged = true
					} else if removedAny || pageChanged {
						page.Dict["Annots"] = kept
						pageChanged = true
					}
				}
			}
		}
		if pageChanged {
			d.file.SetObject(page.Ref.Num, page.Dict)
			d.dirty = true
		}
	}

	// Remove structure-tree OBJR references to deleted annotations/widgets so
	// they cannot keep removed objects reachable.
	if len(removedRefs) > 0 {
		if changed, err := d.pruneStructTreeRefs(removedRefs); err == nil && changed {
			d.dirty = true
		}
	}

	d.file.SetObject(d.catalogRef.Num, d.catalog)

	// Prune all unreachable objects; this also drops pre-existing garbage from
	// incremental updates so old metadata cannot survive serialization.
	pruned, err := d.Optimize()
	if err != nil {
		return report, err
	}
	report.PrunedObjects += pruned

	// Guarantee removed objects are gone even if an unexpected reference still
	// points at them, then prune their children.
	protected := d.protectedScrubRefs()
	explicitlyDeleted := 0
	for num := range removedRefs {
		if num <= 0 || protected[num] {
			continue
		}
		if d.file.HasObject(num) {
			d.file.DeleteObject(num)
			explicitlyDeleted++
		}
	}
	if explicitlyDeleted > 0 {
		d.dirty = true
		pruned, err := d.Optimize()
		if err != nil {
			return report, err
		}
		report.PrunedObjects += pruned
	}

	if err := d.verifyScrubbed(opts, removedRefs, protected); err != nil {
		return report, err
	}
	return report, nil
}

func (d *Document) collectAttachmentRefs(entry embeddedEntry, refs map[int]bool) {
	if ref, ok := entry.spec.(pdfcore.Ref); ok && ref.Num > 0 {
		refs[ref.Num] = true
	}
	resolved, err := d.file.Resolve(entry.spec)
	if err != nil {
		return
	}
	spec, ok := resolved.(pdfcore.Dict)
	if !ok {
		return
	}
	efObj, ok := spec.Get("EF")
	if !ok {
		return
	}
	if ref, ok := efObj.(pdfcore.Ref); ok && ref.Num > 0 {
		refs[ref.Num] = true
	}
	resolvedEF, err := d.file.Resolve(efObj)
	if err != nil {
		return
	}
	ef, ok := resolvedEF.(pdfcore.Dict)
	if !ok {
		return
	}
	for _, key := range []string{"F", "UF"} {
		if obj, ok := ef.Get(key); ok {
			if ref, ok := obj.(pdfcore.Ref); ok && ref.Num > 0 {
				refs[ref.Num] = true
			}
		}
	}
}

func (d *Document) collectAdditionalActionJSRefs(obj pdfcore.Object, refs map[int]bool) {
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return
	}
	if actions, ok := resolved.(pdfcore.Dict); ok {
		for _, key := range sortedDictKeys(actions) {
			d.countJSActions(actions[key], 0, refs)
		}
		return
	}
	d.countJSActions(obj, 0, refs)
}

func (d *Document) mutateCatalogNames(removeKeys ...string) (bool, error) {
	if len(removeKeys) == 0 {
		return false, nil
	}
	obj, ok := d.catalog.Get("Names")
	if !ok {
		return false, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return false, err
	}
	if pdfcore.IsNull(resolved) {
		delete(d.catalog, "Names")
		d.dirty = true
		return true, nil
	}
	names, ok := resolved.(pdfcore.Dict)
	if !ok {
		return false, nil
	}
	changed := false
	for _, key := range removeKeys {
		if _, ok := names[key]; ok {
			delete(names, key)
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	if len(names) == 0 {
		delete(d.catalog, "Names")
	} else if ref, ok := obj.(pdfcore.Ref); ok {
		d.file.SetObject(ref.Num, names)
	} else {
		d.catalog["Names"] = names
	}
	d.dirty = true
	return true, nil
}

func removeAssociatedFiles(dict pdfcore.Dict, refs map[int]bool) bool {
	obj, ok := dict.Get("AF")
	if !ok {
		return false
	}
	delete(dict, "AF")
	if ref, ok := obj.(pdfcore.Ref); ok && refs != nil && ref.Num > 0 {
		refs[ref.Num] = true
	}
	if arr, ok := obj.(pdfcore.Array); ok {
		for _, item := range arr {
			if ref, ok := item.(pdfcore.Ref); ok && refs != nil && ref.Num > 0 {
				refs[ref.Num] = true
			}
		}
	}
	return true
}

func (d *Document) protectedScrubRefs() map[int]bool {
	protected := make(map[int]bool)
	if d.catalogRef.Num > 0 {
		protected[d.catalogRef.Num] = true
	}
	if d.pagesRootRef.Num > 0 {
		protected[d.pagesRootRef.Num] = true
	}
	for _, page := range d.pages {
		if page != nil && page.Ref.Num > 0 {
			protected[page.Ref.Num] = true
		}
	}
	if ref, ok := d.file.Trailer()["Root"].(pdfcore.Ref); ok && ref.Num > 0 {
		protected[ref.Num] = true
	}
	if ref, ok := d.file.Trailer()["Encrypt"].(pdfcore.Ref); ok && ref.Num > 0 {
		protected[ref.Num] = true
	}
	if ref, ok := d.file.EncryptRef(); ok && ref.Num > 0 {
		protected[ref.Num] = true
	}
	return protected
}

// pruneStructTreeRefs removes OBJR entries whose Obj reference is in removed.
// It walks only structural K edges with bounded depth and cycle protection.
func (d *Document) pruneStructTreeRefs(removed map[int]bool) (bool, error) {
	rootObj, ok := d.catalog.Get("StructTreeRoot")
	if !ok || len(removed) == 0 {
		return false, nil
	}
	visited := make(map[int]bool)
	var clean func(obj pdfcore.Object, depth int) (pdfcore.Object, bool, bool, error)
	clean = func(obj pdfcore.Object, depth int) (pdfcore.Object, bool, bool, error) {
		if depth > 128 {
			return obj, false, false, nil
		}
		if ref, ok := obj.(pdfcore.Ref); ok {
			if ref.Num > 0 && visited[ref.Num] {
				return obj, false, false, nil
			}
			if ref.Num > 0 {
				visited[ref.Num] = true
			}
			resolved, err := d.file.GetObject(ref.Num)
			if err != nil {
				return obj, false, false, nil
			}
			cleaned, drop, changed, err := clean(resolved, depth+1)
			if err != nil {
				return obj, false, false, err
			}
			if drop {
				return nil, true, true, nil
			}
			if changed {
				d.file.SetObject(ref.Num, cleaned)
			}
			return obj, false, changed, nil
		}
		switch value := obj.(type) {
		case pdfcore.Array:
			if len(value) == 0 {
				return obj, false, false, nil
			}
			out := make(pdfcore.Array, 0, len(value))
			changed := false
			for _, item := range value {
				cleaned, drop, itemChanged, err := clean(item, depth+1)
				if err != nil {
					return obj, false, false, err
				}
				if drop {
					changed = true
					continue
				}
				if itemChanged {
					changed = true
				}
				out = append(out, cleaned)
			}
			if changed {
				return out, false, true, nil
			}
			return obj, false, false, nil
		case pdfcore.Dict:
			if obj, ok := value.Get("Obj"); ok {
				if ref, ok := obj.(pdfcore.Ref); ok && removed[ref.Num] {
					typ, _ := value.NameValue("Type")
					if typ == "" || typ == "OBJR" {
						return nil, true, true, nil
					}
				}
			}
			kidObj, ok := value.Get("K")
			if !ok {
				return obj, false, false, nil
			}
			cleaned, drop, changed, err := clean(kidObj, depth+1)
			if err != nil {
				return obj, false, false, err
			}
			if drop {
				delete(value, "K")
				return value, false, true, nil
			}
			if changed {
				value["K"] = cleaned
				return value, false, true, nil
			}
			return obj, false, false, nil
		default:
			return obj, false, false, nil
		}
	}
	cleaned, drop, changed, err := clean(rootObj, 0)
	if err != nil {
		return false, err
	}
	if drop {
		delete(d.catalog, "StructTreeRoot")
		return true, nil
	}
	if changed {
		if ref, ok := rootObj.(pdfcore.Ref); ok {
			d.file.SetObject(ref.Num, cleaned)
		} else {
			d.catalog["StructTreeRoot"] = cleaned
		}
	}
	return changed, nil
}

func (d *Document) verifyScrubbed(opts ScrubOptions, removedRefs, protected map[int]bool) error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%w: "+format, append([]any{ErrScrubIncomplete}, args...)...)
	}
	if _, ok := d.file.Trailer().Get("Info"); ok {
		return fail("trailer Info remains")
	}
	if _, ok := d.catalog.Get("Metadata"); ok {
		return fail("catalog Metadata remains")
	}
	if _, ok := d.catalog.Get("AcroForm"); ok {
		return fail("catalog AcroForm remains")
	}
	if _, ok := d.catalog.Get("OpenAction"); ok {
		return fail("catalog OpenAction remains")
	}
	if _, ok := d.catalog.Get("AA"); ok {
		return fail("catalog AA remains")
	}
	if !opts.KeepAttachments {
		if _, ok := d.catalog.Get("AF"); ok {
			return fail("catalog AF remains")
		}
	}
	if namesObj, ok := d.catalog.Get("Names"); ok {
		resolved, err := d.file.Resolve(namesObj)
		if err != nil {
			return fail("catalog Names: %v", err)
		}
		if names, ok := resolved.(pdfcore.Dict); ok {
			if _, ok := names.Get("JavaScript"); ok {
				return fail("catalog Names/JavaScript remains")
			}
			if !opts.KeepAttachments {
				if _, ok := names.Get("EmbeddedFiles"); ok {
					return fail("catalog Names/EmbeddedFiles remains")
				}
			}
		}
	}
	for pageIndex, page := range d.pages {
		pageNum := pageIndex + 1
		if _, ok := page.Dict.Get("Thumb"); ok {
			return fail("page %d Thumb remains", pageNum)
		}
		if _, ok := page.Dict.Get("AA"); ok {
			return fail("page %d AA remains", pageNum)
		}
		if !opts.KeepAttachments {
			if _, ok := page.Dict.Get("AF"); ok {
				return fail("page %d AF remains", pageNum)
			}
		}
		annotsObj, hasAnnots := page.Dict.Get("Annots")
		if !hasAnnots {
			continue
		}
		if !opts.KeepAnnotations {
			return fail("page %d Annots remains", pageNum)
		}
		resolved, err := d.file.Resolve(annotsObj)
		if err != nil {
			return fail("page %d Annots: %v", pageNum, err)
		}
		arr, ok := resolved.(pdfcore.Array)
		if !ok {
			return fail("page %d Annots is not an array", pageNum)
		}
		for _, item := range arr {
			resolvedItem, err := d.file.Resolve(item)
			if err != nil {
				continue
			}
			dict, ok := resolvedItem.(pdfcore.Dict)
			if !ok {
				continue
			}
			if subtype, _ := dict.NameValue("Subtype"); subtype == "Widget" {
				return fail("page %d Widget annotation remains", pageNum)
			}
			if _, ok := dict.Get("AA"); ok {
				return fail("page %d annotation AA remains", pageNum)
			}
			if !opts.KeepAttachments {
				if _, ok := dict.Get("AF"); ok {
					return fail("page %d annotation AF remains", pageNum)
				}
			}
			if aObj, ok := dict.Get("A"); ok && d.countJSActions(aObj, 0, nil) > 0 {
				return fail("page %d annotation JavaScript remains", pageNum)
			}
		}
	}
	scan := d.scanDocumentActions()
	if scan.hasOpenAction || scan.hasAA || scan.jsCount > 0 {
		return fail("remaining actions detected")
	}
	for num := range removedRefs {
		if num <= 0 || protected[num] {
			continue
		}
		if d.file.HasObject(num) {
			return fail("object %d still present", num)
		}
	}
	return nil
}
