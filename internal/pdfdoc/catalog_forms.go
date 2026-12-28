package pdfdoc

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type acroFormState struct {
	dst                     *Document
	docIndex                int
	base                    pdfcore.Dict
	fields                  []pdfcore.Object
	co                      []pdfcore.Object
	dr                      map[string]pdfcore.Dict
	drOther                 map[string]pdfcore.Object
	needAppearances         bool
	needAppearancesExplicit bool
	usedNames               map[string]bool
	hadForm                 bool
	droppedFields           int
}

func (s *acroFormState) init(dst *Document) {
	s.dst = dst
	s.base = make(pdfcore.Dict)
	s.dr = make(map[string]pdfcore.Dict)
	s.drOther = make(map[string]pdfcore.Object)
	s.usedNames = make(map[string]bool)
}

type widgetDropFunc func(ref pdfcore.Ref, dict pdfcore.Dict) bool

type formPruneState struct {
	doc               *Document
	dropWidget        widgetDropFunc
	droppedFields     int
	droppedWidgetRefs map[int]bool
}

func (s *formPruneState) pruneFieldNode(obj pdfcore.Object, depth int) (pdfcore.Object, bool, error) {
	if depth > 64 || obj == nil || pdfcore.IsNull(obj) {
		s.droppedFields++
		return nil, false, nil
	}
	var nodeRef pdfcore.Ref
	var dict pdfcore.Dict
	switch v := obj.(type) {
	case pdfcore.Ref:
		nodeRef = v
		resolved, err := s.doc.file.Resolve(v)
		if err != nil {
			s.droppedFields++
			return nil, false, nil
		}
		if pdfcore.IsNull(resolved) {
			s.droppedFields++
			return nil, false, nil
		}
		d, ok := resolved.(pdfcore.Dict)
		if !ok {
			s.droppedFields++
			return nil, false, nil
		}
		dict = d
	case pdfcore.Dict:
		dict = v
	default:
		s.droppedFields++
		return nil, false, nil
	}

	kidsObj, hasKids := dict.Get("Kids")
	var kids []pdfcore.Object
	if hasKids {
		resolvedKids, err := s.doc.file.Resolve(kidsObj)
		if err == nil {
			if arr, ok := resolvedKids.(pdfcore.Array); ok {
				kids = arr
			}
		}
	}
	var fieldKids []pdfcore.Object
	var widgetKids []pdfcore.Object
	for _, kid := range kids {
		kidDict, _, ok := resolveFormObject(s.doc, kid)
		if !ok {
			continue
		}
		_, hasT := kidDict.Get("T")
		_, kidHasKids := kidDict.Get("Kids")
		subtype, _ := kidDict.NameValue("Subtype")
		if hasT || (kidHasKids && subtype != "Widget") {
			fieldKids = append(fieldKids, kid)
		} else {
			widgetKids = append(widgetKids, kid)
		}
	}

	if len(fieldKids) > 0 {
		newKids := make(pdfcore.Array, 0, len(fieldKids)+len(widgetKids))
		for _, kid := range fieldKids {
			newKid, keep, err := s.pruneFieldNode(kid, depth+1)
			if err != nil {
				return nil, false, err
			}
			if keep && newKid != nil {
				newKids = append(newKids, newKid)
			}
		}
		for _, kid := range widgetKids {
			if s.widgetDropped(kid) {
				continue
			}
			newKids = append(newKids, kid)
		}
		if len(newKids) == 0 {
			s.droppedFields++
			return nil, false, nil
		}
		if len(newKids) != len(kids) {
			dict["Kids"] = newKids
			if nodeRef.Num > 0 {
				s.doc.file.SetObject(nodeRef.Num, dict)
			}
		}
		if nodeRef.Num > 0 {
			return nodeRef, true, nil
		}
		return dict, true, nil
	}

	if len(widgetKids) > 0 {
		newKids := make(pdfcore.Array, 0, len(widgetKids))
		for _, kid := range widgetKids {
			if s.widgetDropped(kid) {
				continue
			}
			newKids = append(newKids, kid)
		}
		if len(newKids) == 0 {
			s.droppedFields++
			return nil, false, nil
		}
		if len(newKids) != len(widgetKids) {
			dict["Kids"] = newKids
			if nodeRef.Num > 0 {
				s.doc.file.SetObject(nodeRef.Num, dict)
			}
		}
		if nodeRef.Num > 0 {
			return nodeRef, true, nil
		}
		return dict, true, nil
	}

	// A terminal field with no Kids may itself be a widget (merged field and
	// widget dictionary).
	if _, hasRect := dict.Get("Rect"); hasRect {
		if s.dropWidget != nil && s.dropWidget(nodeRef, dict) {
			if nodeRef.Num > 0 {
				s.droppedWidgetRefs[nodeRef.Num] = true
			}
			s.droppedFields++
			return nil, false, nil
		}
	}
	if _, hasP := dict.Get("P"); hasP && len(kids) == 0 {
		if s.dropWidget != nil && s.dropWidget(nodeRef, dict) {
			if nodeRef.Num > 0 {
				s.droppedWidgetRefs[nodeRef.Num] = true
			}
			s.droppedFields++
			return nil, false, nil
		}
	}
	if nodeRef.Num > 0 {
		return nodeRef, true, nil
	}
	return dict, true, nil
}

func (s *formPruneState) widgetDropped(kid pdfcore.Object) bool {
	kidDict, kidRef, ok := resolveFormObject(s.doc, kid)
	if !ok {
		return true
	}
	if s.dropWidget != nil && s.dropWidget(kidRef, kidDict) {
		if kidRef.Num > 0 {
			s.droppedWidgetRefs[kidRef.Num] = true
		}
		return true
	}
	return false
}

func resolveFormObject(doc *Document, obj pdfcore.Object) (pdfcore.Dict, pdfcore.Ref, bool) {
	var ref pdfcore.Ref
	switch v := obj.(type) {
	case pdfcore.Ref:
		ref = v
		resolved, err := doc.file.Resolve(v)
		if err != nil {
			return nil, ref, false
		}
		dict, ok := resolved.(pdfcore.Dict)
		return dict, ref, ok
	case pdfcore.Dict:
		return v, ref, true
	default:
		return nil, ref, false
	}
}

func pruneFormFieldsInDst(doc *Document, fieldsObj pdfcore.Object, drop widgetDropFunc) ([]pdfcore.Object, int, map[int]bool, error) {
	if fieldsObj == nil || pdfcore.IsNull(fieldsObj) {
		return nil, 0, map[int]bool{}, nil
	}
	resolved, err := doc.file.Resolve(fieldsObj)
	if err != nil {
		return nil, 0, map[int]bool{}, err
	}
	if pdfcore.IsNull(resolved) {
		return nil, 0, map[int]bool{}, nil
	}
	fields, ok := resolved.(pdfcore.Array)
	if !ok {
		return nil, 0, map[int]bool{}, fmt.Errorf("AcroForm Fields is not an array")
	}
	state := &formPruneState{
		doc:               doc,
		dropWidget:        drop,
		droppedWidgetRefs: make(map[int]bool),
	}
	live := make([]pdfcore.Object, 0, len(fields))
	for _, field := range fields {
		newObj, keep, err := state.pruneFieldNode(field, 0)
		if err != nil {
			return nil, state.droppedFields, state.droppedWidgetRefs, err
		}
		if keep && newObj != nil {
			live = append(live, newObj)
		}
	}
	return live, state.droppedFields, state.droppedWidgetRefs, nil
}

type fieldRename struct {
	oldName string
	newName string
}

func joinFieldName(parent, partial string) string {
	if parent == "" {
		return partial
	}
	if partial == "" {
		return parent
	}
	return parent + "." + partial
}

func renameFormFieldsInDst(doc *Document, fields []pdfcore.Object, used map[string]bool) ([]fieldRename, error) {
	var renames []fieldRename
	visited := make(map[int]bool)
	var walk func(obj pdfcore.Object, parent string, depth int) error
	walk = func(obj pdfcore.Object, parent string, depth int) error {
		if depth > 64 || obj == nil || pdfcore.IsNull(obj) {
			return nil
		}
		dict, ref, ok := resolveFormObject(doc, obj)
		if !ok {
			return nil
		}
		if ref.Num > 0 {
			if visited[ref.Num] {
				return nil
			}
			visited[ref.Num] = true
		}
		partial, _ := dict.TextValue("T")
		full := joinFieldName(parent, partial)

		kidsObj, hasKids := dict.Get("Kids")
		var kids []pdfcore.Object
		if hasKids {
			if resolvedKids, err := doc.file.Resolve(kidsObj); err == nil {
				if arr, ok := resolvedKids.(pdfcore.Array); ok {
					kids = arr
				}
			}
		}
		var fieldKids []pdfcore.Object
		for _, kid := range kids {
			kidDict, _, ok := resolveFormObject(doc, kid)
			if !ok {
				continue
			}
			_, hasT := kidDict.Get("T")
			_, kidHasKids := kidDict.Get("Kids")
			subtype, _ := kidDict.NameValue("Subtype")
			if hasT || (kidHasKids && subtype != "Widget") {
				fieldKids = append(fieldKids, kid)
			}
		}
		if len(fieldKids) > 0 {
			for _, kid := range fieldKids {
				if err := walk(kid, full, depth+1); err != nil {
					return err
				}
			}
			return nil
		}

		name := full
		if name == "" {
			if alt, ok := dict.TextValue("TU"); ok && alt != "" {
				name = alt
			}
		}
		if name == "" {
			return nil
		}
		if !used[name] {
			used[name] = true
			return nil
		}
		basePartial := partial
		if basePartial == "" {
			basePartial = "field"
		}
		for n := 2; ; n++ {
			candidatePartial := fmt.Sprintf("%s_%d", basePartial, n)
			candidateFull := joinFieldName(parent, candidatePartial)
			if used[candidateFull] {
				continue
			}
			dict["T"] = pdfcore.EncodeTextString(candidatePartial)
			if ref.Num > 0 {
				doc.file.SetObject(ref.Num, dict)
			}
			used[candidateFull] = true
			renames = append(renames, fieldRename{oldName: name, newName: candidateFull})
			return nil
		}
	}
	for _, field := range fields {
		if err := walk(field, "", 0); err != nil {
			return renames, err
		}
	}
	return renames, nil
}

func collectFormFieldRefsInDst(doc *Document, fields []pdfcore.Object) (map[int]bool, error) {
	live := make(map[int]bool)
	visited := make(map[int]bool)
	var walk func(obj pdfcore.Object, depth int) error
	walk = func(obj pdfcore.Object, depth int) error {
		if depth > 64 || obj == nil || pdfcore.IsNull(obj) {
			return nil
		}
		if ref, ok := obj.(pdfcore.Ref); ok && ref.Num > 0 {
			live[ref.Num] = true
			if visited[ref.Num] {
				return nil
			}
			visited[ref.Num] = true
		}
		dict, _, ok := resolveFormObject(doc, obj)
		if !ok {
			return nil
		}
		kidsObj, hasKids := dict.Get("Kids")
		if !hasKids {
			return nil
		}
		resolvedKids, err := doc.file.Resolve(kidsObj)
		if err != nil {
			return nil
		}
		kids, ok := resolvedKids.(pdfcore.Array)
		if !ok {
			return nil
		}
		for _, kid := range kids {
			if err := walk(kid, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	for _, field := range fields {
		if err := walk(field, 0); err != nil {
			return live, err
		}
	}
	return live, nil
}

func removeAnnotationRefs(doc *Document, pageRefs []pdfcore.Ref, remove map[int]bool) error {
	if len(remove) == 0 {
		return nil
	}
	for _, pageRef := range pageRefs {
		obj, err := doc.file.GetObject(pageRef.Num)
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
		resolved, err := doc.file.Resolve(annotsObj)
		if err != nil {
			continue
		}
		annots, ok := resolved.(pdfcore.Array)
		if !ok {
			continue
		}
		kept := make(pdfcore.Array, 0, len(annots))
		changed := false
		for _, item := range annots {
			if ref, ok := item.(pdfcore.Ref); ok && remove[ref.Num] {
				changed = true
				continue
			}
			kept = append(kept, item)
		}
		if !changed {
			continue
		}
		if len(kept) == 0 {
			delete(pageDict, "Annots")
		} else {
			pageDict["Annots"] = kept
		}
		doc.file.SetObject(pageRef.Num, pageDict)
	}
	return nil
}

func (c *carryContext) isDroppedWidgetCross(ref pdfcore.Ref, dict pdfcore.Dict) bool {
	if pObj, ok := dict.Get("P"); ok {
		if pRef, ok := pObj.(pdfcore.Ref); ok {
			if c.blockedRef.Num != 0 && pRef.Num == c.blockedRef.Num {
				return true
			}
			resolved, err := c.dst.file.Resolve(pRef)
			if err == nil && pdfcore.IsNull(resolved) {
				return true
			}
			if !c.newPageRefSet[pRef.Num] {
				return true
			}
			return false
		}
	}
	return false
}

func (c *carryContext) carryAcroForm() error {
	formObj, ok := c.src.catalog.Get("AcroForm")
	if !ok || pdfcore.IsNull(formObj) {
		return nil
	}
	c.op.forms.hadForm = true
	copiedObj, err := c.im.importObject(formObj)
	if err != nil {
		c.op.report.warn(OperationWarningForms, "%sAcroForm dropped: %v", c.prefix(), err)
		c.op.report.drop("forms")
		return nil
	}
	resolved, err := c.dst.file.Resolve(copiedObj)
	if err != nil {
		c.op.report.warn(OperationWarningForms, "%sAcroForm dropped: %v", c.prefix(), err)
		c.op.report.drop("forms")
		return nil
	}
	formDict, ok := resolved.(pdfcore.Dict)
	if !ok {
		c.op.report.warn(OperationWarningForms, "%sAcroForm is not a dictionary and was dropped", c.prefix())
		c.op.report.drop("forms")
		return nil
	}
	if _, hasXFA := formDict.Get("XFA"); hasXFA {
		delete(formDict, "XFA")
		c.op.report.warn(OperationWarningForms, "%sXFA form data dropped because it cannot be safely remapped", c.prefix())
	}
	var liveFields []pdfcore.Object
	if fieldsObj, ok := formDict.Get("Fields"); ok {
		var dropped int
		var droppedWidgets map[int]bool
		liveFields, dropped, droppedWidgets, err = pruneFormFieldsInDst(c.dst, fieldsObj, c.isDroppedWidgetCross)
		if err != nil {
			c.op.report.warn(OperationWarningForms, "%sAcroForm fields dropped: %v", c.prefix(), err)
			c.op.report.drop("forms")
			return nil
		}
		if dropped > 0 {
			c.op.forms.droppedFields += dropped
			c.op.report.warn(OperationWarningForms, "%sdropped %d form field(s) whose widget pages were removed", c.prefix(), dropped)
		}
		if len(droppedWidgets) > 0 {
			_ = removeAnnotationRefs(c.dst, c.newPageRefs, droppedWidgets)
		}
	}
	if len(liveFields) > 0 {
		renamed, err := renameFormFieldsInDst(c.dst, liveFields, c.op.forms.usedNames)
		if err != nil {
			c.op.report.warn(OperationWarningForms, "%sform field rename failed: %v", c.prefix(), err)
		}
		for _, rename := range renamed {
			c.op.report.warn(OperationWarningForms, "%srenamed duplicate form field %q to %q", c.prefix(), rename.oldName, rename.newName)
		}
	}

	for _, key := range sortedDictKeys(formDict) {
		switch key {
		case "Fields", "CO", "DR", "XFA", "NeedAppearances":
			continue
		}
		value := formDict[key]
		if existing, ok := c.op.forms.base[key]; ok {
			if canonicalObjectHash(c.dst, existing) != canonicalObjectHash(c.dst, value) {
				c.op.report.warn(OperationWarningForms, "%sAcroForm /%s differs from the first document; keeping the first value", c.prefix(), key)
			}
		} else {
			c.op.forms.base[key] = value
		}
	}
	if needObj, ok := formDict.Get("NeedAppearances"); ok {
		if boolVal, ok := needObj.(pdfcore.Bool); ok {
			c.op.forms.needAppearancesExplicit = true
			if boolVal {
				c.op.forms.needAppearances = true
			}
		}
	}
	if drObj, ok := formDict.Get("DR"); ok {
		resolvedDR, err := c.dst.file.Resolve(drObj)
		if err == nil {
			if dr, ok := resolvedDR.(pdfcore.Dict); ok {
				c.mergeFormDR(dr)
			}
		}
	}
	if coObj, ok := formDict.Get("CO"); ok {
		if resolvedCO, err := c.dst.file.Resolve(coObj); err == nil {
			if arr, ok := resolvedCO.(pdfcore.Array); ok {
				c.op.forms.co = append(c.op.forms.co, arr...)
			}
		}
	}
	c.op.forms.fields = append(c.op.forms.fields, liveFields...)
	return nil
}

func (c *carryContext) mergeFormDR(dr pdfcore.Dict) {
	for _, key := range sortedDictKeys(dr) {
		resolved, err := c.dst.file.Resolve(dr[key])
		if err == nil {
			if nested, ok := resolved.(pdfcore.Dict); ok {
				existing := c.op.forms.dr[key]
				if existing == nil {
					existing = make(pdfcore.Dict)
				}
				for _, entryKey := range sortedDictKeys(nested) {
					value := nested[entryKey]
					if prev, ok := existing[entryKey]; ok {
						if canonicalObjectHash(c.dst, prev) != canonicalObjectHash(c.dst, value) {
							c.op.report.warn(OperationWarningForms, "%sAcroForm /DR/%s/%s differs from the first document; keeping the first value", c.prefix(), key, entryKey)
						}
						continue
					}
					existing[entryKey] = value
				}
				c.op.forms.dr[key] = existing
				continue
			}
		}
		if _, ok := c.op.forms.drOther[key]; !ok {
			c.op.forms.drOther[key] = dr[key]
		}
	}
}

func (op *operationCarry) writeAcroForm() error {
	if len(op.forms.fields) == 0 {
		if op.forms.hadForm {
			op.report.warn(OperationWarningForms, "all form fields were dropped; AcroForm was removed")
			op.report.drop("forms")
		}
		return nil
	}
	liveRefs, err := collectFormFieldRefsInDst(op.out, op.forms.fields)
	if err != nil {
		op.report.warn(OperationWarningForms, "form field collection failed: %v", err)
	}
	dict := make(pdfcore.Dict, len(op.forms.base)+4)
	for key, value := range op.forms.base {
		dict[key] = value
	}
	dict["Fields"] = pdfcore.Array(op.forms.fields)
	if len(op.forms.co) > 0 {
		co := make(pdfcore.Array, 0, len(op.forms.co))
		seen := make(map[string]bool)
		for _, item := range op.forms.co {
			if ref, ok := item.(pdfcore.Ref); ok {
				if !liveRefs[ref.Num] {
					continue
				}
				key := fmt.Sprintf("r:%d", ref.Num)
				if seen[key] {
					continue
				}
				seen[key] = true
				co = append(co, item)
				continue
			}
			if _, ok := item.(pdfcore.Dict); ok {
				co = append(co, item)
			}
		}
		if len(co) > 0 {
			dict["CO"] = co
		}
	}
	if len(op.forms.dr) > 0 || len(op.forms.drOther) > 0 {
		dr := make(pdfcore.Dict, len(op.forms.dr)+len(op.forms.drOther))
		for key, nested := range op.forms.dr {
			dr[key] = nested
		}
		for key, value := range op.forms.drOther {
			if _, exists := dr[key]; !exists {
				dr[key] = value
			}
		}
		dict["DR"] = dr
	}
	if op.forms.needAppearancesExplicit {
		dict["NeedAppearances"] = pdfcore.Bool(op.forms.needAppearances)
	}
	ref := op.out.file.AddObject(dict)
	op.out.catalog["AcroForm"] = ref
	op.report.preserve("forms")
	return nil
}
