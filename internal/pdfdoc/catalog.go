package pdfdoc

import (
	"errors"
	"fmt"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// operationCarry accumulates catalog structures while pages are copied from
// one or more source documents into a new destination document.
type operationCarry struct {
	out           *Document
	report        OperationReport
	docIndex      int
	pageCount     int
	multiDoc      bool
	blockedRef    pdfcore.Ref
	embedded      []nameTreeEntry
	embeddedNames map[string]bool
	embeddedKeys  map[string]bool
	destsTree     []nameTreeEntry
	usedDestNames map[string]bool
	catalogDests  pdfcore.Dict
	jsEntries     []nameTreeEntry
	usedJS        map[string]bool
	otherTrees    map[string][]nameTreeEntry
	usedOther     map[string]map[string]bool
	outlineNodes  []*outlineOut
	pageLabels    []PageLabelRange
	// output intents state
	outputIntentKept        bool
	outputIntentFingerprint string
	// forms state
	forms acroFormState
}

func newOperationCarry(out *Document, operation string) *operationCarry {
	op := &operationCarry{
		out:           out,
		report:        OperationReport{Operation: operation},
		embeddedNames: make(map[string]bool),
		embeddedKeys:  make(map[string]bool),
		usedDestNames: make(map[string]bool),
		catalogDests:  make(pdfcore.Dict),
		usedJS:        make(map[string]bool),
		otherTrees:    make(map[string][]nameTreeEntry),
		usedOther:     make(map[string]map[string]bool),
	}
	op.forms.init(out)
	return op
}

func (op *operationCarry) setDocsCount(count int) {
	op.multiDoc = count > 1
}

func (op *operationCarry) prefix() string {
	if !op.multiDoc {
		return ""
	}
	return fmt.Sprintf("document %d: ", op.docIndex+1)
}

func (op *operationCarry) nextDocIndex(index int) {
	op.docIndex = index
	op.forms.docIndex = index
}

// carryContext carries one source document into the output document using a
// dedicated importer and page mapping.
type carryContext struct {
	op              *operationCarry
	src             *Document
	dst             *Document
	im              *importer
	docIndex        int
	pageOffset      int
	pageMap         map[int]int // old one-based page number -> global new page number (0 dropped)
	pageRefMap      map[int]pdfcore.Ref
	oldPageRefToNum map[int]int
	selectedOld     []int
	newPageRefs     []pdfcore.Ref
	newPageRefSet   map[int]bool
	blockedRef      pdfcore.Ref
	label           string
	destNameMap     map[string]string
	droppedDest     map[string]bool
	actionCache     map[refKey]actionCopyEntry
	actionProgress  map[refKey]bool
	fixedActions    map[int]actionFixResult
	droppedAnn      int
	destPreserved   int
	destDropped     int
}

type actionCopyEntry struct {
	obj  pdfcore.Object
	keep bool
}

type actionFixResult struct {
	obj     pdfcore.Object
	keep    bool
	changed bool
}

func (c *carryContext) prefix() string { return c.label }

// preparePages reserves destination object numbers for the selected source
// pages, registers every source page (kept or dropped) in the importer so that
// references inside annotations and catalog structures are remapped without
// dragging dropped pages or importing duplicates, then imports the page
// dictionaries.
func (op *operationCarry) preparePages(src *Document, selected []int) (*carryContext, error) {
	dst := op.out
	im := newImporter(dst.file, src.file)
	ctx := &carryContext{
		op:              op,
		src:             src,
		dst:             dst,
		im:              im,
		docIndex:        op.docIndex,
		pageOffset:      op.pageCount,
		pageMap:         make(map[int]int, len(src.pages)),
		pageRefMap:      make(map[int]pdfcore.Ref),
		oldPageRefToNum: make(map[int]int, len(src.pages)),
		selectedOld:     append([]int(nil), selected...),
		newPageRefSet:   make(map[int]bool, len(selected)),
		label:           op.prefix(),
		actionCache:     make(map[refKey]actionCopyEntry),
		actionProgress:  make(map[refKey]bool),
		fixedActions:    make(map[int]actionFixResult),
	}
	for i, page := range src.pages {
		ctx.oldPageRefToNum[page.Ref.Num] = i + 1
		ctx.pageMap[i+1] = 0
	}
	if op.blockedRef.Num == 0 {
		op.blockedRef = dst.file.AddObject(pdfcore.Null{})
	}
	ctx.blockedRef = op.blockedRef
	newRefs := make([]pdfcore.Ref, 0, len(selected))
	for _, oldNum := range selected {
		if oldNum < 1 || oldNum > len(src.pages) {
			return nil, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, oldNum, len(src.pages))
		}
		if ctx.pageMap[oldNum] != 0 {
			return nil, fmt.Errorf("%w: duplicate page %d", ErrInvalidPage, oldNum)
		}
		page := src.pages[oldNum-1]
		newRef := dst.file.Reserve()
		im.remap[refKey{num: page.Ref.Num, gen: page.Ref.Gen}] = newRef
		ctx.pageRefMap[page.Ref.Num] = newRef
		ctx.newPageRefSet[newRef.Num] = true
		ctx.pageMap[oldNum] = ctx.pageOffset + len(newRefs) + 1
		newRefs = append(newRefs, newRef)
	}
	for i, page := range src.pages {
		oldNum := i + 1
		if ctx.pageMap[oldNum] != 0 {
			continue
		}
		key := refKey{num: page.Ref.Num, gen: page.Ref.Gen}
		if _, exists := im.remap[key]; !exists {
			im.remap[key] = op.blockedRef
		}
	}
	for i, oldNum := range selected {
		if err := importPageInto(im, src.pages[oldNum-1], newRefs[i]); err != nil {
			return nil, err
		}
	}
	ctx.newPageRefs = newRefs
	op.pageCount += len(newRefs)
	return ctx, nil
}

// importPageInto imports a page dictionary into a pre-reserved destination
// reference.
func importPageInto(im *importer, page *Page, newRef pdfcore.Ref) error {
	dict := page.Dict.Clone()
	delete(dict, "Parent")
	dict["Type"] = pdfcore.Name("Page")
	dict["MediaBox"] = page.MediaBox.Array()
	if page.HasCropBox {
		dict["CropBox"] = page.CropBox.Array()
	} else {
		delete(dict, "CropBox")
	}
	if page.Rotation != 0 {
		dict["Rotate"] = pdfcore.Int(page.Rotation)
	} else {
		delete(dict, "Rotate")
	}
	if page.ResourcesRef != nil {
		dict["Resources"] = *page.ResourcesRef
	} else if page.Resources != nil {
		dict["Resources"] = page.Resources
	} else {
		delete(dict, "Resources")
	}
	imported, err := im.importObject(dict)
	if err != nil {
		return err
	}
	importedDict, ok := imported.(pdfcore.Dict)
	if !ok {
		return errors.New("pdfdoc: imported page is not a dictionary")
	}
	im.dst.SetObject(newRef.Num, importedDict)
	return nil
}

func (c *carryContext) destTargetPage(obj pdfcore.Object, depth int) (int, bool) {
	if obj == nil || depth > 16 {
		return 0, false
	}
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		return 0, false
	}
	switch v := resolved.(type) {
	case pdfcore.Array:
		if len(v) == 0 {
			return 0, false
		}
		switch first := v[0].(type) {
		case pdfcore.Ref:
			if page, ok := c.oldPageRefToNum[first.Num]; ok {
				return page, true
			}
		case pdfcore.Int:
			page := int(first)
			if page >= 1 && page <= c.src.PageCount() {
				return page, true
			}
		case pdfcore.Real:
			if page, ok := pdfcore.IsInteger(first); ok && page >= 1 && page <= int64(c.src.PageCount()) {
				return int(page), true
			}
		}
		return 0, false
	case pdfcore.Dict:
		if d, ok := v.Get("D"); ok {
			return c.destTargetPage(d, depth+1)
		}
		return 0, false
	case pdfcore.Name:
		if value, ok := c.src.lookupNamedDestinationValue(string(v)); ok {
			return c.destTargetPage(value, depth+1)
		}
		return 0, false
	case pdfcore.String:
		if value, ok := c.src.lookupNamedDestinationValue(pdfcore.DecodeTextString(v.Value)); ok {
			return c.destTargetPage(value, depth+1)
		}
		return 0, false
	}
	return 0, false
}

func (c *carryContext) actionTarget(obj pdfcore.Object, depth int) (page int, pageBased, isGoTo bool) {
	if obj == nil || depth > 16 {
		return 0, false, false
	}
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		return 0, false, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return 0, false, false
	}
	subtype, _ := dict.NameValue("S")
	if subtype != "GoTo" {
		return 0, false, false
	}
	dest, ok := dict.Get("D")
	if !ok {
		return 0, false, true
	}
	page, pageBased = c.destTargetPage(dest, depth+1)
	return page, pageBased, true
}

func (c *carryContext) rewriteDestCross(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if depth > 16 {
		return nil, false, errors.New("destination nesting is too deep")
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		resolved, err := c.src.file.GetObject(ref.Num)
		if err != nil {
			return nil, false, err
		}
		return c.rewriteDestValueCross(resolved, depth+1)
	}
	return c.rewriteDestValueCross(obj, depth)
}

func (c *carryContext) rewriteDestValueCross(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		if len(v) == 0 {
			imported, err := c.im.importObject(v)
			return imported, err == nil, err
		}
		var newFirst pdfcore.Object
		keep := true
		switch first := v[0].(type) {
		case pdfcore.Ref:
			if page, ok := c.oldPageRefToNum[first.Num]; ok {
				if c.pageMap[page] == 0 {
					keep = false
				} else if mapped, ok := c.pageRefMap[first.Num]; ok {
					newFirst = mapped
				} else {
					newFirst = first
				}
			} else {
				imported, err := c.im.importObject(first)
				if err != nil {
					return nil, false, err
				}
				newFirst = imported
			}
		case pdfcore.Int:
			oldPage := int(first)
			if mapped, ok := c.pageMap[oldPage]; ok {
				if mapped == 0 {
					keep = false
				} else {
					newFirst = pdfcore.Int(mapped)
				}
			} else if oldPage >= 1 && oldPage <= c.src.PageCount() {
				keep = false
			} else {
				newFirst = first
			}
		default:
			imported, err := c.im.importObject(first)
			if err != nil {
				return nil, false, err
			}
			newFirst = imported
		}
		if !keep {
			return nil, false, nil
		}
		out := make(pdfcore.Array, len(v))
		out[0] = newFirst
		for i := 1; i < len(v); i++ {
			imported, err := c.im.importObject(v[i])
			if err != nil {
				return nil, false, err
			}
			out[i] = imported
		}
		return out, true, nil
	case pdfcore.Dict:
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			if key == "D" {
				nd, keep, err := c.rewriteDestCross(v[key], depth+1)
				if err != nil {
					return nil, false, err
				}
				if !keep {
					return nil, false, nil
				}
				out[key] = nd
				continue
			}
			imported, err := c.im.importObject(v[key])
			if err != nil {
				return nil, false, err
			}
			out[key] = imported
		}
		return out, true, nil
	case pdfcore.Name:
		name := string(v)
		if c.droppedDest[name] {
			return nil, false, nil
		}
		if mapped, ok := c.destNameMap[name]; ok && mapped != name {
			return pdfcore.Name(mapped), true, nil
		}
		return v, true, nil
	case pdfcore.String:
		name := pdfcore.DecodeTextString(v.Value)
		if c.droppedDest[name] {
			return nil, false, nil
		}
		if mapped, ok := c.destNameMap[name]; ok && mapped != name {
			return pdfcore.EncodeTextString(mapped), true, nil
		}
		return pdfcore.String{Value: append([]byte(nil), v.Value...), Hex: v.Hex}, true, nil
	default:
		imported, err := c.im.importObject(obj)
		if err != nil {
			return nil, false, err
		}
		return imported, true, nil
	}
}

func (c *carryContext) copyAction(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if obj == nil {
		return nil, true, nil
	}
	if depth > 16 {
		return nil, false, errors.New("action chain is too deep")
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		key := refKey{num: ref.Num, gen: ref.Gen}
		if entry, ok := c.actionCache[key]; ok {
			return entry.obj, entry.keep, nil
		}
		if c.actionProgress[key] {
			return nil, false, nil
		}
		c.actionProgress[key] = true
		resolved, err := c.src.file.GetObject(ref.Num)
		if err != nil {
			delete(c.actionProgress, key)
			return nil, false, err
		}
		transformed, keep, err := c.transformActionValue(resolved, depth+1)
		delete(c.actionProgress, key)
		if err != nil || !keep {
			c.actionCache[key] = actionCopyEntry{keep: false}
			return nil, false, err
		}
		newRef := c.dst.file.AddObject(transformed)
		c.actionCache[key] = actionCopyEntry{obj: newRef, keep: true}
		return newRef, true, nil
	}
	return c.transformActionValue(obj, depth)
}

func (c *carryContext) transformActionValue(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if ref, ok := obj.(pdfcore.Ref); ok {
		return c.copyAction(ref, depth+1)
	}
	switch v := obj.(type) {
	case pdfcore.Dict:
		subtype, _ := v.NameValue("S")
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			switch key {
			case "D":
				if subtype == "GoTo" {
					nd, keep, err := c.rewriteDestCross(v[key], depth+1)
					if err != nil {
						return nil, false, err
					}
					if !keep {
						return nil, false, nil
					}
					out[key] = nd
					continue
				}
				imported, err := c.im.importObject(v[key])
				if err != nil {
					return nil, false, err
				}
				out[key] = imported
			case "Next":
				next, err := c.copyNextActions(v[key], depth+1)
				if err != nil {
					return nil, false, err
				}
				if next != nil {
					out[key] = next
				}
			default:
				imported, err := c.im.importObject(v[key])
				if err != nil {
					return nil, false, err
				}
				out[key] = imported
			}
		}
		return out, true, nil
	case pdfcore.Array:
		var out pdfcore.Array
		for _, item := range v {
			na, keep, err := c.copyAction(item, depth+1)
			if err != nil {
				return nil, false, err
			}
			if keep && na != nil {
				out = append(out, na)
			}
		}
		if len(out) == 0 {
			return nil, false, nil
		}
		return out, true, nil
	default:
		imported, err := c.im.importObject(obj)
		if err != nil {
			return nil, false, err
		}
		return imported, true, nil
	}
}

func (c *carryContext) copyNextActions(obj pdfcore.Object, depth int) (pdfcore.Object, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		var out pdfcore.Array
		for _, item := range v {
			na, keep, err := c.copyAction(item, depth+1)
			if err != nil {
				return nil, err
			}
			if keep && na != nil {
				out = append(out, na)
			}
		}
		if len(out) == 0 {
			return nil, nil
		}
		return out, nil
	default:
		na, keep, err := c.copyAction(obj, depth+1)
		if err != nil {
			return nil, err
		}
		if !keep || na == nil {
			return nil, nil
		}
		return na, nil
	}
}

func (c *carryContext) copyOpenAction(obj pdfcore.Object) (pdfcore.Object, bool, error) {
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		return nil, false, err
	}
	if pdfcore.IsNull(resolved) {
		return nil, false, nil
	}
	if dict, ok := resolved.(pdfcore.Dict); ok {
		if _, hasS := dict.Get("S"); hasS {
			return c.copyAction(obj, 0)
		}
		return c.rewriteDestCross(obj, 0)
	}
	switch resolved.(type) {
	case pdfcore.Array, pdfcore.Name, pdfcore.String:
		return c.rewriteDestCross(obj, 0)
	default:
		imported, err := c.im.importObject(obj)
		if err != nil {
			return nil, false, err
		}
		return imported, true, nil
	}
}

func (c *carryContext) copyAACross(obj pdfcore.Object) (pdfcore.Object, bool, error) {
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		return nil, false, err
	}
	if pdfcore.IsNull(resolved) {
		return nil, false, nil
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		imported, err := c.im.importObject(obj)
		if err != nil {
			return nil, false, err
		}
		return imported, true, nil
	}
	out := make(pdfcore.Dict, len(dict))
	dropped := 0
	for _, key := range sortedDictKeys(dict) {
		na, keep, err := c.copyAction(dict[key], 1)
		if err != nil {
			return nil, false, err
		}
		if !keep || na == nil {
			dropped++
			continue
		}
		out[key] = na
	}
	if dropped > 0 {
		c.op.report.warn(OperationWarningActions, "%sdropped %d additional action(s) whose destination page was removed", c.prefix(), dropped)
	}
	if len(out) == 0 {
		return nil, false, nil
	}
	return out, true, nil
}

func (c *carryContext) prepareDestinations() {
	names, err := c.src.namedDestinationNames()
	if err != nil {
		c.op.report.warn(OperationWarningDestinations, "%scould not enumerate named destinations: %v", c.prefix(), err)
		names = nil
	}
	c.destNameMap = make(map[string]string)
	c.droppedDest = make(map[string]bool)
	for _, name := range names {
		value, found := c.src.lookupNamedDestinationValue(name)
		if found {
			page, pageBased := c.destTargetPage(value, 0)
			if pageBased && page > 0 && c.pageMap[page] == 0 {
				c.droppedDest[name] = true
				c.destDropped++
				continue
			}
		}
		mapped := name
		if c.op.usedDestNames[mapped] {
			mapped = uniqueSuffixedName(name, c.op.usedDestNames)
			c.op.report.warn(OperationWarningDestinations, "%srenamed colliding named destination %q to %q", c.prefix(), name, mapped)
		}
		c.op.usedDestNames[mapped] = true
		c.destNameMap[name] = mapped
	}
}

func (c *carryContext) destOutputName(oldName string) (string, bool) {
	if c.droppedDest[oldName] {
		return "", false
	}
	if mapped, ok := c.destNameMap[oldName]; ok {
		return mapped, true
	}
	mapped := oldName
	if c.op.usedDestNames[mapped] {
		mapped = uniqueSuffixedName(oldName, c.op.usedDestNames)
	}
	c.op.usedDestNames[mapped] = true
	c.destNameMap[oldName] = mapped
	return mapped, true
}

func (c *carryContext) carryNames() error {
	// Embedded files.
	entries, err := c.src.embeddedFileEntries()
	if err != nil {
		c.op.report.warn(OperationWarningAttachments, "%sembedded files dropped: %v", c.prefix(), err)
		c.op.report.drop("attachments")
	} else if len(entries) > 0 {
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
		preserved := 0
		dropped := 0
		for _, entry := range entries {
			display := c.src.attachmentDisplayName(entry)
			if display == "" {
				display = entry.name
			}
			key := entry.name
			if key == "" {
				key = display
			}
			collision := c.op.embeddedNames[display] || c.op.embeddedKeys[key]
			newName := display
			if collision {
				newName = uniqueAttachmentName(display, c.op.embeddedNames, c.op.embeddedKeys)
				key = newName
				display = newName
			}
			copied, err := c.im.importObject(entry.spec)
			if err != nil {
				c.op.report.warn(OperationWarningAttachments, "%sattachment %q dropped: %v", c.prefix(), entry.name, err)
				dropped++
				continue
			}
			if ref, ok := copied.(pdfcore.Ref); ok && ref.Num == c.blockedRef.Num {
				dropped++
				continue
			}
			if collision {
				copied, err = c.renameAttachmentSpec(copied, newName)
				if err != nil {
					c.op.report.warn(OperationWarningAttachments, "%sattachment %q dropped: %v", c.prefix(), entry.name, err)
					dropped++
					continue
				}
				c.op.report.warn(OperationWarningAttachments, "%srenamed duplicate attachment %q to %q", c.prefix(), entry.name, newName)
			}
			c.op.embeddedNames[display] = true
			c.op.embeddedKeys[key] = true
			c.op.embedded = append(c.op.embedded, nameTreeEntry{key: key, value: copied})
			preserved++
		}
		if preserved > 0 {
			c.op.report.preserve("attachments")
		}
		if dropped > 0 {
			c.op.report.warn(OperationWarningAttachments, "%sdropped %d attachment(s)", c.prefix(), dropped)
		}
		if preserved == 0 && len(entries) > 0 {
			c.op.report.drop("attachments")
		}
	}

	namesDict, _ := c.resolveSourceNames()
	for _, key := range sortedDictKeys(namesDict) {
		value := namesDict[key]
		switch key {
		case "EmbeddedFiles":
			continue
		case "Dests":
			entries, err := c.src.collectNameTree(value)
			if err != nil {
				c.op.report.warn(OperationWarningDestinations, "%sDests name tree dropped: %v", c.prefix(), err)
				continue
			}
			sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
			for _, entry := range entries {
				newKey, keep := c.destOutputName(entry.key)
				if !keep {
					continue
				}
				nd, kept, err := c.rewriteDestCross(entry.value, 0)
				if err != nil {
					c.op.report.warn(OperationWarningDestinations, "%sdestination %q dropped: %v", c.prefix(), entry.key, err)
					continue
				}
				if !kept {
					continue
				}
				c.op.destsTree = append(c.op.destsTree, nameTreeEntry{key: newKey, value: nd})
				c.destPreserved++
			}
		case "JavaScript":
			entries, err := c.src.collectNameTree(value)
			if err != nil {
				c.op.report.warn(OperationWarningNames, "%sJavaScript name tree dropped: %v", c.prefix(), err)
				continue
			}
			sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
			for _, entry := range entries {
				copied, err := c.im.importObject(entry.value)
				if err != nil {
					c.op.report.warn(OperationWarningNames, "%sJavaScript %q dropped: %v", c.prefix(), entry.key, err)
					continue
				}
				if ref, ok := copied.(pdfcore.Ref); ok && ref.Num == c.blockedRef.Num {
					continue
				}
				newKey := entry.key
				if c.op.usedJS[newKey] {
					newKey = uniqueSuffixedName(entry.key, c.op.usedJS)
					c.op.report.warn(OperationWarningNames, "%srenamed colliding JavaScript name %q to %q", c.prefix(), entry.key, newKey)
				}
				c.op.usedJS[newKey] = true
				c.op.jsEntries = append(c.op.jsEntries, nameTreeEntry{key: newKey, value: copied})
				c.op.report.preserve("javascript")
			}
		default:
			entries, err := c.src.collectNameTree(value)
			if err != nil {
				c.op.report.warn(OperationWarningNames, "%sNames/%s tree dropped: %v", c.prefix(), key, err)
				c.op.report.drop("names")
				continue
			}
			used := c.op.usedOther[key]
			if used == nil {
				used = make(map[string]bool)
				c.op.usedOther[key] = used
			}
			sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
			for _, entry := range entries {
				copied, err := c.im.importObject(entry.value)
				if err != nil {
					c.op.report.warn(OperationWarningNames, "%sNames/%s entry %q dropped: %v", c.prefix(), key, entry.key, err)
					continue
				}
				if ref, ok := copied.(pdfcore.Ref); ok && ref.Num == c.blockedRef.Num {
					continue
				}
				newKey := entry.key
				if used[newKey] {
					newKey = uniqueSuffixedName(entry.key, used)
					c.op.report.warn(OperationWarningNames, "%srenamed colliding Names/%s key %q to %q", c.prefix(), key, entry.key, newKey)
				}
				used[newKey] = true
				c.op.otherTrees[key] = append(c.op.otherTrees[key], nameTreeEntry{key: newKey, value: copied})
				c.op.report.preserve("names")
			}
		}
	}

	// Catalog /Dests dictionary.
	if destsObj, ok := c.src.catalog.Get("Dests"); ok {
		resolved, err := c.src.file.Resolve(destsObj)
		if err != nil {
			c.op.report.warn(OperationWarningDestinations, "%scatalog Dests dropped: %v", c.prefix(), err)
		} else if dests, ok := resolved.(pdfcore.Dict); ok {
			for _, oldName := range sortedDictKeys(dests) {
				newName, keep := c.destOutputName(oldName)
				if !keep {
					continue
				}
				nd, kept, err := c.rewriteDestCross(dests[oldName], 0)
				if err != nil {
					c.op.report.warn(OperationWarningDestinations, "%sdestination %q dropped: %v", c.prefix(), oldName, err)
					continue
				}
				if !kept {
					continue
				}
				c.op.catalogDests[newName] = nd
				c.destPreserved++
			}
		} else if !pdfcore.IsNull(resolved) {
			c.op.report.warn(OperationWarningDestinations, "%scatalog Dests is not a dictionary and was dropped", c.prefix())
		}
	}
	if c.destPreserved > 0 {
		c.op.report.preserve("destinations")
	}
	if c.destDropped > 0 {
		c.op.report.warn(OperationWarningDestinations, "%sdropped %d named destination(s) whose target page was removed", c.prefix(), c.destDropped)
	}
	return nil
}

func (c *carryContext) resolveSourceNames() (pdfcore.Dict, bool) {
	obj, ok := c.src.catalog.Get("Names")
	if !ok {
		return nil, false
	}
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		c.op.report.warn(OperationWarningNames, "%scatalog Names dropped: %v", c.prefix(), err)
		return nil, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, false
	}
	return dict, true
}

func (c *carryContext) renameAttachmentSpec(obj pdfcore.Object, newName string) (pdfcore.Object, error) {
	apply := func(dict pdfcore.Dict) pdfcore.Dict {
		clone := dict.Clone()
		encoded := pdfcore.EncodeTextString(newName)
		clone["F"] = encoded
		clone["UF"] = encoded
		return clone
	}
	switch v := obj.(type) {
	case pdfcore.Ref:
		resolved, err := c.dst.file.GetObject(v.Num)
		if err != nil {
			return obj, err
		}
		dict, ok := resolved.(pdfcore.Dict)
		if !ok {
			return obj, nil
		}
		c.dst.file.SetObject(v.Num, apply(dict))
		return v, nil
	case pdfcore.Dict:
		return apply(v), nil
	default:
		return obj, nil
	}
}

type outlineNode struct {
	ref      pdfcore.Ref
	dict     pdfcore.Dict
	children []*outlineNode
}

type outlineOut struct {
	dict     pdfcore.Dict
	children []*outlineOut
	open     bool
}

func (d *Document) readOutlineNodes() ([]*outlineNode, error) {
	obj, ok := d.catalog.Get("Outlines")
	if !ok {
		return nil, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	if pdfcore.IsNull(resolved) {
		return nil, nil
	}
	root, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, errors.New("outline root is not a dictionary")
	}
	firstObj, ok := root.Get("First")
	if !ok {
		return nil, nil
	}
	visited := make(map[int]bool)
	total := 0
	var read func(obj pdfcore.Object, depth int) ([]*outlineNode, error)
	read = func(obj pdfcore.Object, depth int) ([]*outlineNode, error) {
		if depth > 64 {
			return nil, errors.New("outline tree is too deep")
		}
		var out []*outlineNode
		current := obj
		for current != nil {
			if total >= 10000 {
				return out, errors.New("outline tree is too large")
			}
			var itemRef pdfcore.Ref
			var itemDict pdfcore.Dict
			switch v := current.(type) {
			case pdfcore.Ref:
				if visited[v.Num] {
					return out, nil
				}
				visited[v.Num] = true
				got, err := d.file.GetObject(v.Num)
				if err != nil {
					return out, err
				}
				resolvedItem, err := d.file.Resolve(got)
				if err != nil {
					return out, err
				}
				dict, ok := resolvedItem.(pdfcore.Dict)
				if !ok {
					return out, nil
				}
				itemRef = v
				itemDict = dict
			case pdfcore.Dict:
				itemDict = v
			default:
				return out, nil
			}
			total++
			node := &outlineNode{ref: itemRef, dict: itemDict}
			if kidsObj, ok := itemDict.Get("First"); ok {
				kids, err := read(kidsObj, depth+1)
				node.children = kids
				out = append(out, node)
				if err != nil {
					return out, err
				}
				nextObj, hasNext := itemDict.Get("Next")
				if !hasNext || nextObj == nil {
					break
				}
				current = nextObj
				continue
			}
			out = append(out, node)
			nextObj, ok := itemDict.Get("Next")
			if !ok || nextObj == nil {
				break
			}
			current = nextObj
		}
		return out, nil
	}
	return read(firstObj, 0)
}

func (c *carryContext) carryOutlines() error {
	nodes, err := c.src.readOutlineNodes()
	if err != nil {
		c.op.report.warn(OperationWarningOutlines, "%soutline tree dropped: %v", c.prefix(), err)
		c.op.report.drop("outlines")
		return nil
	}
	if len(nodes) == 0 {
		return nil
	}
	dropped := 0
	kept := c.outlineNodesForOutput(nodes, &dropped)
	if len(kept) > 0 {
		c.op.outlineNodes = append(c.op.outlineNodes, kept...)
		c.op.report.preserve("outlines")
	}
	if dropped > 0 {
		c.op.report.warn(OperationWarningOutlines, "%sdropped %d outline entr%s whose target page was removed", c.prefix(), dropped, plural(dropped, "y", "ies"))
	}
	if len(kept) == 0 {
		c.op.report.drop("outlines")
	}
	return nil
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

func (c *carryContext) outlineNodesForOutput(nodes []*outlineNode, dropped *int) []*outlineOut {
	var out []*outlineOut
	for _, node := range nodes {
		var kids []*outlineOut
		for _, child := range node.children {
			kids = append(kids, c.outlineNodesForOutput([]*outlineNode{child}, dropped)...)
		}
		drop := false
		if dest, ok := node.dict.Get("Dest"); ok {
			if page, pageBased := c.destTargetPage(dest, 0); pageBased && page > 0 && c.pageMap[page] == 0 {
				drop = true
			}
		}
		if !drop {
			if act, ok := node.dict.Get("A"); ok {
				if page, pageBased, isGoTo := c.actionTarget(act, 0); isGoTo && pageBased && page > 0 && c.pageMap[page] == 0 {
					drop = true
				}
			}
		}
		if drop {
			*dropped++
			out = append(out, kids...)
			continue
		}
		newDict := make(pdfcore.Dict)
		keepNode := true
		for _, key := range sortedDictKeys(node.dict) {
			switch key {
			case "Parent", "Prev", "Next", "First", "Last", "Count":
				continue
			}
			switch key {
			case "Dest":
				nd, keep, err := c.rewriteDestCross(node.dict[key], 0)
				if err != nil {
					c.op.report.warn(OperationWarningOutlines, "%soutline destination dropped: %v", c.prefix(), err)
					keep = false
				}
				if !keep {
					keepNode = false
					break
				}
				newDict["Dest"] = nd
			case "A":
				na, keep, err := c.copyAction(node.dict[key], 0)
				if err != nil {
					c.op.report.warn(OperationWarningOutlines, "%soutline action dropped: %v", c.prefix(), err)
					keep = false
				}
				if !keep {
					keepNode = false
					break
				}
				if na != nil {
					newDict["A"] = na
				}
			default:
				imported, err := c.im.importObject(node.dict[key])
				if err != nil {
					c.op.report.warn(OperationWarningOutlines, "%soutline entry dropped: %v", c.prefix(), err)
					keepNode = false
					break
				}
				newDict[key] = imported
			}
			if !keepNode {
				break
			}
		}
		if !keepNode {
			*dropped++
			out = append(out, kids...)
			continue
		}
		open := true
		if count, ok := node.dict.IntValue("Count"); ok {
			open = count >= 0
		}
		out = append(out, &outlineOut{dict: newDict, children: kids, open: open})
	}
	return out
}

func appendOutlineNodes(dst *Document, parentRef pdfcore.Ref, nodes []*outlineOut) (pdfcore.Ref, pdfcore.Ref, int, error) {
	if len(nodes) == 0 {
		return pdfcore.Ref{}, pdfcore.Ref{}, 0, nil
	}
	refs := make([]pdfcore.Ref, len(nodes))
	for i := range nodes {
		refs[i] = dst.file.Reserve()
	}
	total := 0
	for i, node := range nodes {
		dict := make(pdfcore.Dict, len(node.dict)+4)
		for key, value := range node.dict {
			dict[key] = value
		}
		dict["Parent"] = parentRef
		if i > 0 {
			dict["Prev"] = refs[i-1]
		}
		if i+1 < len(nodes) {
			dict["Next"] = refs[i+1]
		}
		childTotal := 0
		if len(node.children) > 0 {
			first, last, count, err := appendOutlineNodes(dst, refs[i], node.children)
			if err != nil {
				return pdfcore.Ref{}, pdfcore.Ref{}, 0, err
			}
			if count > 0 {
				dict["First"] = first
				dict["Last"] = last
				if node.open {
					dict["Count"] = pdfcore.Int(count)
				} else {
					dict["Count"] = pdfcore.Int(-count)
				}
				childTotal = count
			}
		}
		dst.file.SetObject(refs[i].Num, dict)
		total += 1 + childTotal
	}
	return refs[0], refs[len(refs)-1], total, nil
}

func (op *operationCarry) writeOutlines() error {
	if len(op.outlineNodes) == 0 {
		return nil
	}
	rootRef := op.out.file.Reserve()
	first, last, total, err := appendOutlineNodes(op.out, rootRef, op.outlineNodes)
	if err != nil {
		return err
	}
	root := pdfcore.Dict{"Type": pdfcore.Name("Outlines")}
	if total > 0 {
		root["First"] = first
		root["Last"] = last
		root["Count"] = pdfcore.Int(total)
	}
	op.out.file.SetObject(rootRef.Num, root)
	op.out.catalog["Outlines"] = rootRef
	op.report.preserve("outlines")
	return nil
}

func (c *carryContext) carryOutputIntents() error {
	obj, ok := c.src.catalog.Get("OutputIntents")
	if !ok || pdfcore.IsNull(obj) {
		return nil
	}
	resolved, err := c.src.file.Resolve(obj)
	if err != nil {
		c.op.report.warn(OperationWarningOutputIntents, "%sOutputIntents dropped: %v", c.prefix(), err)
		c.op.report.drop("output-intents")
		return nil
	}
	if array, ok := resolved.(pdfcore.Array); ok && len(array) == 0 {
		return nil
	}
	fingerprint := canonicalObjectHash(c.src, obj)
	if !c.op.outputIntentKept {
		imported, err := c.im.importObject(obj)
		if err != nil {
			c.op.report.warn(OperationWarningOutputIntents, "%sOutputIntents dropped: %v", c.prefix(), err)
			c.op.report.drop("output-intents")
			return nil
		}
		c.op.out.catalog["OutputIntents"] = imported
		c.op.outputIntentKept = true
		c.op.outputIntentFingerprint = fingerprint
		c.op.report.preserve("output-intents")
		return nil
	}
	if fingerprint != c.op.outputIntentFingerprint {
		c.op.report.warn(OperationWarningOutputIntents, "%sOutputIntents differ from the kept document's output intents and were dropped", c.prefix())
	}
	return nil
}

func (c *carryContext) carryStructTree(allow bool) error {
	structObj, hasStruct := c.src.catalog.Get("StructTreeRoot")
	markObj, hasMark := c.src.catalog.Get("MarkInfo")
	if !hasStruct && !hasMark {
		return nil
	}
	if !allow {
		c.op.report.warn(OperationWarningStructure, "%sstructure tree and MarkInfo dropped because the page mapping is not a safe identity remap", c.prefix())
		c.op.report.drop("structure")
		return nil
	}
	if hasStruct && !pdfcore.IsNull(structObj) {
		imported, err := c.im.importObject(structObj)
		if err != nil {
			c.op.report.warn(OperationWarningStructure, "%sStructTreeRoot dropped: %v", c.prefix(), err)
			c.op.report.drop("structure")
			return nil
		}
		c.op.out.catalog["StructTreeRoot"] = imported
		c.op.report.preserve("structure")
	}
	if hasMark && !pdfcore.IsNull(markObj) {
		imported, err := c.im.importObject(markObj)
		if err != nil {
			c.op.report.warn(OperationWarningStructure, "%sMarkInfo dropped: %v", c.prefix(), err)
			if !hasStruct {
				c.op.report.drop("structure")
			}
			return nil
		}
		c.op.out.catalog["MarkInfo"] = imported
		if !hasStruct {
			c.op.report.preserve("structure")
		}
	}
	return nil
}

func (c *carryContext) carryOpenActionAA(allow bool) error {
	if obj, ok := c.src.catalog.Get("OpenAction"); ok && !pdfcore.IsNull(obj) {
		if !allow {
			c.op.report.warn(OperationWarningActions, "%sOpenAction dropped; only the first document's OpenAction is preserved in a merge", c.prefix())
		} else {
			copied, keep, err := c.copyOpenAction(obj)
			if err != nil || !keep {
				message := "destination target was removed"
				if err != nil {
					message = err.Error()
				}
				c.op.report.warn(OperationWarningActions, "%sOpenAction dropped: %s", c.prefix(), message)
				c.op.report.drop("actions")
			} else if copied != nil {
				c.op.out.catalog["OpenAction"] = copied
				c.op.report.preserve("actions")
			}
		}
	}
	if obj, ok := c.src.catalog.Get("AA"); ok && !pdfcore.IsNull(obj) {
		if !allow {
			c.op.report.warn(OperationWarningActions, "%sadditional actions (/AA) dropped; only the first document's /AA is preserved in a merge", c.prefix())
		} else {
			copied, keep, err := c.copyAACross(obj)
			if err != nil || !keep {
				message := "destination target was removed"
				if err != nil {
					message = err.Error()
				}
				c.op.report.warn(OperationWarningActions, "%sadditional actions (/AA) dropped: %s", c.prefix(), message)
				c.op.report.drop("actions")
			} else if copied != nil {
				c.op.out.catalog["AA"] = copied
				c.op.report.preserve("actions")
			}
		}
	}
	return nil
}

func (c *carryContext) carryPageLabels() error {
	labels, err := c.src.PageLabels()
	if err != nil {
		if _, ok := c.src.catalog.Get("PageLabels"); ok {
			c.op.report.warn(OperationWarningPageLabels, "%spage labels dropped: %v", c.prefix(), err)
			c.op.report.drop("page-labels")
		}
		return nil
	}
	if len(labels) == 0 {
		return nil
	}
	newToOld := make([]int, len(c.selectedOld))
	for i, oldNum := range c.selectedOld {
		if oldNum >= 1 && oldNum <= c.src.PageCount() {
			newToOld[i] = oldNum - 1
		} else {
			newToOld[i] = -1
		}
	}
	local := remapPageLabels(labels, newToOld)
	if len(local) == 0 {
		return nil
	}
	for i := range local {
		local[i].StartPage += c.pageOffset
	}
	c.op.pageLabels = append(c.op.pageLabels, local...)
	c.op.report.preserve("page-labels")
	return nil
}

func (c *carryContext) fixDestInDst(obj pdfcore.Object) (pdfcore.Object, bool, bool, error) {
	if obj == nil {
		return nil, true, false, nil
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		if c.blockedRef.Num != 0 && ref.Num == c.blockedRef.Num {
			return nil, false, false, nil
		}
		resolved, err := c.dst.file.Resolve(ref)
		if err != nil {
			return obj, true, false, err
		}
		if pdfcore.IsNull(resolved) {
			return nil, false, false, nil
		}
		return c.fixDestValueInDst(resolved)
	}
	return c.fixDestValueInDst(obj)
}

func (c *carryContext) fixDestValueInDst(obj pdfcore.Object) (pdfcore.Object, bool, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		if len(v) == 0 {
			return v, true, false, nil
		}
		if ref, ok := v[0].(pdfcore.Ref); ok {
			if c.blockedRef.Num != 0 && ref.Num == c.blockedRef.Num {
				return nil, false, false, nil
			}
			resolved, err := c.dst.file.Resolve(ref)
			if err == nil && pdfcore.IsNull(resolved) {
				return nil, false, false, nil
			}
		}
		return v, true, false, nil
	case pdfcore.Dict:
		destObj, ok := v.Get("D")
		if !ok {
			return v, true, false, nil
		}
		nd, keep, changed, err := c.fixDestInDst(destObj)
		if err != nil || !keep {
			return nil, keep, false, err
		}
		if !changed {
			return v, true, false, nil
		}
		clone := v.Clone()
		clone["D"] = nd
		return clone, true, true, nil
	case pdfcore.Name:
		name := string(v)
		if c.droppedDest[name] {
			return nil, false, false, nil
		}
		if mapped, ok := c.destNameMap[name]; ok && mapped != name {
			return pdfcore.Name(mapped), true, true, nil
		}
		return v, true, false, nil
	case pdfcore.String:
		name := pdfcore.DecodeTextString(v.Value)
		if c.droppedDest[name] {
			return nil, false, false, nil
		}
		if mapped, ok := c.destNameMap[name]; ok && mapped != name {
			return pdfcore.EncodeTextString(mapped), true, true, nil
		}
		return v, true, false, nil
	default:
		return obj, true, false, nil
	}
}

func (c *carryContext) fixActionInDst(obj pdfcore.Object, depth int) (pdfcore.Object, bool, bool, error) {
	if obj == nil {
		return nil, true, false, nil
	}
	if depth > 16 {
		return obj, true, false, nil
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		if cached, exists := c.fixedActions[ref.Num]; exists {
			return cached.obj, cached.keep, cached.changed, nil
		}
		resolved, err := c.dst.file.GetObject(ref.Num)
		if err != nil {
			return ref, true, false, nil
		}
		transformed, keep, changed, err := c.fixActionValueInDst(resolved, depth+1)
		if err != nil {
			return ref, true, false, err
		}
		if !keep {
			c.fixedActions[ref.Num] = actionFixResult{keep: false}
			return nil, false, false, nil
		}
		if changed {
			c.dst.file.SetObject(ref.Num, transformed)
		}
		c.fixedActions[ref.Num] = actionFixResult{obj: ref, keep: true, changed: changed}
		return ref, true, changed, nil
	}
	return c.fixActionValueInDst(obj, depth)
}

func (c *carryContext) fixActionValueInDst(obj pdfcore.Object, depth int) (pdfcore.Object, bool, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Dict:
		subtype, _ := v.NameValue("S")
		changed := false
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			switch key {
			case "D":
				if subtype == "GoTo" {
					nd, keep, ch, err := c.fixDestInDst(v[key])
					if err != nil || !keep {
						return nil, keep, false, err
					}
					if ch {
						changed = true
					}
					out[key] = nd
					continue
				}
				out[key] = v[key]
			case "Next":
				next, keep, ch, err := c.fixNextActionsInDst(v[key], depth+1)
				if err != nil {
					return nil, true, false, err
				}
				if ch {
					changed = true
				}
				if keep && next != nil {
					out[key] = next
				}
			default:
				out[key] = v[key]
			}
		}
		if !changed {
			return v, true, false, nil
		}
		return out, true, true, nil
	case pdfcore.Array:
		var out pdfcore.Array
		changed := false
		for _, item := range v {
			na, keep, ch, err := c.fixActionInDst(item, depth+1)
			if err != nil {
				return nil, true, false, err
			}
			if !keep {
				changed = true
				continue
			}
			if ch {
				changed = true
			}
			out = append(out, na)
		}
		if !changed {
			return v, true, false, nil
		}
		if len(out) == 0 {
			return nil, false, true, nil
		}
		return out, true, true, nil
	default:
		return obj, true, false, nil
	}
}

func (c *carryContext) fixNextActionsInDst(obj pdfcore.Object, depth int) (pdfcore.Object, bool, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		var out pdfcore.Array
		changed := false
		for _, item := range v {
			na, keep, ch, err := c.fixActionInDst(item, depth+1)
			if err != nil {
				return nil, true, false, err
			}
			if !keep {
				changed = true
				continue
			}
			if ch {
				changed = true
			}
			out = append(out, na)
		}
		if !changed {
			return v, true, false, nil
		}
		if len(out) == 0 {
			return nil, false, true, nil
		}
		return out, true, true, nil
	default:
		na, keep, ch, err := c.fixActionInDst(obj, depth+1)
		if err != nil {
			return nil, true, false, err
		}
		if !keep {
			return nil, false, true, nil
		}
		return na, true, ch, nil
	}
}

func (c *carryContext) fixPageAnnotations() error {
	for _, pageRef := range c.newPageRefs {
		obj, err := c.dst.file.GetObject(pageRef.Num)
		if err != nil {
			continue
		}
		pageDict, ok := obj.(pdfcore.Dict)
		if !ok {
			continue
		}
		annotsObj, ok := pageDict.Get("Annots")
		if !ok {
			continue
		}
		resolved, err := c.dst.file.Resolve(annotsObj)
		if err != nil {
			continue
		}
		annots, ok := resolved.(pdfcore.Array)
		if !ok {
			continue
		}
		newAnnots := make(pdfcore.Array, 0, len(annots))
		arrayChanged := false
		for _, item := range annots {
			resolvedItem, err := c.dst.file.Resolve(item)
			if err != nil {
				newAnnots = append(newAnnots, item)
				continue
			}
			annot, isDict := resolvedItem.(pdfcore.Dict)
			if !isDict {
				newAnnots = append(newAnnots, item)
				continue
			}
			subtype, _ := annot.NameValue("Subtype")
			drop := false
			changed := false
			if destObj, ok := annot.Get("Dest"); ok {
				nd, keep, ch, err := c.fixDestInDst(destObj)
				if err != nil || !keep {
					drop = true
				} else if ch {
					annot["Dest"] = nd
					changed = true
				}
			}
			if !drop {
				if actionObj, ok := annot.Get("A"); ok {
					na, keep, ch, err := c.fixActionInDst(actionObj, 0)
					if err != nil || !keep {
						drop = true
					} else if ch {
						annot["A"] = na
						changed = true
					}
				}
			}
			if drop && subtype != "Widget" {
				c.droppedAnn++
				arrayChanged = true
				continue
			}
			if changed {
				if ref, ok := item.(pdfcore.Ref); ok {
					c.dst.file.SetObject(ref.Num, annot)
				} else {
					item = annot
					arrayChanged = true
				}
			}
			newAnnots = append(newAnnots, item)
		}
		if arrayChanged {
			if len(newAnnots) == 0 {
				delete(pageDict, "Annots")
			} else {
				pageDict["Annots"] = newAnnots
			}
			c.dst.file.SetObject(pageRef.Num, pageDict)
		}
	}
	if c.droppedAnn > 0 {
		c.op.report.warn(OperationWarningAnnotations, "%sdropped %d annotation(s) whose destination target page was removed", c.prefix(), c.droppedAnn)
	}
	return nil
}

func (op *operationCarry) writeNames() error {
	namesDict := make(pdfcore.Dict)
	addTree := func(key string, entries []nameTreeEntry) {
		if len(entries) == 0 {
			return
		}
		sort.SliceStable(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
		seen := make(map[string]bool, len(entries))
		arr := make(pdfcore.Array, 0, len(entries)*2)
		for _, entry := range entries {
			if entry.key == "" || seen[entry.key] {
				continue
			}
			seen[entry.key] = true
			arr = append(arr, pdfcore.EncodeTextString(entry.key), entry.value)
		}
		if len(arr) == 0 {
			return
		}
		ref := op.out.file.AddObject(pdfcore.Dict{"Names": arr})
		namesDict[key] = ref
	}
	addTree("EmbeddedFiles", op.embedded)
	addTree("Dests", op.destsTree)
	addTree("JavaScript", op.jsEntries)
	for _, key := range sortedMapKeys(op.otherTrees) {
		switch key {
		case "EmbeddedFiles", "Dests", "JavaScript":
			continue
		}
		addTree(key, op.otherTrees[key])
	}
	if len(namesDict) > 0 {
		ref := op.out.file.AddObject(namesDict)
		op.out.catalog["Names"] = ref
	}
	if len(op.catalogDests) > 0 {
		op.out.catalog["Dests"] = op.catalogDests
	}
	return nil
}

func (op *operationCarry) applyPageLabels() error {
	if len(op.pageLabels) == 0 {
		return nil
	}
	sort.SliceStable(op.pageLabels, func(i, j int) bool { return op.pageLabels[i].StartPage < op.pageLabels[j].StartPage })
	// Guard against accidentally duplicate start pages from odd mappings.
	filtered := op.pageLabels[:0]
	lastStart := -1
	for _, label := range op.pageLabels {
		if label.StartPage == lastStart {
			continue
		}
		lastStart = label.StartPage
		filtered = append(filtered, label)
	}
	op.pageLabels = filtered
	if err := op.out.SetPageLabels(op.pageLabels); err != nil {
		op.report.warn(OperationWarningPageLabels, "could not apply remapped page labels: %v", err)
		op.report.drop("page-labels")
		return nil
	}
	return nil
}

func (op *operationCarry) flushCatalog() {
	op.out.file.SetObject(op.out.catalogRef.Num, op.out.catalog)
}

// carryPreparedSource carries all supported catalog structures from a source
// whose pages have already been reserved and imported.
func (op *operationCarry) carryPreparedSource(ctx *carryContext, allowStruct, allowActions bool) error {
	ctx.prepareDestinations()
	if err := ctx.carryNames(); err != nil {
		return err
	}
	if err := ctx.carryOutlines(); err != nil {
		return err
	}
	if err := ctx.carryAcroForm(); err != nil {
		return err
	}
	if err := ctx.carryOutputIntents(); err != nil {
		return err
	}
	if err := ctx.carryPageLabels(); err != nil {
		return err
	}
	if err := ctx.carryStructTree(allowStruct); err != nil {
		return err
	}
	if err := ctx.carryOpenActionAA(allowActions); err != nil {
		return err
	}
	return ctx.fixPageAnnotations()
}

// writeAccumulated writes all catalog structures collected from one or more
// sources into the output document and flushes the catalog object.
func (op *operationCarry) writeAccumulated() error {
	if err := op.writeNames(); err != nil {
		return err
	}
	if err := op.writeOutlines(); err != nil {
		return err
	}
	if err := op.writeAcroForm(); err != nil {
		return err
	}
	op.flushCatalog()
	return nil
}

func (op *operationCarry) finalizeReport() OperationReport {
	op.report.normalize()
	op.out.lastReport = op.report.clone()
	return op.out.lastReport
}
