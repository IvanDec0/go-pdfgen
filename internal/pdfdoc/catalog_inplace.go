package pdfdoc

import (
	"errors"
	"sort"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type inPlaceContext struct {
	doc            *Document
	oldPages       []*Page
	oldRefToPage   map[int]int
	annotPage      map[int]int
	oldToNew       map[int]int
	report         *OperationReport
	droppedDest    map[string]bool
	actionCache    map[int]actionFixResult
	actionProgress map[int]bool
	droppedAnn     int
	destPreserved  int
	destDropped    int
}

func (d *Document) applyPageSetChange(
	report *OperationReport,
	oldPages []*Page,
	newPages []*Page,
	oldToNew map[int]int,
	newToOld []int,
	labels []PageLabelRange,
	labelErr error,
	hadPageLabels bool,
	dropStructure bool,
	pruneForms bool,
) error {
	ctx := &inPlaceContext{
		doc:            d,
		oldPages:       oldPages,
		oldRefToPage:   make(map[int]int, len(oldPages)),
		annotPage:      make(map[int]int),
		oldToNew:       oldToNew,
		report:         report,
		droppedDest:    make(map[string]bool),
		actionCache:    make(map[int]actionFixResult),
		actionProgress: make(map[int]bool),
	}
	for i, page := range oldPages {
		oldNum := i + 1
		ctx.oldRefToPage[page.Ref.Num] = oldNum
		if annotsObj, ok := page.Dict.Get("Annots"); ok {
			if resolved, err := d.file.Resolve(annotsObj); err == nil {
				if arr, ok := resolved.(pdfcore.Array); ok {
					for _, item := range arr {
						if ref, ok := item.(pdfcore.Ref); ok {
							ctx.annotPage[ref.Num] = oldNum
						}
					}
				}
			}
		}
	}

	if names, err := d.namedDestinationNames(); err != nil {
		report.warn(OperationWarningDestinations, "could not enumerate named destinations: %v", err)
	} else {
		for _, name := range names {
			value, ok := d.lookupNamedDestinationValue(name)
			if !ok {
				continue
			}
			page, pageBased := ctx.destTargetPage(value, 0)
			if pageBased && page > 0 && oldToNew[page] == 0 {
				ctx.droppedDest[name] = true
				ctx.destDropped++
			}
		}
		if ctx.destDropped > 0 {
			report.warn(OperationWarningDestinations, "dropped %d named destination(s) whose target page was removed", ctx.destDropped)
		}
	}

	ctx.remapOutlines()
	ctx.remapDests()
	if pruneForms {
		ctx.pruneFormInPlace()
	}
	ctx.reportUntouchedStructures(pruneForms)
	ctx.remapOpenActionAndAA()
	ctx.fixPageAnnotationsInPlace()
	if dropStructure {
		ctx.dropStructTree(newPages)
	}

	d.pages = newPages
	for i, page := range newPages {
		page.Index = i + 1
	}
	d.dirty = true

	if hadPageLabels {
		if labelErr != nil {
			report.warn(OperationWarningPageLabels, "page labels dropped: %v", labelErr)
			report.drop("page-labels")
			_ = d.ClearPageLabels()
		} else {
			newLabels := remapPageLabels(labels, newToOld)
			if len(newLabels) > 0 {
				if err := d.SetPageLabels(newLabels); err != nil {
					report.warn(OperationWarningPageLabels, "page labels could not be remapped: %v", err)
					report.drop("page-labels")
				} else {
					report.preserve("page-labels")
				}
			} else {
				_ = d.ClearPageLabels()
			}
		}
	}
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	if _, err := d.Optimize(); err != nil {
		return err
	}
	return nil
}

func (ctx *inPlaceContext) destTargetPage(obj pdfcore.Object, depth int) (int, bool) {
	if obj == nil || depth > 16 {
		return 0, false
	}
	resolved, err := ctx.doc.file.Resolve(obj)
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
			if page, ok := ctx.oldRefToPage[first.Num]; ok {
				return page, true
			}
		case pdfcore.Int:
			page := int(first)
			if page >= 1 && page <= len(ctx.oldPages) {
				return page, true
			}
		case pdfcore.Real:
			if page, ok := pdfcore.IsInteger(first); ok && page >= 1 && page <= int64(len(ctx.oldPages)) {
				return int(page), true
			}
		}
	case pdfcore.Dict:
		if d, ok := v.Get("D"); ok {
			return ctx.destTargetPage(d, depth+1)
		}
	case pdfcore.Name:
		if value, ok := ctx.doc.lookupNamedDestinationValue(string(v)); ok {
			return ctx.destTargetPage(value, depth+1)
		}
	case pdfcore.String:
		if value, ok := ctx.doc.lookupNamedDestinationValue(pdfcore.DecodeTextString(v.Value)); ok {
			return ctx.destTargetPage(value, depth+1)
		}
	}
	return 0, false
}

func (ctx *inPlaceContext) actionTarget(obj pdfcore.Object, depth int) (int, bool, bool) {
	if obj == nil || depth > 16 {
		return 0, false, false
	}
	resolved, err := ctx.doc.file.Resolve(obj)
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
	page, pageBased := ctx.destTargetPage(dest, depth+1)
	return page, pageBased, true
}

func (ctx *inPlaceContext) rewriteDestInPlace(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if depth > 16 {
		return nil, false, errors.New("destination nesting is too deep")
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		resolved, err := ctx.doc.file.Resolve(ref)
		if err != nil {
			return nil, false, err
		}
		return ctx.rewriteDestValueInPlace(resolved, depth+1)
	}
	return ctx.rewriteDestValueInPlace(obj, depth)
}

func (ctx *inPlaceContext) rewriteDestValueInPlace(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		if len(v) == 0 {
			return pdfcore.Clone(v), true, nil
		}
		out := make(pdfcore.Array, len(v))
		out[0] = pdfcore.Clone(v[0])
		switch first := v[0].(type) {
		case pdfcore.Ref:
			if page, ok := ctx.oldRefToPage[first.Num]; ok {
				if ctx.oldToNew[page] == 0 {
					return nil, false, nil
				}
			}
		case pdfcore.Int:
			oldPage := int(first)
			if mapped, ok := ctx.oldToNew[oldPage]; ok {
				if mapped == 0 {
					return nil, false, nil
				}
				out[0] = pdfcore.Int(mapped)
			} else if oldPage >= 1 && oldPage <= len(ctx.oldPages) {
				return nil, false, nil
			}
		case pdfcore.Real:
			if page, ok := pdfcore.IsInteger(first); ok {
				oldPage := int(page)
				if mapped, ok := ctx.oldToNew[oldPage]; ok {
					if mapped == 0 {
						return nil, false, nil
					}
					out[0] = pdfcore.Int(mapped)
				} else if oldPage >= 1 && oldPage <= len(ctx.oldPages) {
					return nil, false, nil
				}
			}
		}
		for i := 1; i < len(v); i++ {
			out[i] = pdfcore.Clone(v[i])
		}
		return out, true, nil
	case pdfcore.Dict:
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			if key == "D" {
				nd, keep, err := ctx.rewriteDestInPlace(v[key], depth+1)
				if err != nil || !keep {
					return nil, keep, err
				}
				out[key] = nd
				continue
			}
			out[key] = pdfcore.Clone(v[key])
		}
		return out, true, nil
	case pdfcore.Name:
		if ctx.droppedDest[string(v)] {
			return nil, false, nil
		}
		return v, true, nil
	case pdfcore.String:
		if ctx.droppedDest[pdfcore.DecodeTextString(v.Value)] {
			return nil, false, nil
		}
		return pdfcore.String{Value: append([]byte(nil), v.Value...), Hex: v.Hex}, true, nil
	default:
		return pdfcore.Clone(obj), true, nil
	}
}

func (ctx *inPlaceContext) rewriteActionInPlace(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if obj == nil {
		return nil, true, nil
	}
	if depth > 16 {
		return nil, false, errors.New("action chain is too deep")
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		if cached, ok := ctx.actionCache[ref.Num]; ok {
			return cached.obj, cached.keep, nil
		}
		if ctx.actionProgress[ref.Num] {
			return nil, false, nil
		}
		ctx.actionProgress[ref.Num] = true
		resolved, err := ctx.doc.file.GetObject(ref.Num)
		if err != nil {
			delete(ctx.actionProgress, ref.Num)
			return obj, true, nil
		}
		transformed, keep, err := ctx.transformActionValueInPlace(resolved, depth+1)
		delete(ctx.actionProgress, ref.Num)
		if err != nil || !keep {
			ctx.actionCache[ref.Num] = actionFixResult{keep: false}
			return nil, keep, err
		}
		newRef := ctx.doc.file.AddObject(transformed)
		ctx.actionCache[ref.Num] = actionFixResult{obj: newRef, keep: true, changed: true}
		return newRef, true, nil
	}
	return ctx.transformActionValueInPlace(obj, depth)
}

func (ctx *inPlaceContext) transformActionValueInPlace(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if ref, ok := obj.(pdfcore.Ref); ok {
		return ctx.rewriteActionInPlace(ref, depth+1)
	}
	switch v := obj.(type) {
	case pdfcore.Dict:
		subtype, _ := v.NameValue("S")
		out := make(pdfcore.Dict, len(v))
		for _, key := range sortedDictKeys(v) {
			switch key {
			case "D":
				if subtype == "GoTo" {
					nd, keep, err := ctx.rewriteDestInPlace(v[key], depth+1)
					if err != nil || !keep {
						return nil, keep, err
					}
					out[key] = nd
					continue
				}
				out[key] = pdfcore.Clone(v[key])
			case "Next":
				next, keep, err := ctx.rewriteNextActionsInPlace(v[key], depth+1)
				if err != nil {
					return nil, false, err
				}
				if keep && next != nil {
					out[key] = next
				}
			default:
				out[key] = pdfcore.Clone(v[key])
			}
		}
		return out, true, nil
	case pdfcore.Array:
		var out pdfcore.Array
		for _, item := range v {
			na, keep, err := ctx.rewriteActionInPlace(item, depth+1)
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
		return pdfcore.Clone(obj), true, nil
	}
}

func (ctx *inPlaceContext) rewriteNextActionsInPlace(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	switch v := obj.(type) {
	case pdfcore.Array:
		var out pdfcore.Array
		for _, item := range v {
			na, keep, err := ctx.rewriteActionInPlace(item, depth+1)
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
		return ctx.rewriteActionInPlace(obj, depth+1)
	}
}

func (ctx *inPlaceContext) remapOutlines() {
	d := ctx.doc
	nodes, err := d.readOutlineNodes()
	if err != nil {
		ctx.report.warn(OperationWarningOutlines, "outline tree dropped: %v", err)
		ctx.report.drop("outlines")
		return
	}
	if len(nodes) == 0 {
		return
	}
	dropped := 0
	kept := ctx.filterOutlineNodes(nodes, &dropped)
	if dropped > 0 {
		ctx.report.warn(OperationWarningOutlines, "dropped %d outline entr%s whose target page was removed", dropped, plural(dropped, "y", "ies"))
	}
	if len(kept) == 0 {
		delete(d.catalog, "Outlines")
		d.file.SetObject(d.catalogRef.Num, d.catalog)
		ctx.report.drop("outlines")
		return
	}
	rootRef := d.file.Reserve()
	first, last, total, err := appendOutlineNodes(d, rootRef, kept)
	if err != nil {
		d.file.DeleteObject(rootRef.Num)
		ctx.report.warn(OperationWarningOutlines, "outline tree could not be rebuilt: %v", err)
		ctx.report.drop("outlines")
		return
	}
	root := pdfcore.Dict{"Type": pdfcore.Name("Outlines")}
	if total > 0 {
		root["First"] = first
		root["Last"] = last
		root["Count"] = pdfcore.Int(total)
	}
	d.file.SetObject(rootRef.Num, root)
	d.catalog["Outlines"] = rootRef
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	ctx.report.preserve("outlines")
}

func (ctx *inPlaceContext) filterOutlineNodes(nodes []*outlineNode, dropped *int) []*outlineOut {
	var out []*outlineOut
	for _, node := range nodes {
		var kids []*outlineOut
		for _, child := range node.children {
			kids = append(kids, ctx.filterOutlineNodes([]*outlineNode{child}, dropped)...)
		}
		drop := false
		if dest, ok := node.dict.Get("Dest"); ok {
			if page, pageBased := ctx.destTargetPage(dest, 0); pageBased && page > 0 && ctx.oldToNew[page] == 0 {
				drop = true
			}
		}
		if !drop {
			if act, ok := node.dict.Get("A"); ok {
				if page, pageBased, isGoTo := ctx.actionTarget(act, 0); isGoTo && pageBased && page > 0 && ctx.oldToNew[page] == 0 {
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
				nd, keep, err := ctx.rewriteDestInPlace(node.dict[key], 0)
				if err != nil {
					ctx.report.warn(OperationWarningOutlines, "outline destination dropped: %v", err)
					keep = false
				}
				if !keep {
					keepNode = false
					break
				}
				newDict["Dest"] = nd
			case "A":
				na, keep, err := ctx.rewriteActionInPlace(node.dict[key], 0)
				if err != nil {
					ctx.report.warn(OperationWarningOutlines, "outline action dropped: %v", err)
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
				newDict[key] = pdfcore.Clone(node.dict[key])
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

func (ctx *inPlaceContext) setCatalogNamesKey(key string, value pdfcore.Object, remove bool) {
	d := ctx.doc
	namesObj, ok := d.catalog.Get("Names")
	var namesDict pdfcore.Dict
	var namesRef pdfcore.Ref
	hasRef := false
	if ok {
		if resolved, err := d.file.Resolve(namesObj); err == nil {
			if dict, ok := resolved.(pdfcore.Dict); ok {
				namesDict = dict
				if ref, ok := namesObj.(pdfcore.Ref); ok {
					namesRef = ref
					hasRef = true
				}
			}
		}
	}
	if namesDict == nil {
		if remove {
			return
		}
		namesDict = make(pdfcore.Dict)
	}
	if remove {
		if _, exists := namesDict[key]; !exists {
			return
		}
		delete(namesDict, key)
	} else {
		namesDict[key] = value
	}
	if len(namesDict) == 0 {
		delete(d.catalog, "Names")
	} else if hasRef {
		d.file.SetObject(namesRef.Num, namesDict)
	} else {
		d.catalog["Names"] = namesDict
	}
	d.file.SetObject(d.catalogRef.Num, d.catalog)
}

func (ctx *inPlaceContext) remapDests() {
	d := ctx.doc
	hadDests := false
	// Names/Dests name tree.
	if namesObj, ok := d.catalog.Get("Names"); ok {
		if resolvedNames, err := d.file.Resolve(namesObj); err == nil {
			if namesDict, ok := resolvedNames.(pdfcore.Dict); ok {
				if destsObj, ok := namesDict.Get("Dests"); ok {
					hadDests = true
					entries, err := d.collectNameTree(destsObj)
					if err != nil {
						ctx.report.warn(OperationWarningDestinations, "Dests name tree dropped: %v", err)
						ctx.setCatalogNamesKey("Dests", nil, true)
					} else {
						var rebuilt []nameTreeEntry
						for _, entry := range entries {
							if ctx.droppedDest[entry.key] {
								continue
							}
							nd, keep, err := ctx.rewriteDestInPlace(entry.value, 0)
							if err != nil || !keep {
								continue
							}
							rebuilt = append(rebuilt, nameTreeEntry{key: entry.key, value: nd})
						}
						if len(rebuilt) > 0 {
							sort.SliceStable(rebuilt, func(i, j int) bool { return rebuilt[i].key < rebuilt[j].key })
							arr := make(pdfcore.Array, 0, len(rebuilt)*2)
							for _, entry := range rebuilt {
								arr = append(arr, pdfcore.EncodeTextString(entry.key), entry.value)
							}
							treeRef := d.file.AddObject(pdfcore.Dict{"Names": arr})
							ctx.setCatalogNamesKey("Dests", treeRef, false)
							ctx.destPreserved += len(rebuilt)
						} else {
							ctx.setCatalogNamesKey("Dests", nil, true)
						}
					}
				}
			}
		}
	}
	// Catalog /Dests dictionary.
	if destsObj, ok := d.catalog.Get("Dests"); ok {
		hadDests = true
		resolved, err := d.file.Resolve(destsObj)
		if err != nil {
			ctx.report.warn(OperationWarningDestinations, "catalog Dests dropped: %v", err)
			delete(d.catalog, "Dests")
		} else if dests, ok := resolved.(pdfcore.Dict); ok {
			newDests := make(pdfcore.Dict)
			for _, name := range sortedDictKeys(dests) {
				if ctx.droppedDest[name] {
					continue
				}
				nd, keep, err := ctx.rewriteDestInPlace(dests[name], 0)
				if err != nil || !keep {
					continue
				}
				newDests[name] = nd
			}
			if len(newDests) > 0 {
				d.catalog["Dests"] = newDests
				ctx.destPreserved += len(newDests)
			} else {
				delete(d.catalog, "Dests")
			}
		} else if !pdfcore.IsNull(resolved) {
			ctx.report.warn(OperationWarningDestinations, "catalog Dests is not a dictionary and was dropped")
			delete(d.catalog, "Dests")
		}
	}
	if ctx.destPreserved > 0 {
		ctx.report.preserve("destinations")
	} else if hadDests {
		ctx.report.drop("destinations")
	}
}

func (ctx *inPlaceContext) isDroppedWidgetInPlace(ref pdfcore.Ref, dict pdfcore.Dict) bool {
	if pObj, ok := dict.Get("P"); ok {
		if pRef, ok := pObj.(pdfcore.Ref); ok {
			if page, known := ctx.oldRefToPage[pRef.Num]; known {
				return ctx.oldToNew[page] == 0
			}
		}
	}
	if page, ok := ctx.annotPage[ref.Num]; ok && page > 0 {
		return ctx.oldToNew[page] == 0
	}
	return false
}

func (ctx *inPlaceContext) pruneFormInPlace() {
	d := ctx.doc
	formObj, ok := d.catalog.Get("AcroForm")
	if !ok || pdfcore.IsNull(formObj) {
		return
	}
	resolved, err := d.file.Resolve(formObj)
	if err != nil {
		ctx.report.warn(OperationWarningForms, "AcroForm dropped: %v", err)
		ctx.report.drop("forms")
		delete(d.catalog, "AcroForm")
		d.file.SetObject(d.catalogRef.Num, d.catalog)
		return
	}
	formDict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return
	}
	if _, hasXFA := formDict.Get("XFA"); hasXFA {
		delete(formDict, "XFA")
		ctx.report.warn(OperationWarningForms, "XFA form data dropped because pages changed")
	}
	fieldsObj, hasFields := formDict.Get("Fields")
	var liveFields []pdfcore.Object
	dropped := 0
	var droppedWidgets map[int]bool
	if hasFields && !pdfcore.IsNull(fieldsObj) {
		liveFields, dropped, droppedWidgets, err = pruneFormFieldsInDst(d, fieldsObj, ctx.isDroppedWidgetInPlace)
		if err != nil {
			ctx.report.warn(OperationWarningForms, "AcroForm fields dropped: %v", err)
			ctx.report.drop("forms")
			return
		}
	}
	if dropped > 0 {
		ctx.report.warn(OperationWarningForms, "dropped %d form field(s) whose widget pages were removed", dropped)
	}
	keptPageRefs := make([]pdfcore.Ref, 0, len(ctx.oldPages))
	for i, page := range ctx.oldPages {
		if ctx.oldToNew[i+1] != 0 {
			keptPageRefs = append(keptPageRefs, page.Ref)
		}
	}
	if len(droppedWidgets) > 0 {
		_ = removeAnnotationRefs(d, keptPageRefs, droppedWidgets)
	}
	if len(liveFields) == 0 {
		if hasFields {
			delete(d.catalog, "AcroForm")
			ctx.report.warn(OperationWarningForms, "all form fields were dropped; AcroForm was removed")
			ctx.report.drop("forms")
			d.file.SetObject(d.catalogRef.Num, d.catalog)
		}
		return
	}
	formDict["Fields"] = pdfcore.Array(liveFields)
	if coObj, ok := formDict.Get("CO"); ok {
		if resolvedCO, err := d.file.Resolve(coObj); err == nil {
			if arr, ok := resolvedCO.(pdfcore.Array); ok {
				liveRefs, _ := collectFormFieldRefsInDst(d, liveFields)
				filtered := make(pdfcore.Array, 0, len(arr))
				for _, item := range arr {
					if ref, ok := item.(pdfcore.Ref); ok {
						if liveRefs[ref.Num] {
							filtered = append(filtered, item)
						}
						continue
					}
					if _, ok := item.(pdfcore.Dict); ok {
						filtered = append(filtered, item)
					}
				}
				if len(filtered) > 0 {
					formDict["CO"] = filtered
				} else {
					delete(formDict, "CO")
				}
			}
		}
	}
	if ref, ok := formObj.(pdfcore.Ref); ok {
		d.file.SetObject(ref.Num, formDict)
	} else {
		d.catalog["AcroForm"] = formDict
	}
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	ctx.report.preserve("forms")
}

func (ctx *inPlaceContext) remapOpenActionAndAA() {
	d := ctx.doc
	if obj, ok := d.catalog.Get("OpenAction"); ok && !pdfcore.IsNull(obj) {
		resolved, err := d.file.Resolve(obj)
		if err != nil {
			delete(d.catalog, "OpenAction")
			ctx.report.warn(OperationWarningActions, "OpenAction dropped: %v", err)
			ctx.report.drop("actions")
		} else if dict, ok := resolved.(pdfcore.Dict); ok {
			if _, hasS := dict.Get("S"); hasS {
				na, keep, err := ctx.rewriteActionInPlace(obj, 0)
				if err != nil || !keep {
					delete(d.catalog, "OpenAction")
					ctx.report.warn(OperationWarningActions, "OpenAction dropped: %v", err)
					ctx.report.drop("actions")
				} else {
					d.catalog["OpenAction"] = na
					ctx.report.preserve("actions")
				}
			} else {
				nd, keep, err := ctx.rewriteDestInPlace(obj, 0)
				if err != nil || !keep {
					delete(d.catalog, "OpenAction")
					ctx.report.warn(OperationWarningActions, "OpenAction dropped: %v", err)
					ctx.report.drop("actions")
				} else {
					d.catalog["OpenAction"] = nd
					ctx.report.preserve("actions")
				}
			}
		} else {
			nd, keep, err := ctx.rewriteDestInPlace(obj, 0)
			if err != nil || !keep {
				delete(d.catalog, "OpenAction")
				ctx.report.warn(OperationWarningActions, "OpenAction dropped: %v", err)
				ctx.report.drop("actions")
			} else {
				d.catalog["OpenAction"] = nd
				ctx.report.preserve("actions")
			}
		}
	}
	if obj, ok := d.catalog.Get("AA"); ok && !pdfcore.IsNull(obj) {
		resolved, err := d.file.Resolve(obj)
		if err == nil {
			if dict, ok := resolved.(pdfcore.Dict); ok {
				newAA := make(pdfcore.Dict)
				dropped := 0
				for _, key := range sortedDictKeys(dict) {
					na, keep, err := ctx.rewriteActionInPlace(dict[key], 1)
					if err != nil || !keep || na == nil {
						dropped++
						continue
					}
					newAA[key] = na
				}
				if len(newAA) > 0 {
					d.catalog["AA"] = newAA
					ctx.report.preserve("actions")
				} else {
					delete(d.catalog, "AA")
				}
				if dropped > 0 {
					ctx.report.warn(OperationWarningActions, "dropped %d additional action(s) whose destination page was removed", dropped)
				}
			}
		}
	}
	d.file.SetObject(d.catalogRef.Num, d.catalog)
}

func (ctx *inPlaceContext) fixPageAnnotationsInPlace() {
	d := ctx.doc
	for i, page := range ctx.oldPages {
		if ctx.oldToNew[i+1] == 0 {
			continue
		}
		annotsObj, ok := page.Dict.Get("Annots")
		if !ok {
			continue
		}
		resolved, err := d.file.Resolve(annotsObj)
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
			resolvedItem, err := d.file.Resolve(item)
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
			if subtype == "Widget" {
				newAnnots = append(newAnnots, item)
				continue
			}
			drop := false
			changed := false
			var clone pdfcore.Dict
			if destObj, ok := annot.Get("Dest"); ok {
				nd, keep, err := ctx.rewriteDestInPlace(destObj, 0)
				if err != nil || !keep {
					drop = true
				} else {
					clone = annot.Clone()
					clone["Dest"] = nd
					changed = true
				}
			}
			if !drop {
				if actionObj, ok := annot.Get("A"); ok {
					na, keep, err := ctx.rewriteActionInPlace(actionObj, 0)
					if err != nil || !keep {
						drop = true
					} else {
						if clone == nil {
							clone = annot.Clone()
						}
						clone["A"] = na
						changed = true
					}
				}
			}
			if drop {
				ctx.droppedAnn++
				arrayChanged = true
				continue
			}
			if changed && clone != nil {
				if ref, ok := item.(pdfcore.Ref); ok {
					d.file.SetObject(ref.Num, clone)
				} else {
					item = clone
					arrayChanged = true
				}
			}
			newAnnots = append(newAnnots, item)
		}
		if arrayChanged {
			if len(newAnnots) == 0 {
				delete(page.Dict, "Annots")
			} else {
				page.Dict["Annots"] = newAnnots
			}
			d.file.SetObject(page.Ref.Num, page.Dict)
		}
	}
	if ctx.droppedAnn > 0 {
		ctx.report.warn(OperationWarningAnnotations, "dropped %d annotation(s) whose destination target page was removed", ctx.droppedAnn)
	}
}

func (ctx *inPlaceContext) reportUntouchedStructures(formsHandled bool) {
	d := ctx.doc
	if obj, ok := d.catalog.Get("OutputIntents"); ok && !pdfcore.IsNull(obj) {
		ctx.report.preserve("output-intents")
	}
	if namesObj, ok := d.catalog.Get("Names"); ok {
		if resolved, err := d.file.Resolve(namesObj); err == nil {
			if names, ok := resolved.(pdfcore.Dict); ok {
				for _, key := range sortedDictKeys(names) {
					switch key {
					case "EmbeddedFiles":
						ctx.report.preserve("attachments")
					case "JavaScript":
						ctx.report.preserve("javascript")
					case "Dests":
					default:
						ctx.report.preserve("names")
					}
				}
			}
		}
	}
	if !formsHandled {
		if obj, ok := d.catalog.Get("AcroForm"); ok && !pdfcore.IsNull(obj) {
			ctx.report.preserve("forms")
		}
	}
}

func (ctx *inPlaceContext) dropStructTree(newPages []*Page) {
	d := ctx.doc
	_, hasStruct := d.catalog.Get("StructTreeRoot")
	_, hasMark := d.catalog.Get("MarkInfo")
	if !hasStruct && !hasMark {
		return
	}
	delete(d.catalog, "StructTreeRoot")
	delete(d.catalog, "MarkInfo")
	for _, page := range newPages {
		if _, ok := page.Dict.Get("StructParents"); ok {
			delete(page.Dict, "StructParents")
			d.file.SetObject(page.Ref.Num, page.Dict)
		}
	}
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	ctx.report.warn(OperationWarningStructure, "structure tree and MarkInfo dropped because the page set or order changed")
	ctx.report.drop("structure")
}
