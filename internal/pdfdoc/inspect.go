package pdfdoc

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// RiskFlag identifies a privacy-relevant property found by Inspect.
type RiskFlag string

const (
	// RiskFlagInfoMetadata reports entries in the trailer /Info dictionary.
	RiskFlagInfoMetadata RiskFlag = "info-metadata"
	// RiskFlagXMPMetadata reports a catalog /Metadata XMP stream.
	RiskFlagXMPMetadata RiskFlag = "xmp-metadata"
	// RiskFlagJavaScript reports document JavaScript actions or name trees.
	RiskFlagJavaScript RiskFlag = "javascript"
	// RiskFlagOpenAction reports a catalog /OpenAction entry.
	RiskFlagOpenAction RiskFlag = "open-action"
	// RiskFlagAdditionalActions reports /AA additional action dictionaries.
	RiskFlagAdditionalActions RiskFlag = "additional-actions"
	// RiskFlagAnnotations reports page annotations.
	RiskFlagAnnotations RiskFlag = "annotations"
	// RiskFlagAttachments reports document-level embedded files.
	RiskFlagAttachments RiskFlag = "attachments"
	// RiskFlagFormFields reports AcroForm fields.
	RiskFlagFormFields RiskFlag = "form-fields"
	// RiskFlagThumbnails reports page thumbnail streams.
	RiskFlagThumbnails RiskFlag = "thumbnails"
)

// InspectionWarningCode identifies the document section that produced an
// inspection warning.
type InspectionWarningCode string

const (
	// InspectionWarningInfo reports a problem reading the Info dictionary.
	InspectionWarningInfo InspectionWarningCode = "info"
	// InspectionWarningXMP reports a problem reading XMP metadata.
	InspectionWarningXMP InspectionWarningCode = "xmp"
	// InspectionWarningPageLabels reports a malformed PageLabels tree.
	InspectionWarningPageLabels InspectionWarningCode = "page-labels"
	// InspectionWarningAnnotations reports malformed page annotations.
	InspectionWarningAnnotations InspectionWarningCode = "annotations"
	// InspectionWarningAttachments reports malformed embedded file entries.
	InspectionWarningAttachments InspectionWarningCode = "attachments"
	// InspectionWarningForms reports malformed AcroForm structures.
	InspectionWarningForms InspectionWarningCode = "forms"
	// InspectionWarningActions reports malformed action dictionaries.
	InspectionWarningActions InspectionWarningCode = "actions"
	// InspectionWarningBookmarks reports malformed outline entries.
	InspectionWarningBookmarks InspectionWarningCode = "bookmarks"
)

// InspectionWarning is a recoverable problem encountered during inspection.
type InspectionWarning struct {
	Code    InspectionWarningCode
	Message string
}

// InfoEntry is one key/value pair from the document information dictionary.
type InfoEntry struct {
	Key   string
	Value string
}

// AnnotationTypeCount counts annotations of one subtype.
type AnnotationTypeCount struct {
	Type  string
	Count int
}

// PageAnnotationInfo summarizes annotations on one page.
type PageAnnotationInfo struct {
	Page  int
	Count int
	Types []AnnotationTypeCount
}

// InspectionReport is a read-only snapshot of document structure, metadata,
// resources and privacy-relevant properties. All slices are deterministic:
// Info entries, fonts, annotation types, attachments, JavaScript locations,
// risk flags and warnings are sorted; page-related slices are in page order.
type InspectionReport struct {
	Version     string
	PageCount   int
	Encrypted   bool
	Permissions pdfcore.Permissions

	// Info contains every entry of the trailer /Info dictionary sorted by key.
	Info []InfoEntry
	// XMP is the parsed XMP metadata subset (Raw preserves the XML packet).
	XMP XMPMetadata
	// HasXMP reports whether the catalog has a /Metadata entry.
	HasXMP bool

	// Fonts is the unique list of fonts referenced by page resources,
	// including fonts nested in Form XObjects.
	Fonts []FontInfo

	// AnnotationCount is the total number of page annotations.
	AnnotationCount int
	// AnnotationTypes counts annotations by /Subtype, sorted by type.
	AnnotationTypes []AnnotationTypeCount
	// PageAnnotations summarizes pages that have annotations.
	PageAnnotations []PageAnnotationInfo

	// AttachmentCount is the number of document-level embedded files.
	AttachmentCount int
	// AttachmentNames lists embedded file names sorted lexicographically.
	AttachmentNames []string

	// HasJavaScript reports any document JavaScript action or name-tree entry.
	HasJavaScript bool
	// JavaScriptCount counts JavaScript action entries detected.
	JavaScriptCount int
	// JavaScriptLocations lists deterministic logical locations of JavaScript.
	JavaScriptLocations []string
	// HasOpenAction reports a catalog /OpenAction entry.
	HasOpenAction bool
	// HasAdditionalActions reports any /AA additional action dictionary.
	HasAdditionalActions bool

	// FormFieldCount is the number of terminal AcroForm fields.
	FormFieldCount int
	// HasOutputIntents reports whether the catalog defines OutputIntents.
	HasOutputIntents bool
	// OutputIntents is the catalog output intent list.
	OutputIntents []OutputIntent

	// HasStructTreeRoot reports a catalog /StructTreeRoot entry.
	HasStructTreeRoot bool
	// Tagged reports tagged content (structure tree or /MarkInfo/Marked).
	Tagged bool
	// Language is the catalog /Lang value when present.
	Language string
	// BookmarkCount is the number of outline entries.
	BookmarkCount int

	// HasPageLabels reports whether catalog /PageLabels defines ranges.
	HasPageLabels bool
	// PageLabels lists the explicit page label ranges in page order.
	PageLabels []PageLabelRange

	// ThumbnailPages lists one-based page numbers carrying a /Thumb stream.
	ThumbnailPages []int

	// RiskFlags lists privacy-relevant findings sorted by flag name.
	RiskFlags []RiskFlag
	// Warnings lists recoverable inspection problems.
	Warnings []InspectionWarning
}

const maxInspectionWarnings = 64

// Inspect returns a read-only snapshot of the document. Malformed structures
// are reported as warnings where possible instead of failing or panicking;
// only a nil document returns an error. Inspection work is bounded (XMP
// parsing, action trees, form trees and page label trees have explicit
// limits). The returned slices do not alias document state.
func (d *Document) Inspect() (InspectionReport, error) {
	if d == nil || d.file == nil || d.catalog == nil {
		return InspectionReport{}, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	report := InspectionReport{
		Version:     d.Version(),
		PageCount:   d.PageCount(),
		Encrypted:   d.Encrypted(),
		Permissions: d.Permissions(),
	}

	// Information dictionary (all entries).
	if info, err := d.file.Info(); err != nil {
		addInspectionWarning(&report.Warnings, InspectionWarningInfo, err.Error())
	} else if info != nil {
		keys := sortedDictKeys(info)
		report.Info = make([]InfoEntry, 0, len(keys))
		for _, key := range keys {
			report.Info = append(report.Info, InfoEntry{Key: key, Value: d.infoValueText(info[key])})
		}
	}

	// XMP metadata.
	if obj, ok := d.catalog.Get("Metadata"); ok && !pdfcore.IsNull(obj) {
		report.HasXMP = true
	}
	xmp, err := d.XMPMetadata()
	if err != nil {
		addInspectionWarning(&report.Warnings, InspectionWarningXMP, err.Error())
	} else {
		report.XMP = xmp
	}

	report.Fonts = d.Fonts()

	// Annotations: counts, subtype summary and per-page summary.
	annotationTotals := make(map[string]int)
	for pageIndex, page := range d.pages {
		obj, ok := page.Dict.Get("Annots")
		if !ok {
			continue
		}
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			addInspectionWarning(&report.Warnings, InspectionWarningAnnotations,
				fmt.Sprintf("page %d annotations: %v", pageIndex+1, err))
			continue
		}
		if pdfcore.IsNull(resolved) {
			continue
		}
		arr, ok := resolved.(pdfcore.Array)
		if !ok {
			addInspectionWarning(&report.Warnings, InspectionWarningAnnotations,
				fmt.Sprintf("page %d annotations is not an array", pageIndex+1))
			continue
		}
		pageTypes := make(map[string]int)
		for annotIndex, item := range arr {
			subtype := "Unknown"
			resolvedItem, err := d.file.Resolve(item)
			if err != nil {
				addInspectionWarning(&report.Warnings, InspectionWarningAnnotations,
					fmt.Sprintf("page %d annotation %d: %v", pageIndex+1, annotIndex+1, err))
			} else if dict, ok := resolvedItem.(pdfcore.Dict); ok {
				if value, ok := dict.NameValue("Subtype"); ok && value != "" {
					subtype = value
				}
			}
			report.AnnotationCount++
			pageTypes[subtype]++
			annotationTotals[subtype]++
		}
		if len(pageTypes) > 0 {
			report.PageAnnotations = append(report.PageAnnotations, PageAnnotationInfo{
				Page:  pageIndex + 1,
				Count: len(arr),
				Types: annotationTypeCounts(pageTypes),
			})
		}
	}
	if len(annotationTotals) > 0 {
		report.AnnotationTypes = annotationTypeCounts(annotationTotals)
	}

	// Attachments (names only; attachment payloads are not decoded).
	entries, err := d.embeddedFileEntries()
	if err != nil {
		addInspectionWarning(&report.Warnings, InspectionWarningAttachments, err.Error())
	} else {
		report.AttachmentCount = len(entries)
		if len(entries) > 0 {
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, d.attachmentDisplayName(entry))
			}
			sort.Strings(names)
			report.AttachmentNames = names
		}
	}

	// JavaScript, OpenAction, additional actions and form fields.
	actions := d.scanDocumentActions()
	report.HasJavaScript = actions.jsCount > 0
	report.JavaScriptCount = actions.jsCount
	report.JavaScriptLocations = actions.sortedLocations()
	report.HasOpenAction = actions.hasOpenAction
	report.HasAdditionalActions = actions.hasAA
	report.FormFieldCount = actions.formFieldCount
	for _, warning := range actions.warnings {
		addInspectionWarning(&report.Warnings, warning.Code, warning.Message)
	}

	// Output intents and structure tree.
	if intents := d.OutputIntents(); len(intents) > 0 {
		report.HasOutputIntents = true
		report.OutputIntents = append([]OutputIntent(nil), intents...)
	}
	report.HasStructTreeRoot = d.HasStructTreeRoot()
	report.Tagged = d.Tagged()
	if language, ok := d.Language(); ok {
		report.Language = language
	}
	if bookmarks, err := d.FlatBookmarks(); err != nil {
		addInspectionWarning(&report.Warnings, InspectionWarningBookmarks, err.Error())
	} else {
		report.BookmarkCount = len(bookmarks)
	}

	// Page labels.
	if labels, err := d.PageLabels(); err != nil {
		addInspectionWarning(&report.Warnings, InspectionWarningPageLabels, err.Error())
	} else if len(labels) > 0 {
		report.HasPageLabels = true
		report.PageLabels = labels
	}

	// Page thumbnails.
	for pageIndex, page := range d.pages {
		if obj, ok := page.Dict.Get("Thumb"); ok && !pdfcore.IsNull(obj) {
			report.ThumbnailPages = append(report.ThumbnailPages, pageIndex+1)
		}
	}

	// Privacy risk flags in deterministic order.
	flags := make([]RiskFlag, 0, len(report.RiskFlags))
	if len(report.Info) > 0 {
		flags = append(flags, RiskFlagInfoMetadata)
	}
	if report.HasXMP {
		flags = append(flags, RiskFlagXMPMetadata)
	}
	if report.HasJavaScript {
		flags = append(flags, RiskFlagJavaScript)
	}
	if report.HasOpenAction {
		flags = append(flags, RiskFlagOpenAction)
	}
	if report.HasAdditionalActions {
		flags = append(flags, RiskFlagAdditionalActions)
	}
	if report.AnnotationCount > 0 {
		flags = append(flags, RiskFlagAnnotations)
	}
	if report.AttachmentCount > 0 {
		flags = append(flags, RiskFlagAttachments)
	}
	if report.FormFieldCount > 0 {
		flags = append(flags, RiskFlagFormFields)
	}
	if len(report.ThumbnailPages) > 0 {
		flags = append(flags, RiskFlagThumbnails)
	}
	sort.Slice(flags, func(i, j int) bool { return flags[i] < flags[j] })
	report.RiskFlags = flags
	return report, nil
}

func addInspectionWarning(warnings *[]InspectionWarning, code InspectionWarningCode, message string) {
	if len(*warnings) >= maxInspectionWarnings {
		return
	}
	*warnings = append(*warnings, InspectionWarning{
		Code:    code,
		Message: truncateWarningText(message),
	})
}

func annotationTypeCounts(values map[string]int) []AnnotationTypeCount {
	out := make([]AnnotationTypeCount, 0, len(values))
	for name, count := range values {
		out = append(out, AnnotationTypeCount{Type: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

func sortedDictKeys(dict pdfcore.Dict) []string {
	keys := make([]string, 0, len(dict))
	for key := range dict {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (d *Document) infoValueText(obj pdfcore.Object) string {
	if ref, ok := obj.(pdfcore.Ref); ok {
		if resolved, err := d.file.Resolve(ref); err == nil {
			obj = resolved
		}
	}
	switch value := obj.(type) {
	case pdfcore.String:
		return pdfcore.DecodeTextString(value.Value)
	case pdfcore.Name:
		return string(value)
	case pdfcore.Bool:
		return strconv.FormatBool(bool(value))
	case pdfcore.Int:
		return strconv.FormatInt(int64(value), 10)
	case pdfcore.Real:
		return pdfcore.FormatReal(float64(value))
	case pdfcore.Null, nil:
		return "null"
	default:
		if data, err := pdfcore.ObjectBytes(obj); err == nil {
			return string(data)
		}
		return fmt.Sprintf("%v", obj)
	}
}

func (d *Document) attachmentDisplayName(entry embeddedEntry) string {
	name := entry.name
	resolved, err := d.file.Resolve(entry.spec)
	if err != nil {
		return name
	}
	spec, ok := resolved.(pdfcore.Dict)
	if !ok {
		return name
	}
	if value, ok := spec.TextValue("UF"); ok && value != "" {
		name = value
	} else if value, ok := spec.TextValue("F"); ok && value != "" {
		name = value
	}
	return name
}

type actionScanResult struct {
	hasOpenAction  bool
	hasAA          bool
	aaCount        int
	jsCount        int
	formFieldCount int
	jsLocations    map[string]bool
	jsRefs         map[int]bool
	warnings       []InspectionWarning
}

func newActionScanResult() *actionScanResult {
	return &actionScanResult{
		jsLocations: make(map[string]bool),
		jsRefs:      make(map[int]bool),
	}
}

func (r *actionScanResult) addWarning(code InspectionWarningCode, message string) {
	if len(r.warnings) >= maxInspectionWarnings {
		return
	}
	r.warnings = append(r.warnings, InspectionWarning{
		Code:    code,
		Message: truncateWarningText(message),
	})
}

func (r *actionScanResult) addLocation(location string) {
	if location != "" {
		r.jsLocations[location] = true
	}
}

func (r *actionScanResult) sortedLocations() []string {
	if len(r.jsLocations) == 0 {
		return nil
	}
	out := make([]string, 0, len(r.jsLocations))
	for location := range r.jsLocations {
		out = append(out, location)
	}
	sort.Strings(out)
	return out
}

func (d *Document) scanDocumentActions() *actionScanResult {
	res := newActionScanResult()
	if d == nil || d.file == nil || d.catalog == nil {
		return res
	}

	// Catalog OpenAction.
	if obj, ok := d.catalog.Get("OpenAction"); ok {
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			res.hasOpenAction = true
			res.addWarning(InspectionWarningActions, fmt.Sprintf("catalog OpenAction: %v", err))
		} else if !pdfcore.IsNull(resolved) {
			res.hasOpenAction = true
			if count := d.countJSActions(obj, 0, res.jsRefs); count > 0 {
				res.jsCount += count
				res.addLocation("catalog/OpenAction")
			}
		}
	}

	// Catalog additional actions.
	d.scanAdditionalActions(d.catalog, "catalog/AA", res)

	// Catalog Names/JavaScript name tree.
	if namesObj, ok := d.catalog.Get("Names"); ok {
		resolved, err := d.file.Resolve(namesObj)
		if err != nil {
			res.addWarning(InspectionWarningActions, fmt.Sprintf("catalog Names: %v", err))
		} else if names, ok := resolved.(pdfcore.Dict); ok {
			if jsObj, ok := names.Get("JavaScript"); ok && !pdfcore.IsNull(jsObj) {
				count, err := d.scanJavaScriptNameTree(jsObj, res.jsRefs)
				if err != nil {
					res.addWarning(InspectionWarningActions, fmt.Sprintf("Names/JavaScript: %v", err))
					count = 1
				}
				if count > 0 {
					res.jsCount += count
					res.addLocation("catalog/Names/JavaScript")
				}
			}
		}
	}

	// Page actions and annotation actions.
	for pageIndex, page := range d.pages {
		d.scanAdditionalActions(page.Dict, fmt.Sprintf("page %d/AA", pageIndex+1), res)
		obj, ok := page.Dict.Get("Annots")
		if !ok {
			continue
		}
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			res.addWarning(InspectionWarningAnnotations, fmt.Sprintf("page %d annotations: %v", pageIndex+1, err))
			continue
		}
		if pdfcore.IsNull(resolved) {
			continue
		}
		arr, ok := resolved.(pdfcore.Array)
		if !ok {
			continue
		}
		for annotIndex, item := range arr {
			resolvedItem, err := d.file.Resolve(item)
			if err != nil {
				res.addWarning(InspectionWarningAnnotations,
					fmt.Sprintf("page %d annotation %d: %v", pageIndex+1, annotIndex+1, err))
				continue
			}
			annot, ok := resolvedItem.(pdfcore.Dict)
			if !ok {
				continue
			}
			location := fmt.Sprintf("page %d/annotation %d", pageIndex+1, annotIndex+1)
			d.scanActionEntry(annot, "A", location+"/A", res)
			d.scanAdditionalActions(annot, location+"/AA", res)
		}
	}

	// AcroForm and its fields.
	if acroObj, ok := d.catalog.Get("AcroForm"); ok {
		resolved, err := d.file.Resolve(acroObj)
		if err != nil {
			res.addWarning(InspectionWarningForms, fmt.Sprintf("AcroForm: %v", err))
		} else if acroForm, ok := resolved.(pdfcore.Dict); ok {
			d.scanAdditionalActions(acroForm, "acroform/AA", res)
			count, warnings := d.scanFormFields(acroForm, res, nil)
			res.formFieldCount = count
			for _, warning := range warnings {
				res.addWarning(warning.Code, warning.Message)
			}
		}
	}
	return res
}

func (d *Document) scanActionEntry(dict pdfcore.Dict, key, location string, res *actionScanResult) {
	obj, ok := dict.Get(key)
	if !ok || pdfcore.IsNull(obj) {
		return
	}
	if count := d.countJSActions(obj, 0, res.jsRefs); count > 0 {
		res.jsCount += count
		res.addLocation(location)
	}
}

func (d *Document) scanAdditionalActions(dict pdfcore.Dict, location string, res *actionScanResult) {
	obj, ok := dict.Get("AA")
	if !ok || pdfcore.IsNull(obj) {
		return
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		res.hasAA = true
		res.addWarning(InspectionWarningActions, fmt.Sprintf("%s: %v", location, err))
		return
	}
	if pdfcore.IsNull(resolved) {
		return
	}
	actions, ok := resolved.(pdfcore.Dict)
	if !ok {
		res.hasAA = true
		res.addWarning(InspectionWarningActions, fmt.Sprintf("%s is not a dictionary", location))
		return
	}
	res.hasAA = true
	res.aaCount++
	found := false
	for _, key := range sortedDictKeys(actions) {
		count := d.countJSActions(actions[key], 0, res.jsRefs)
		if count > 0 {
			res.jsCount += count
			found = true
		}
	}
	if found {
		res.addLocation(location)
	}
}

func (d *Document) countJSActions(obj pdfcore.Object, depth int, refs map[int]bool) int {
	if obj == nil || depth > 16 {
		return 0
	}
	refNum := 0
	if ref, ok := obj.(pdfcore.Ref); ok {
		refNum = ref.Num
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return 0
	}
	switch value := resolved.(type) {
	case pdfcore.Array:
		total := 0
		limit := len(value)
		if limit > 1024 {
			limit = 1024
		}
		for i := 0; i < limit; i++ {
			total += d.countJSActions(value[i], depth+1, refs)
		}
		return total
	case pdfcore.Dict:
		count := 0
		subtype, _ := value.NameValue("S")
		hasJSKey := false
		if jsObj, ok := value.Get("JS"); ok && !pdfcore.IsNull(jsObj) {
			hasJSKey = true
		}
		if subtype == "JavaScript" || hasJSKey {
			count++
			if refs != nil && refNum > 0 {
				refs[refNum] = true
			}
		}
		if next, ok := value.Get("Next"); ok {
			count += d.countJSActions(next, depth+1, refs)
		}
		return count
	default:
		return 0
	}
}

const (
	maxJavaScriptTreeNodes   = 1024
	maxJavaScriptTreeEntries = 10_000
	maxJavaScriptTreeDepth   = 32
)

func (d *Document) scanJavaScriptNameTree(rootObj pdfcore.Object, refs map[int]bool) (int, error) {
	visited := make(map[int]bool)
	nodes := 0
	entries := 0
	var walk func(obj pdfcore.Object, depth int) error
	walk = func(obj pdfcore.Object, depth int) error {
		if depth > maxJavaScriptTreeDepth {
			return fmt.Errorf("name tree is too deep")
		}
		if nodes >= maxJavaScriptTreeNodes {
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
		if namesObj, ok := node.Get("Names"); ok {
			resolvedNames, err := d.file.Resolve(namesObj)
			if err != nil {
				return err
			}
			if names, ok := resolvedNames.(pdfcore.Array); ok {
				for i := 0; i+1 < len(names); i += 2 {
					if entries >= maxJavaScriptTreeEntries {
						return fmt.Errorf("too many JavaScript entries")
					}
					entries++
					if count := d.countJSActions(names[i+1], 0, refs); count > 0 {
						entries += count - 1
					}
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
		return entries, err
	}
	return entries, nil
}

type formScanWarning struct {
	Code    InspectionWarningCode
	Message string
}

func (d *Document) scanFormFields(acroForm pdfcore.Dict, actions *actionScanResult, refs map[int]bool) (int, []formScanWarning) {
	fieldsObj, ok := acroForm.Get("Fields")
	if !ok {
		return 0, nil
	}
	resolvedFields, err := d.file.Resolve(fieldsObj)
	if err != nil {
		return 0, []formScanWarning{{Code: InspectionWarningForms, Message: fmt.Sprintf("AcroForm Fields: %v", err)}}
	}
	fields, ok := resolvedFields.(pdfcore.Array)
	if !ok {
		if pdfcore.IsNull(resolvedFields) {
			return 0, nil
		}
		return 0, []formScanWarning{{Code: InspectionWarningForms, Message: "AcroForm Fields is not an array"}}
	}
	visited := make(map[int]bool)
	count := 0
	var warnings []formScanWarning
	addWarning := func(format string, args ...any) {
		if len(warnings) >= maxInspectionWarnings {
			return
		}
		warnings = append(warnings, formScanWarning{
			Code:    InspectionWarningForms,
			Message: truncateWarningText(fmt.Sprintf(format, args...)),
		})
	}
	var walk func(obj pdfcore.Object, parentName, inheritedFT string, depth int)
	walk = func(obj pdfcore.Object, parentName, inheritedFT string, depth int) {
		if depth > 64 {
			addWarning("AcroForm field tree is too deep")
			return
		}
		refNum := 0
		if ref, ok := obj.(pdfcore.Ref); ok {
			refNum = ref.Num
			if refs != nil && refNum > 0 {
				refs[refNum] = true
			}
			if visited[refNum] {
				return
			}
			visited[refNum] = true
		}
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			addWarning("field reference: %v", err)
			return
		}
		dict, ok := resolved.(pdfcore.Dict)
		if !ok {
			return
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
		if value, ok := dict.NameValue("FT"); ok {
			ft = value
		}
		location := "acroform/field"
		if name != "" {
			location += ":" + name
		}
		if actions != nil {
			d.scanActionEntry(dict, "A", location+"/A", actions)
			d.scanAdditionalActions(dict, location+"/AA", actions)
		}
		kidsObj, ok := dict.Get("Kids")
		var childFields []pdfcore.Object
		hasChildFields := false
		if ok {
			resolvedKids, err := d.file.Resolve(kidsObj)
			if err != nil {
				addWarning("field kids: %v", err)
			} else if kids, ok := resolvedKids.(pdfcore.Array); ok {
				for kidIndex, kid := range kids {
					if ref, ok := kid.(pdfcore.Ref); ok && refs != nil && ref.Num > 0 {
						refs[ref.Num] = true
					}
					kidResolved, err := d.file.Resolve(kid)
					if err != nil {
						addWarning("field kid %d: %v", kidIndex+1, err)
						continue
					}
					kidDict, ok := kidResolved.(pdfcore.Dict)
					if !ok {
						continue
					}
					_, hasT := kidDict.Get("T")
					_, hasKids := kidDict.Get("Kids")
					kidSubtype, _ := kidDict.NameValue("Subtype")
					if hasT || (hasKids && kidSubtype != "Widget") {
						hasChildFields = true
						childFields = append(childFields, kid)
						continue
					}
					if actions != nil {
						d.scanActionEntry(kidDict, "A", fmt.Sprintf("%s/widget %d/A", location, kidIndex+1), actions)
						d.scanAdditionalActions(kidDict, fmt.Sprintf("%s/widget %d/AA", location, kidIndex+1), actions)
					}
				}
			}
		}
		if hasChildFields {
			for _, kid := range childFields {
				walk(kid, name, ft, depth+1)
			}
			return
		}
		if ft == "" {
			return
		}
		count++
		_ = refNum
	}
	for _, field := range fields {
		walk(field, "", "", 0)
	}
	return count, warnings
}
