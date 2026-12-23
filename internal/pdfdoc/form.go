package pdfdoc

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// Form field types.
const (
	FormFieldTypeText     = "text"
	FormFieldTypeCheckbox = "checkbox"
	FormFieldTypeRadio    = "radio"
	FormFieldTypeCombo    = "combo"
	FormFieldTypeList     = "list"
)

// Form field flags from the PDF specification.
const (
	ffReadOnly    = 1 << 0
	ffRequired    = 1 << 1
	ffMultiline   = 1 << 12
	ffRadio       = 1 << 15
	ffPushButton  = 1 << 16
	ffCombo       = 1 << 17
	ffMultiSelect = 1 << 21
)

// FormField is one AcroForm field.
type FormField struct {
	Name     string
	Type     string
	Value    any
	Options  []string
	Required bool
	ReadOnly bool
	Locked   bool
	Page     int
	Pages    []int

	fieldRef  pdfcore.Ref
	fieldDict pdfcore.Dict
	flags     int64
	widgets   []formWidget
}

type formWidget struct {
	ref  pdfcore.Ref
	dict pdfcore.Dict
	page int
}

type formInherited struct {
	ft       string
	flags    int64
	value    pdfcore.Object
	defValue pdfcore.Object
	opt      pdfcore.Array
	maxLen   int64
	da       string
}

// FormFields returns every AcroForm field in the document.
func (d *Document) FormFields() ([]FormField, error) {
	acroForm, err := d.acroForm()
	if err != nil || acroForm == nil {
		return nil, err
	}
	fieldsArray, _ := acroForm.ArrayValue("Fields")
	if len(fieldsArray) == 0 {
		return nil, nil
	}
	pageByAnnot := make(map[int]int)
	for i, page := range d.pages {
		if annots, err := d.pageAnnotations(page); err == nil {
			for _, ref := range annots {
				pageByAnnot[ref.Num] = i + 1
			}
		}
	}
	pageByPRef := make(map[int]int)
	for i, page := range d.pages {
		pageByPRef[page.Ref.Num] = i + 1
	}
	var out []FormField
	for _, fieldObj := range fieldsArray {
		if err := d.walkFormField(fieldObj, "", formInherited{}, pageByAnnot, pageByPRef, &out, 0); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Page != out[j].Page {
			return out[i].Page < out[j].Page
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

func (d *Document) acroForm() (pdfcore.Dict, error) {
	obj, ok := d.catalog.Get("AcroForm")
	if !ok {
		return nil, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil, err
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, nil
	}
	return dict, nil
}

func (d *Document) walkFormField(fieldObj pdfcore.Object, parentName string, inherited formInherited, pageByAnnot, pageByPRef map[int]int, out *[]FormField, depth int) error {
	if depth > 64 {
		return nil
	}
	ref, isRef := fieldObj.(pdfcore.Ref)
	if !isRef {
		if dict, ok := fieldObj.(pdfcore.Dict); ok {
			ref = d.file.AddObject(dict)
		} else {
			return nil
		}
	}
	obj, err := d.file.GetObject(ref.Num)
	if err != nil {
		return err
	}
	dict, ok := obj.(pdfcore.Dict)
	if !ok {
		return nil
	}
	name := parentName
	if partial, ok := dict.TextValue("T"); ok && partial != "" {
		if parentName == "" {
			name = partial
		} else {
			name = parentName + "." + partial
		}
	}
	attrs := inherited
	if ft, ok := dict.NameValue("FT"); ok {
		attrs.ft = ft
	}
	if value, ok := dict.IntValue("Ff"); ok {
		attrs.flags = value
	}
	if value, ok := dict.Get("V"); ok {
		attrs.value = value
	}
	if value, ok := dict.Get("DV"); ok {
		attrs.defValue = value
	}
	if value, ok := dict.ArrayValue("Opt"); ok {
		attrs.opt = value
	}
	if value, ok := dict.IntValue("MaxLen"); ok {
		attrs.maxLen = value
	}
	if value, ok := dict.TextValue("DA"); ok {
		attrs.da = value
	}

	kids, _ := dict.ArrayValue("Kids")
	var widgets []formWidget
	hasChildFields := false
	for _, kid := range kids {
		kidRef, isRef := kid.(pdfcore.Ref)
		if !isRef {
			if kidDict, ok := kid.(pdfcore.Dict); ok {
				kidRef = d.file.AddObject(kidDict)
			} else {
				continue
			}
		}
		kidObj, err := d.file.GetObject(kidRef.Num)
		if err != nil {
			continue
		}
		kidDict, ok := kidObj.(pdfcore.Dict)
		if !ok {
			continue
		}
		_, hasT := kidDict.Get("T")
		_, hasKids := kidDict.Get("Kids")
		subtype, _ := kidDict.NameValue("Subtype")
		if hasT || (hasKids && subtype != "Widget") {
			hasChildFields = true
			if err := d.walkFormField(kidRef, name, attrs, pageByAnnot, pageByPRef, out, depth+1); err != nil {
				return err
			}
			continue
		}
		widgets = append(widgets, formWidget{ref: kidRef, dict: kidDict, page: d.widgetPage(kidDict, kidRef, pageByAnnot, pageByPRef)})
	}
	if hasChildFields {
		return nil
	}
	if attrs.ft == "" {
		return nil
	}
	if len(widgets) == 0 {
		if _, hasRect := dict.Get("Rect"); hasRect {
			widgets = append(widgets, formWidget{ref: ref, dict: dict, page: d.widgetPage(dict, ref, pageByAnnot, pageByPRef)})
		}
	}
	field := FormField{
		Name:      name,
		Required:  attrs.flags&ffRequired != 0,
		ReadOnly:  attrs.flags&ffReadOnly != 0,
		Locked:    attrs.flags&ffReadOnly != 0,
		fieldRef:  ref,
		fieldDict: dict,
		flags:     attrs.flags,
		widgets:   widgets,
	}
	if field.Name == "" {
		if alt, ok := dict.TextValue("TU"); ok {
			field.Name = alt
		}
	}
	switch attrs.ft {
	case "Tx":
		field.Type = FormFieldTypeText
		field.Value = d.formTextValue(attrs.value)
	case "Btn":
		if attrs.flags&ffPushButton != 0 {
			return nil
		}
		if attrs.flags&ffRadio != 0 {
			field.Type = FormFieldTypeRadio
			field.Value = d.formNameOrText(attrs.value)
			field.Options = d.formOptions(attrs.opt, widgets)
		} else {
			field.Type = FormFieldTypeCheckbox
			value := d.formNameOrText(attrs.value)
			field.Value = value != "" && value != "Off"
		}
	case "Ch":
		if attrs.flags&ffCombo != 0 {
			field.Type = FormFieldTypeCombo
			field.Value = d.formTextValue(attrs.value)
			field.Options = d.formOptions(attrs.opt, nil)
		} else {
			field.Type = FormFieldTypeList
			field.Options = d.formOptions(attrs.opt, nil)
			values := d.formListValues(attrs.value)
			if len(values) <= 1 {
				if len(values) == 1 {
					field.Value = values[0]
				} else {
					field.Value = ""
				}
			} else {
				field.Value = values
			}
		}
	case "Sig":
		return nil
	default:
		field.Type = FormFieldTypeText
		field.Value = d.formTextValue(attrs.value)
	}
	seenPages := make(map[int]bool)
	for _, widget := range widgets {
		if widget.page > 0 && !seenPages[widget.page] {
			seenPages[widget.page] = true
			field.Pages = append(field.Pages, widget.page)
		}
	}
	sort.Ints(field.Pages)
	if len(field.Pages) > 0 {
		field.Page = field.Pages[0]
	}
	*out = append(*out, field)
	return nil
}

func (d *Document) widgetPage(widget pdfcore.Dict, ref pdfcore.Ref, pageByAnnot, pageByPRef map[int]int) int {
	if p, ok := widget.RefValue("P"); ok {
		if page := pageByPRef[p.Num]; page > 0 {
			return page
		}
	}
	if page := pageByAnnot[ref.Num]; page > 0 {
		return page
	}
	return 0
}

func (d *Document) formTextValue(obj pdfcore.Object) string {
	if obj == nil {
		return ""
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return ""
	}
	switch value := resolved.(type) {
	case pdfcore.String:
		return pdfcore.DecodeTextString(value.Value)
	case pdfcore.Name:
		return string(value)
	}
	return ""
}

func (d *Document) formNameOrText(obj pdfcore.Object) string {
	return d.formTextValue(obj)
}

func (d *Document) formListValues(obj pdfcore.Object) []string {
	if obj == nil {
		return nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return nil
	}
	switch value := resolved.(type) {
	case pdfcore.Array:
		out := make([]string, 0, len(value))
		for _, item := range value {
			out = append(out, d.formTextValue(item))
		}
		return out
	case pdfcore.String:
		text := pdfcore.DecodeTextString(value.Value)
		if text == "" {
			return nil
		}
		return []string{text}
	case pdfcore.Name:
		return []string{string(value)}
	}
	return nil
}

func (d *Document) formOptions(opt pdfcore.Array, widgets []formWidget) []string {
	var out []string
	for _, item := range opt {
		resolved, err := d.file.Resolve(item)
		if err != nil {
			continue
		}
		switch value := resolved.(type) {
		case pdfcore.String:
			out = append(out, pdfcore.DecodeTextString(value.Value))
		case pdfcore.Name:
			out = append(out, string(value))
		case pdfcore.Array:
			if len(value) >= 2 {
				out = append(out, d.formTextValue(value[1]))
			} else if len(value) == 1 {
				out = append(out, d.formTextValue(value[0]))
			}
		}
	}
	if len(out) == 0 {
		seen := make(map[string]bool)
		for _, widget := range widgets {
			apObj, ok := widget.dict.Get("AP")
			if !ok {
				continue
			}
			resolved, err := d.file.Resolve(apObj)
			if err != nil {
				continue
			}
			ap, ok := resolved.(pdfcore.Dict)
			if !ok {
				continue
			}
			nObj, ok := ap.Get("N")
			if !ok {
				continue
			}
			resolvedN, err := d.file.Resolve(nObj)
			if err != nil {
				continue
			}
			if normal, ok := resolvedN.(pdfcore.Dict); ok {
				for key := range normal {
					if key != "Off" && !seen[key] {
						seen[key] = true
						out = append(out, key)
					}
				}
			}
		}
	}
	return out
}

// FillForm updates the given fields, generating simple appearance streams for
// text and combo boxes.
func (d *Document) FillForm(values map[string]any) error {
	fields, err := d.FormFields()
	if err != nil {
		return err
	}
	byName := make(map[string]*FormField, len(fields))
	for i := range fields {
		byName[fields[i].Name] = &fields[i]
	}
	for name, rawValue := range values {
		field, ok := byName[name]
		if !ok {
			return fmt.Errorf("pdfdoc: unknown form field %q", name)
		}
		switch field.Type {
		case FormFieldTypeText:
			text, err := coerceTextValue(rawValue)
			if err != nil {
				return fmt.Errorf("pdfdoc: field %q: %w", name, err)
			}
			field.fieldDict["V"] = pdfcore.EncodeTextString(text)
			if err := d.updateFieldAppearances(field, text); err != nil {
				return err
			}
		case FormFieldTypeCombo:
			text, err := coerceTextValue(rawValue)
			if err != nil {
				return fmt.Errorf("pdfdoc: field %q: %w", name, err)
			}
			field.fieldDict["V"] = pdfcore.EncodeTextString(text)
			if err := d.updateFieldAppearances(field, text); err != nil {
				return err
			}
		case FormFieldTypeCheckbox:
			checked, err := coerceBoolValue(rawValue)
			if err != nil {
				return fmt.Errorf("pdfdoc: field %q: %w", name, err)
			}
			onName := d.checkboxOnName(field)
			if checked {
				field.fieldDict["V"] = pdfcore.Name(onName)
			} else {
				field.fieldDict["V"] = pdfcore.Name("Off")
			}
			for _, widget := range field.widgets {
				state := "Off"
				if checked {
					state = widgetOnName(widget.dict, onName)
				}
				widget.dict["AS"] = pdfcore.Name(state)
				d.file.SetObject(widget.ref.Num, widget.dict)
			}
		case FormFieldTypeRadio:
			value, err := coerceTextValue(rawValue)
			if err != nil {
				return fmt.Errorf("pdfdoc: field %q: %w", name, err)
			}
			if value == "" {
				value = "Off"
			}
			field.fieldDict["V"] = pdfcore.Name(value)
			for _, widget := range field.widgets {
				state := "Off"
				if widgetHasAppearanceState(d, widget.dict, value) {
					state = value
				}
				widget.dict["AS"] = pdfcore.Name(state)
				d.file.SetObject(widget.ref.Num, widget.dict)
			}
		case FormFieldTypeList:
			selected, err := coerceStringSlice(rawValue)
			if err != nil {
				return fmt.Errorf("pdfdoc: field %q: %w", name, err)
			}
			if len(selected) == 0 {
				field.fieldDict["V"] = pdfcore.EncodeTextString("")
			} else if len(selected) == 1 {
				field.fieldDict["V"] = pdfcore.EncodeTextString(selected[0])
			} else {
				arr := make(pdfcore.Array, 0, len(selected))
				for _, item := range selected {
					arr = append(arr, pdfcore.EncodeTextString(item))
				}
				field.fieldDict["V"] = arr
			}
			indices := make(pdfcore.Array, 0, len(selected))
			for _, item := range selected {
				for index, option := range field.Options {
					if option == item {
						indices = append(indices, pdfcore.Int(index))
						break
					}
				}
			}
			if len(indices) > 0 {
				field.fieldDict["I"] = indices
			} else {
				delete(field.fieldDict, "I")
			}
		}
		d.file.SetObject(field.fieldRef.Num, field.fieldDict)
	}
	if acroForm, err := d.acroForm(); err == nil && acroForm != nil {
		// Text and combo fields get generated appearance streams; list boxes
		// rely on the viewer regenerating appearances.
		needsAppearances := false
		for _, name := range values {
			_ = name
		}
		for _, field := range fields {
			if field.Type == FormFieldTypeList {
				if _, changed := values[field.Name]; changed {
					needsAppearances = true
				}
			}
		}
		acroForm["NeedAppearances"] = pdfcore.Bool(needsAppearances)
		if ref, ok := d.catalog["AcroForm"].(pdfcore.Ref); ok {
			d.file.SetObject(ref.Num, acroForm)
		}
	}
	d.dirty = true
	return nil
}

func (d *Document) checkboxOnName(field *FormField) string {
	for _, widget := range field.widgets {
		apObj, ok := widget.dict.Get("AP")
		if !ok {
			continue
		}
		resolved, err := d.file.Resolve(apObj)
		if err != nil {
			continue
		}
		ap, ok := resolved.(pdfcore.Dict)
		if !ok {
			continue
		}
		nObj, ok := ap.Get("N")
		if !ok {
			continue
		}
		resolvedN, err := d.file.Resolve(nObj)
		if err != nil {
			continue
		}
		if normal, ok := resolvedN.(pdfcore.Dict); ok {
			for key := range normal {
				if key != "Off" {
					return key
				}
			}
		}
	}
	return "Yes"
}

func widgetOnName(widget pdfcore.Dict, fallback string) string {
	if apObj, ok := widget.Get("AP"); ok {
		if ap, ok := apObj.(pdfcore.Dict); ok {
			if nObj, ok := ap.Get("N"); ok {
				if normal, ok := nObj.(pdfcore.Dict); ok {
					for key := range normal {
						if key != "Off" {
							return key
						}
					}
				}
			}
		}
	}
	return fallback
}

func widgetHasAppearanceState(d *Document, widget pdfcore.Dict, state string) bool {
	apObj, ok := widget.Get("AP")
	if !ok {
		return false
	}
	resolved, err := d.file.Resolve(apObj)
	if err != nil {
		return false
	}
	ap, ok := resolved.(pdfcore.Dict)
	if !ok {
		return false
	}
	nObj, ok := ap.Get("N")
	if !ok {
		return false
	}
	resolvedN, err := d.file.Resolve(nObj)
	if err != nil {
		return false
	}
	if normal, ok := resolvedN.(pdfcore.Dict); ok {
		_, exists := normal[state]
		return exists
	}
	return false
}

func (d *Document) updateFieldAppearances(field *FormField, text string) error {
	for _, widget := range field.widgets {
		rectObj, ok := widget.dict.Get("Rect")
		if !ok {
			continue
		}
		rect, ok := rectFromObject(rectObj)
		if !ok {
			continue
		}
		appearance := buildFieldTextAppearance(rect, text)
		appearanceRef := d.file.AddObject(appearance)
		widget.dict["AP"] = pdfcore.Dict{"N": appearanceRef}
		d.file.SetObject(widget.ref.Num, widget.dict)
	}
	return nil
}

func buildFieldTextAppearance(rect Rect, text string) *pdfcore.Stream {
	width, height := rect.Width(), rect.Height()
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 20
	}
	fontSize := 11.0
	if maxSize := height * 0.55; maxSize < fontSize {
		fontSize = maxSize
	}
	if fontSize < 6 {
		fontSize = 6
	}
	textW := textWidth(text, fontSize)
	if textW > width-4 && textW > 0 {
		fontSize *= (width - 4) / textW
		if fontSize < 4 {
			fontSize = 4
		}
	}
	content := fmt.Sprintf("q 1 1 1 rg 0 0 %s %s re f 0 0 0 RG 0.5 w 0.25 0.25 %s %s re S Q\nBT /Helvetica %s Tf 0 0 0 rg 2 %s Td %s Tj ET\n",
		pdfcore.FormatReal(width), pdfcore.FormatReal(height),
		pdfcore.FormatReal(width-0.5), pdfcore.FormatReal(height-0.5),
		pdfcore.FormatReal(fontSize), pdfcore.FormatReal((height-fontSize)/2), pdfLiteralString(text))
	return &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":    pdfcore.Name("XObject"),
			"Subtype": pdfcore.Name("Form"),
			"BBox":    pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(width), pdfcore.Real(height)},
			"Resources": pdfcore.Dict{
				"Font": pdfcore.Dict{
					"Helvetica": pdfcore.Dict{
						"Type":     pdfcore.Name("Font"),
						"Subtype":  pdfcore.Name("Type1"),
						"BaseFont": pdfcore.Name("Helvetica"),
						"Encoding": pdfcore.Name("WinAnsiEncoding"),
					},
				},
			},
			"Filter": pdfcore.Name("FlateDecode"),
		},
		Data: deflate([]byte(content)),
	}
}

// LockFormFields marks every form field read-only and returns how many fields
// were affected.
func (d *Document) LockFormFields() (int, error) {
	fields, err := d.FormFields()
	if err != nil {
		return 0, err
	}
	count := 0
	for i := range fields {
		field := &fields[i]
		flags := field.flags | ffReadOnly
		field.fieldDict["Ff"] = pdfcore.Int(flags)
		d.file.SetObject(field.fieldRef.Num, field.fieldDict)
		for _, widget := range field.widgets {
			if widget.ref.Num != field.fieldRef.Num {
				// Widget annotations may carry their own Ff; keep them in sync.
				if value, ok := widget.dict.IntValue("Ff"); ok {
					widget.dict["Ff"] = pdfcore.Int(value | ffReadOnly)
					d.file.SetObject(widget.ref.Num, widget.dict)
				}
			}
		}
		count++
	}
	d.dirty = true
	return count, nil
}

// FlattenForm draws widget appearances into page content and removes the
// AcroForm and widget annotations.
func (d *Document) FlattenForm() error {
	fields, err := d.FormFields()
	if err != nil {
		return err
	}
	for i := range fields {
		field := &fields[i]
		for _, widget := range field.widgets {
			if widget.page < 1 || widget.page > len(d.pages) {
				continue
			}
			page := d.pages[widget.page-1]
			appearance, ok := d.annotationAppearance(widget.dict)
			if ok {
				rect := Rect{X1: 0, Y1: 0, X2: 20, Y2: 20}
				if rectObj, ok := widget.dict.Get("Rect"); ok {
					if parsed, ok := rectFromObject(rectObj); ok {
						rect = parsed
					}
				}
				if err := d.drawFormAtRect(page, appearance, rect); err != nil {
					return err
				}
			}
			d.removeAnnotationRef(page, widget.ref)
		}
	}
	delete(d.catalog, "AcroForm")
	d.file.SetObject(d.catalogRef.Num, d.catalog)
	d.dirty = true
	return nil
}

func (d *Document) removeAnnotationRef(page *Page, target pdfcore.Ref) {
	obj, ok := page.Dict.Get("Annots")
	if !ok {
		return
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		return
	}
	filtered := make(pdfcore.Array, 0, len(arr))
	for _, item := range arr {
		if ref, ok := item.(pdfcore.Ref); ok && ref.Num == target.Num {
			continue
		}
		filtered = append(filtered, item)
	}
	if len(filtered) == 0 {
		delete(page.Dict, "Annots")
	} else {
		page.Dict["Annots"] = filtered
	}
	d.file.SetObject(page.Ref.Num, page.Dict)
}

func coerceTextValue(value any) (string, error) {
	switch v := value.(type) {
	case string:
		return v, nil
	case fmt.Stringer:
		return v.String(), nil
	case int, int64, float64, bool:
		return fmt.Sprint(v), nil
	case nil:
		return "", nil
	default:
		return "", errors.New("expected a text value")
	}
}

func coerceBoolValue(value any) (bool, error) {
	switch v := value.(type) {
	case bool:
		return v, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "true", "yes", "on", "1":
			return true, nil
		case "false", "no", "off", "0", "":
			return false, nil
		}
	}
	return false, errors.New("expected a boolean value")
}

func coerceStringSlice(value any) ([]string, error) {
	switch v := value.(type) {
	case []string:
		return v, nil
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			text, err := coerceTextValue(item)
			if err != nil {
				return nil, err
			}
			out = append(out, text)
		}
		return out, nil
	case string:
		if v == "" {
			return nil, nil
		}
		return []string{v}, nil
	case nil:
		return nil, nil
	}
	return nil, errors.New("expected a string or list of strings")
}

// ExportFormJSON renders the form fields as a pdfcpu-compatible JSON document.
func (d *Document) ExportFormJSON() ([]byte, error) {
	fields, err := d.FormFields()
	if err != nil {
		return nil, err
	}
	meta, _ := d.Metadata()
	form := map[string]any{"pages": map[string]any{}, "filename": ""}
	var textFields, checkboxes, radios, combos, lists []any
	for i := range fields {
		field := &fields[i]
		base := map[string]any{
			"pages":  field.Pages,
			"id":     field.Name,
			"name":   field.Name,
			"locked": field.Locked,
		}
		switch field.Type {
		case FormFieldTypeText:
			entry := cloneMap(base)
			entry["value"] = field.Value
			entry["multiline"] = field.flags&ffMultiline != 0
			textFields = append(textFields, entry)
		case FormFieldTypeCheckbox:
			entry := cloneMap(base)
			entry["value"] = field.Value
			entry["default"] = false
			checkboxes = append(checkboxes, entry)
		case FormFieldTypeRadio:
			entry := cloneMap(base)
			entry["value"] = field.Value
			entry["options"] = field.Options
			radios = append(radios, entry)
		case FormFieldTypeCombo:
			entry := cloneMap(base)
			entry["value"] = field.Value
			entry["options"] = field.Options
			entry["editable"] = true
			combos = append(combos, entry)
		case FormFieldTypeList:
			entry := cloneMap(base)
			values, _ := field.Value.([]string)
			entry["values"] = values
			entry["options"] = field.Options
			entry["multi"] = field.flags&ffMultiSelect != 0
			lists = append(lists, entry)
		}
	}
	if len(textFields) > 0 {
		form["textfield"] = textFields
	}
	if len(checkboxes) > 0 {
		form["checkbox"] = checkboxes
	}
	if len(radios) > 0 {
		form["radiobuttongroup"] = radios
	}
	if len(combos) > 0 {
		form["combobox"] = combos
	}
	if len(lists) > 0 {
		form["listbox"] = lists
	}
	doc := map[string]any{
		"header": map[string]any{
			"source":   "",
			"version":  "1.0",
			"creation": time.Now().Format(time.RFC3339),
			"title":    meta.Title,
			"author":   meta.Author,
		},
		"forms": []any{form},
	}
	return json.MarshalIndent(doc, "", "  ")
}

func cloneMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source)+4)
	for key, value := range source {
		out[key] = value
	}
	return out
}

// ParseFormJSONValues decodes a pdfcpu-compatible form JSON document into a
// field-name to value map.
func ParseFormJSONValues(raw []byte) (map[string]any, error) {
	var group struct {
		Forms []struct {
			TextFields []struct {
				Name, ID string
				Value    any `json:"value"`
			} `json:"textfield"`
			DateFields []struct {
				Name, ID string
				Value    any `json:"value"`
			} `json:"datefield"`
			CheckBoxes []struct {
				Name, ID string
				Value    any `json:"value"`
			} `json:"checkbox"`
			RadioButtonGroups []struct {
				Name, ID string
				Value    any `json:"value"`
			} `json:"radiobuttongroup"`
			ComboBoxes []struct {
				Name, ID string
				Value    any `json:"value"`
			} `json:"combobox"`
			ListBoxes []struct {
				Name, ID string
				Values   []string `json:"values"`
			} `json:"listbox"`
		} `json:"forms"`
	}
	if err := json.Unmarshal(raw, &group); err != nil {
		return nil, err
	}
	if len(group.Forms) == 0 {
		return nil, errors.New("pdfdoc: form JSON has no forms")
	}
	values := make(map[string]any)
	form := group.Forms[0]
	add := func(name, id string, value any) {
		key := strings.TrimSpace(name)
		if key == "" {
			key = strings.TrimSpace(id)
		}
		if key != "" {
			values[key] = value
		}
	}
	for _, f := range form.TextFields {
		add(f.Name, f.ID, f.Value)
	}
	for _, f := range form.DateFields {
		add(f.Name, f.ID, f.Value)
	}
	for _, f := range form.CheckBoxes {
		add(f.Name, f.ID, f.Value)
	}
	for _, f := range form.RadioButtonGroups {
		add(f.Name, f.ID, f.Value)
	}
	for _, f := range form.ComboBoxes {
		add(f.Name, f.ID, f.Value)
	}
	for _, f := range form.ListBoxes {
		if len(f.Values) == 1 {
			add(f.Name, f.ID, f.Values[0])
		} else {
			add(f.Name, f.ID, f.Values)
		}
	}
	return values, nil
}

// formIndexString is a small helper used in diagnostics.
func formIndexString(index int) string { return strconv.Itoa(index) }
