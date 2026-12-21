package pdfgen

import (
	"errors"
	"strings"
	"testing"
)

func objectsContaining(t *testing.T, data []byte, needle string) []pdfObject {
	t.Helper()
	var out []pdfObject
	for _, obj := range parsePDFObjects(t, data) {
		if strings.Contains(obj.body, needle) {
			out = append(out, obj)
		}
	}
	return out
}

func TestAcroFormFieldsAndAppearances(t *testing.T) {
	doc := mustDocument(t, WithUnit(UnitMillimeter), WithDeterministicOutput(true), WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddFormField(FormField{
		Name: "full_name", Type: FormFieldText, X: 20, Y: 20, Width: 80, Height: 10,
		Value: "Ada Lovelace", Required: true, FontSize: 12,
		FillColor: RGB(240, 245, 255), BorderColor: RGB(40, 60, 100), BorderWidth: 0.5,
	}); err != nil {
		t.Fatalf("text field: %v", err)
	}
	if err := doc.AddFormField(FormField{
		Name: "bio", Type: FormFieldText, X: 20, Y: 35, Width: 80, Height: 25,
		Value: "First line of the biography with enough words to wrap", Multiline: true, ReadOnly: true,
	}); err != nil {
		t.Fatalf("multiline field: %v", err)
	}
	if err := doc.AddFormField(FormField{
		Name: "agree", Type: FormFieldCheckbox, X: 20, Y: 65, Width: 6, Height: 6,
		Checked: true, Option: "Agree", Required: true,
	}); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	if err := doc.AddFormField(FormField{
		Name: "newsletter", Type: FormFieldCheckbox, X: 30, Y: 65, Width: 6, Height: 6,
	}); err != nil {
		t.Fatalf("unchecked checkbox: %v", err)
	}
	if err := doc.AddFormField(FormField{
		Name: "country", Type: FormFieldDropdown, X: 20, Y: 78, Width: 60, Height: 9,
		Options: []string{"Argentina", "Uruguay", "Chile"}, Value: "Uruguay",
	}); err != nil {
		t.Fatalf("dropdown: %v", err)
	}
	radioBase := FormField{Name: "plan", Type: FormFieldRadio, Y: 95, Width: 5, Height: 5}
	radioBase.X = 20
	radioBase.Option = "Basic"
	if err := doc.AddFormField(radioBase); err != nil {
		t.Fatalf("radio 1: %v", err)
	}
	radioBase.X = 30
	radioBase.Option = "Pro"
	radioBase.Checked = true
	if err := doc.AddFormField(radioBase); err != nil {
		t.Fatalf("radio 2: %v", err)
	}
	radioBase.X = 40
	radioBase.Option = "Enterprise"
	radioBase.Checked = false
	if err := doc.AddFormField(radioBase); err != nil {
		t.Fatalf("radio 3: %v", err)
	}

	data := mustBytes(t, doc)

	// Catalog and AcroForm.
	catalogs := objectsContaining(t, data, "/Type /Catalog")
	if len(catalogs) != 1 || !strings.Contains(catalogs[0].body, "/AcroForm ") {
		t.Fatalf("catalog missing AcroForm: %+v", catalogs)
	}
	acro := objectsContaining(t, data, "/NeedAppearances false")
	if len(acro) != 1 {
		t.Fatalf("AcroForm object count = %d, want 1", len(acro))
	}
	if !strings.Contains(acro[0].body, "/DA (/Helv 12 Tf 0 g)") || !strings.Contains(acro[0].body, "/DR << /Font << /Helv ") {
		t.Errorf("AcroForm missing DR/DA: %s", acro[0].body)
	}
	// Fields: text + multiline + checkbox + checkbox + dropdown + radio parent = 6.
	fieldsStart := strings.Index(acro[0].body, "/Fields [")
	fieldsEnd := fieldsStart + strings.Index(acro[0].body[fieldsStart:], "]")
	fieldsSection := acro[0].body[fieldsStart:fieldsEnd]
	if refs := strings.Count(fieldsSection, " 0 R"); refs != 6 {
		t.Errorf("AcroForm fields refs = %d, want 6: %s", refs, fieldsSection)
	}

	textFields := objectsContaining(t, data, "/FT /Tx")
	if len(textFields) != 2 {
		t.Fatalf("text field count = %d, want 2", len(textFields))
	}
	var nameField, bioField string
	for _, obj := range textFields {
		if strings.Contains(obj.body, "/T (full_name)") {
			nameField = obj.body
		}
		if strings.Contains(obj.body, "/T (bio)") {
			bioField = obj.body
		}
	}
	for _, want := range []string{
		"/Type /Annot /Subtype /Widget", "/FT /Tx", "/T (full_name)", "/V (Ada Lovelace)",
		"/Ff 2", "/DA (/Helv 12 Tf", "/AP << /N ", "/Rect [",
	} {
		if !strings.Contains(nameField, want) {
			t.Errorf("name field missing %q: %s", want, nameField)
		}
	}
	if !strings.Contains(bioField, "/T (bio)") || !strings.Contains(bioField, "/Ff 4097") {
		t.Errorf("multiline readonly field flags missing: %s", bioField)
	}

	checkboxes := objectsContaining(t, data, "/FT /Btn")
	checkboxCount, radioParentCount := 0, 0
	for _, obj := range checkboxes {
		if strings.Contains(obj.body, "/Kids [") {
			radioParentCount++
		} else {
			checkboxCount++
		}
	}
	if checkboxCount != 2 || radioParentCount != 1 {
		t.Fatalf("checkbox=%d radioParent=%d", checkboxCount, radioParentCount)
	}
	var agree, newsletter, radioParent string
	for _, obj := range checkboxes {
		switch {
		case strings.Contains(obj.body, "/T (agree)"):
			agree = obj.body
		case strings.Contains(obj.body, "/T (newsletter)"):
			newsletter = obj.body
		case strings.Contains(obj.body, "/T (plan)"):
			radioParent = obj.body
		}
	}
	for _, want := range []string{"/V /Agree", "/AS /Agree", "/Ff 2", "/N << /Agree ", "/Off "} {
		if !strings.Contains(agree, want) {
			t.Errorf("checked checkbox missing %q: %s", want, agree)
		}
	}
	for _, want := range []string{"/V /Off", "/AS /Off", "/Ff 0", "/N << /Yes ", "/Off "} {
		if !strings.Contains(newsletter, want) {
			t.Errorf("unchecked checkbox missing %q: %s", want, newsletter)
		}
	}
	for _, want := range []string{"/Ff 49152", "/T (plan)", "/V /Pro", "/Kids [", " 0 R"} {
		if !strings.Contains(radioParent, want) {
			t.Errorf("radio parent missing %q: %s", want, radioParent)
		}
	}
	if strings.Count(radioParent, " 0 R") != 3 {
		t.Errorf("radio kids count wrong: %s", radioParent)
	}
	var kids []pdfObject
	for _, obj := range objectsContaining(t, data, "/Subtype /Widget") {
		if strings.Contains(obj.body, "/Parent ") {
			kids = append(kids, obj)
		}
	}
	if len(kids) != 3 {
		t.Fatalf("radio kid count = %d, want 3", len(kids))
	}
	states := map[string]int{}
	for _, kid := range kids {
		for _, state := range []string{"/AS /Off", "/AS /Pro", "/AS /Basic", "/AS /Enterprise"} {
			if strings.Contains(kid.body, state) {
				states[state]++
			}
		}
		for _, want := range []string{"/Subtype /Widget", "/AP << /N << /", "/Off "} {
			if !strings.Contains(kid.body, want) {
				t.Errorf("radio kid missing %q: %s", want, kid.body)
			}
		}
	}
	if states["/AS /Pro"] != 1 || states["/AS /Off"] != 2 {
		t.Errorf("radio selected states = %v", states)
	}

	dropdown := objectsContaining(t, data, "/FT /Ch")
	if len(dropdown) != 1 {
		t.Fatalf("dropdown count = %d, want 1", len(dropdown))
	}
	for _, want := range []string{
		"/T (country)", "/Ff 131072", "/Opt [(Argentina) (Uruguay) (Chile)]", "/V (Uruguay)",
		"/DA (/Helv 11 Tf", "/AP << /N ",
	} {
		if !strings.Contains(dropdown[0].body, want) {
			t.Errorf("dropdown missing %q: %s", want, dropdown[0].body)
		}
	}

	// Widgets are attached to the page /Annots array.
	pages := objectsContaining(t, data, "/Type /Page ")
	annotCount := 0
	for _, page := range pages {
		if idx := strings.Index(page.body, "/Annots ["); idx >= 0 {
			section := page.body[idx:]
			end := strings.Index(section, "]")
			annotCount += strings.Count(section[:end], " 0 R")
		}
	}
	if annotCount != 8 {
		t.Errorf("page annots entries = %d, want 8", annotCount)
	}

	// Appearance streams contain rendered values and controls.
	var textAP, bioAP, dropdownAP, checkboxCheck bool
	for _, stream := range pdfStreams(t, data) {
		payload := string(stream.bytes)
		if strings.Contains(payload, "(Ada Lovelace)") && strings.Contains(payload, "/Helv 12 Tf") {
			textAP = true
		}
		if strings.Contains(payload, "(First line") || strings.Contains(payload, "(biography") {
			bioAP = true
		}
		if strings.Contains(payload, "(Uruguay)") && strings.Contains(payload, "/Helv") {
			dropdownAP = true
		}
		if strings.Contains(payload, " l S") && strings.Contains(payload, " m ") {
			checkboxCheck = true
		}
	}
	if !textAP || !bioAP || !dropdownAP || !checkboxCheck {
		t.Errorf("appearance streams: text=%v bio=%v dropdown=%v checkbox=%v", textAP, bioAP, dropdownAP, checkboxCheck)
	}
}

func TestFormFieldValidation(t *testing.T) {
	base := FormField{Name: "f", Type: FormFieldText, Width: 20, Height: 8}
	cases := []struct {
		name  string
		field FormField
	}{
		{"empty name", FormField{Type: FormFieldText, Width: 10, Height: 10}},
		{"bad type", FormField{Name: "x", Type: "slider", Width: 10, Height: 10}},
		{"zero width", FormField{Name: "x", Type: FormFieldText, Width: 0, Height: 10}},
		{"negative height", FormField{Name: "x", Type: FormFieldText, Width: 10, Height: -1}},
		{"negative font", FormField{Name: "x", Type: FormFieldText, Width: 10, Height: 10, FontSize: -1}},
		{"negative border", FormField{Name: "x", Type: FormFieldText, Width: 10, Height: 10, BorderWidth: -1}},
		{"radio without option", FormField{Name: "r", Type: FormFieldRadio, Width: 5, Height: 5}},
		{"radio Off option", FormField{Name: "r", Type: FormFieldRadio, Option: "Off", Width: 5, Height: 5}},
		{"checkbox Off option", FormField{Name: "c", Type: FormFieldCheckbox, Option: "Off", Width: 5, Height: 6}},
		{"dropdown no options", FormField{Name: "d", Type: FormFieldDropdown, Width: 20, Height: 8}},
		{"dropdown empty option", FormField{Name: "d", Type: FormFieldDropdown, Options: []string{"a", " "}, Width: 20, Height: 8}},
		{"dropdown value not in options", FormField{Name: "d", Type: FormFieldDropdown, Options: []string{"a", "b"}, Value: "c", Width: 20, Height: 8}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mustDocument(t)
			if err := d.AddFormField(tc.field); !errors.Is(err, ErrInvalidOption) {
				t.Fatalf("AddFormField error = %v, want ErrInvalidOption", err)
			}
			if !errors.Is(d.Err(), ErrInvalidOption) {
				t.Fatalf("sticky error = %v", d.Err())
			}
		})
	}

	// Duplicate field names, duplicate radio options and multiple selections.
	dup := mustDocument(t)
	if err := dup.AddFormField(base); err != nil {
		t.Fatalf("first field: %v", err)
	}
	if err := dup.AddFormField(base); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("duplicate name error = %v", err)
	}
	radio := mustDocument(t)
	rf := FormField{Name: "group", Type: FormFieldRadio, Option: "A", Width: 5, Height: 5}
	if err := radio.AddFormField(rf); err != nil {
		t.Fatalf("first radio: %v", err)
	}
	dupOpt := rf
	dupOpt.Option = "A"
	if err := radio.AddFormField(dupOpt); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("duplicate radio option error = %v", err)
	}
	// A fresh doc to test duplicate selection and option validation.
	radio2 := mustDocument(t)
	rf.Checked = true
	if err := radio2.AddFormField(rf); err != nil {
		t.Fatalf("selected radio: %v", err)
	}
	second := rf
	second.Option = "B"
	if err := radio2.AddFormField(second); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("second selected radio error = %v", err)
	}
}

func TestFormFieldOnSecondPage(t *testing.T) {
	doc := mustDocument(t, WithCompression(false))
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := doc.AddFormField(FormField{Name: "first", Type: FormFieldText, X: 10, Y: 10, Width: 40, Height: 8, Value: "one"}); err != nil {
		t.Fatalf("page 1 field: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	if err := doc.AddFormField(FormField{Name: "second", Type: FormFieldText, X: 10, Y: 10, Width: 40, Height: 8, Value: "two"}); err != nil {
		t.Fatalf("page 2 field: %v", err)
	}
	data := mustBytes(t, doc)
	withAnnots := 0
	for _, obj := range parsePDFObjects(t, data) {
		if strings.HasPrefix(obj.body, "<< /Type /Page ") && strings.Contains(obj.body, "/Annots [") {
			withAnnots++
		}
	}
	if withAnnots != 2 {
		t.Fatalf("pages with widget annotations = %d, want 2", withAnnots)
	}
}
