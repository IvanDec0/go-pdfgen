package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	pdfFont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

type formFieldEntry struct {
	field core.FormField
	page  int
}

// AddFormField adds an AcroForm field to the current page. Radio fields sharing
// the same Name form one radio group. Validation failures record a typed
// sticky error.
func (d *Document) AddFormField(field core.FormField) error {
	if !d.ensurePage("form field") {
		return d.err
	}
	if err := d.validateFormField(&field); err != nil {
		return d.failErr("form field", err)
	}
	if len(field.Options) > 0 {
		field.Options = append([]string(nil), field.Options...)
	}
	d.formFields = append(d.formFields, formFieldEntry{field: field, page: d.current.number})
	return nil
}

func (d *Document) validateFormField(field *core.FormField) error {
	field.Name = strings.TrimSpace(field.Name)
	if field.Name == "" {
		return core.NewError("form field", "field name is required", core.ErrInvalidOption)
	}
	switch field.Type {
	case core.FormFieldText, core.FormFieldCheckbox, core.FormFieldRadio, core.FormFieldDropdown, core.FormFieldListBox:
	default:
		return core.NewError("form field", fmt.Sprintf("unsupported form field type %q", field.Type), core.ErrInvalidOption)
	}
	if !finiteNumber(field.X) || !finiteNumber(field.Y) || !finiteNumber(field.Width) || !finiteNumber(field.Height) ||
		field.Width <= 0 || field.Height <= 0 {
		return core.NewError("form field", "field rectangle must have finite coordinates and positive size", core.ErrInvalidOption)
	}
	if !finiteNumber(field.FontSize) || field.FontSize < 0 {
		return core.NewError("form field", "font size must be finite and non-negative", core.ErrInvalidOption)
	}
	if !finiteNumber(field.BorderWidth) || field.BorderWidth < 0 {
		return core.NewError("form field", "border width must be finite and non-negative", core.ErrInvalidOption)
	}
	field.Option = strings.TrimSpace(field.Option)
	hasChecked := false
	for _, existing := range d.formFields {
		if existing.field.Name != field.Name {
			continue
		}
		if field.Type == core.FormFieldRadio && existing.field.Type == core.FormFieldRadio {
			if field.Option != "" && existing.field.Option == field.Option {
				return core.NewError("form field", fmt.Sprintf("radio option %q already exists in group %q", field.Option, field.Name), core.ErrInvalidOption)
			}
			if existing.field.Checked {
				hasChecked = true
			}
			continue
		}
		return core.NewError("form field", fmt.Sprintf("form field %q already exists", field.Name), core.ErrInvalidOption)
	}
	switch field.Type {
	case core.FormFieldRadio:
		if field.Option == "" {
			return core.NewError("form field", "radio field requires an option value", core.ErrInvalidOption)
		}
		if strings.EqualFold(field.Option, "Off") {
			return core.NewError("form field", "radio option \"Off\" is reserved", core.ErrInvalidOption)
		}
		if field.Checked && hasChecked {
			return core.NewError("form field", fmt.Sprintf("radio group %q already has a selected option", field.Name), core.ErrInvalidOption)
		}
	case core.FormFieldCheckbox:
		if strings.EqualFold(field.Option, "Off") {
			return core.NewError("form field", "checkbox option \"Off\" is reserved", core.ErrInvalidOption)
		}
	case core.FormFieldDropdown, core.FormFieldListBox:
		label := "dropdown"
		if field.Type == core.FormFieldListBox {
			label = "list box"
		}
		if len(field.Options) == 0 {
			return core.NewError("form field", label+" field requires options", core.ErrInvalidOption)
		}
		found := field.Value == ""
		for _, opt := range field.Options {
			if strings.TrimSpace(opt) == "" {
				return core.NewError("form field", label+" options must be non-empty", core.ErrInvalidOption)
			}
			if opt == field.Value {
				found = true
			}
		}
		if !found {
			return core.NewError("form field", fmt.Sprintf("%s value %q is not among its options", label, field.Value), core.ErrInvalidOption)
		}
	}
	return nil
}

type formAppearanceStyle struct {
	fill, border, text core.Color
	borderWidthPt      float64
}

func resolveFormStyle(f core.FormField, k float64) formAppearanceStyle {
	fill := f.FillColor
	if !annotationColorSet(fill) {
		fill = core.White
	}
	border := f.BorderColor
	if !annotationColorSet(border) {
		border = core.RGB(150, 160, 175)
	}
	text := f.TextColor
	if !annotationColorSet(text) {
		text = core.Black
	}
	bw := f.BorderWidth
	if bw == 0 {
		bw = millimetersToUser(0.2, k)
	}
	return formAppearanceStyle{fill: fill, border: border, text: text, borderWidthPt: bw * k}
}

func formFieldFontSize(f core.FormField) float64 {
	if f.FontSize == 0 {
		return 11
	}
	return f.FontSize
}

func formFieldFlags(f core.FormField) int {
	flags := 0
	if f.ReadOnly {
		flags |= 1
	}
	if f.Required {
		flags |= 2
	}
	return flags
}

func formFieldDA(f core.FormField) string {
	text := f.TextColor
	if !annotationColorSet(text) {
		text = core.Black
	}
	size := formFieldFontSize(f)
	return fmt.Sprintf("/Helv %s Tf %.3f %.3f %.3f rg",
		pdfobj.Num(size), float64(text.R)/255, float64(text.G)/255, float64(text.B)/255)
}

func centeredTextBaseline(face pdfFont.CoreFace, size, heightPt float64) float64 {
	ascent := float64(face.Ascent)
	if ascent <= 0 {
		ascent = 750
	}
	descent := float64(face.Descent)
	if descent == 0 {
		descent = -200
	}
	return heightPt/2 - (ascent+descent)/2000*size
}

func writeFormBox(c *strings.Builder, widthPt, heightPt float64, st formAppearanceStyle) {
	fmt.Fprintf(c, "%.3f %.3f %.3f rg 0 0 %s %s re f\n",
		float64(st.fill.R)/255, float64(st.fill.G)/255, float64(st.fill.B)/255,
		pdfobj.Num(widthPt), pdfobj.Num(heightPt))
	if st.borderWidthPt > 0 {
		fmt.Fprintf(c, "%.3f %.3f %.3f RG %s w 0 J 0 j [] 0 d\n",
			float64(st.border.R)/255, float64(st.border.G)/255, float64(st.border.B)/255,
			pdfobj.Num(st.borderWidthPt))
		inset := st.borderWidthPt / 2
		w := widthPt - 2*inset
		h := heightPt - 2*inset
		if w < 0 {
			w = 0
		}
		if h < 0 {
			h = 0
		}
		fmt.Fprintf(c, "%s %s %s %s re S\n", pdfobj.Num(inset), pdfobj.Num(inset), pdfobj.Num(w), pdfobj.Num(h))
	}
}

func buildTextFormAppearance(f core.FormField, face pdfFont.CoreFace, widthPt, heightPt, k float64) string {
	st := resolveFormStyle(f, k)
	size := formFieldFontSize(f)
	pad := 2.0
	var c strings.Builder
	c.WriteString("q\n")
	writeFormBox(&c, widthPt, heightPt, st)
	maxWidth := widthPt - 2*pad
	if maxWidth < 1 {
		maxWidth = 1
	}
	if f.Value != "" {
		fmt.Fprintf(&c, "%.3f %.3f %.3f rg\n",
			float64(st.text.R)/255, float64(st.text.G)/255, float64(st.text.B)/255)
		if f.Multiline {
			lines := wrapCoreTextLines(face, f.Value, size, maxWidth)
			ascent := float64(face.Ascent) / 1000 * size
			if ascent <= 0 {
				ascent = 0.8 * size
			}
			baseline := heightPt - pad - ascent
			step := size * 1.2
			c.WriteString("BT\n")
			fmt.Fprintf(&c, "/Helv %s Tf\n", pdfobj.Num(size))
			for _, line := range lines {
				if baseline < pad-size*0.5 {
					break
				}
				if line != "" {
					fmt.Fprintf(&c, "1 0 0 1 %s %s Tm %s Tj\n",
						pdfobj.Num(pad), pdfobj.Num(baseline), pdfobj.LiteralBytes(face.Encode(line)))
				}
				baseline -= step
			}
			c.WriteString("ET\n")
		} else {
			textWidth := coreTextWidthPt(face, f.Value, size)
			if textWidth > maxWidth && textWidth > 0 {
				size = size * maxWidth / textWidth
				if size < 4 {
					size = 4
				}
			}
			baseline := centeredTextBaseline(face, size, heightPt)
			c.WriteString("BT\n")
			fmt.Fprintf(&c, "/Helv %s Tf\n", pdfobj.Num(size))
			fmt.Fprintf(&c, "1 0 0 1 %s %s Tm %s Tj\n",
				pdfobj.Num(pad), pdfobj.Num(baseline), pdfobj.LiteralBytes(face.Encode(f.Value)))
			c.WriteString("ET\n")
		}
	}
	c.WriteString("Q\n")
	return c.String()
}

func buildDropdownAppearance(f core.FormField, face pdfFont.CoreFace, widthPt, heightPt, k float64) string {
	st := resolveFormStyle(f, k)
	size := formFieldFontSize(f)
	pad := 2.0
	arrowWidth := math.Min(8, widthPt*0.25)
	var c strings.Builder
	c.WriteString("q\n")
	writeFormBox(&c, widthPt, heightPt, st)
	if arrowWidth >= 2 && heightPt >= 4 {
		ax := widthPt - pad - arrowWidth
		ay := heightPt * 0.58
		mid := heightPt * 0.36
		fmt.Fprintf(&c, "%.3f %.3f %.3f RG 1 w 0 J 0 j [] 0 d\n",
			float64(st.border.R)/255, float64(st.border.G)/255, float64(st.border.B)/255)
		fmt.Fprintf(&c, "%s %s m %s %s l %s %s l S\n",
			pdfobj.Num(ax), pdfobj.Num(ay), pdfobj.Num(ax+arrowWidth/2), pdfobj.Num(mid), pdfobj.Num(ax+arrowWidth), pdfobj.Num(ay))
	}
	if f.Value != "" {
		maxWidth := widthPt - 2*pad - arrowWidth
		if maxWidth < 1 {
			maxWidth = 1
		}
		textWidth := coreTextWidthPt(face, f.Value, size)
		if textWidth > maxWidth && textWidth > 0 {
			size = size * maxWidth / textWidth
			if size < 4 {
				size = 4
			}
		}
		baseline := centeredTextBaseline(face, size, heightPt)
		fmt.Fprintf(&c, "%.3f %.3f %.3f rg\n",
			float64(st.text.R)/255, float64(st.text.G)/255, float64(st.text.B)/255)
		c.WriteString("BT\n")
		fmt.Fprintf(&c, "/Helv %s Tf\n", pdfobj.Num(size))
		fmt.Fprintf(&c, "1 0 0 1 %s %s Tm %s Tj\n",
			pdfobj.Num(pad), pdfobj.Num(baseline), pdfobj.LiteralBytes(face.Encode(f.Value)))
		c.WriteString("ET\n")
	}
	c.WriteString("Q\n")
	return c.String()
}

func buildCheckboxAppearance(f core.FormField, widthPt, heightPt, k float64, on bool) string {
	st := resolveFormStyle(f, k)
	var c strings.Builder
	c.WriteString("q\n")
	writeFormBox(&c, widthPt, heightPt, st)
	if on {
		lineWidth := math.Max(1.2, math.Min(widthPt, heightPt)*0.12)
		fmt.Fprintf(&c, "%.3f %.3f %.3f RG %s w 1 J 1 j [] 0 d\n",
			float64(st.text.R)/255, float64(st.text.G)/255, float64(st.text.B)/255, pdfobj.Num(lineWidth))
		fmt.Fprintf(&c, "%s %s m %s %s l %s %s l S\n",
			pdfobj.Num(widthPt*0.22), pdfobj.Num(heightPt*0.50),
			pdfobj.Num(widthPt*0.42), pdfobj.Num(heightPt*0.28),
			pdfobj.Num(widthPt*0.80), pdfobj.Num(heightPt*0.76))
	}
	c.WriteString("Q\n")
	return c.String()
}

func writeCirclePath(c *strings.Builder, cx, cy, r float64) {
	const k = 0.5522847498307936
	fmt.Fprintf(c, "%s %s m\n", pdfobj.Num(cx+r), pdfobj.Num(cy))
	fmt.Fprintf(c, "%s %s %s %s %s %s c\n",
		pdfobj.Num(cx+r), pdfobj.Num(cy+k*r), pdfobj.Num(cx+k*r), pdfobj.Num(cy+r), pdfobj.Num(cx), pdfobj.Num(cy+r))
	fmt.Fprintf(c, "%s %s %s %s %s %s c\n",
		pdfobj.Num(cx-k*r), pdfobj.Num(cy+r), pdfobj.Num(cx-r), pdfobj.Num(cy+k*r), pdfobj.Num(cx-r), pdfobj.Num(cy))
	fmt.Fprintf(c, "%s %s %s %s %s %s c\n",
		pdfobj.Num(cx-r), pdfobj.Num(cy-k*r), pdfobj.Num(cx-k*r), pdfobj.Num(cy-r), pdfobj.Num(cx), pdfobj.Num(cy-r))
	fmt.Fprintf(c, "%s %s %s %s %s %s c\n",
		pdfobj.Num(cx+k*r), pdfobj.Num(cy-r), pdfobj.Num(cx+r), pdfobj.Num(cy-k*r), pdfobj.Num(cx+r), pdfobj.Num(cy))
	c.WriteString("h\n")
}

func buildRadioAppearance(f core.FormField, widthPt, heightPt, k float64, on bool) string {
	st := resolveFormStyle(f, k)
	var c strings.Builder
	c.WriteString("q\n")
	fmt.Fprintf(&c, "%.3f %.3f %.3f rg 0 0 %s %s re f\n",
		float64(st.fill.R)/255, float64(st.fill.G)/255, float64(st.fill.B)/255,
		pdfobj.Num(widthPt), pdfobj.Num(heightPt))
	cx, cy := widthPt/2, heightPt/2
	r := math.Min(widthPt, heightPt)/2 - st.borderWidthPt/2 - 0.5
	if r < 0.5 {
		r = math.Min(widthPt, heightPt) / 2
		if r < 0.5 {
			r = 0.5
		}
	}
	if st.borderWidthPt > 0 {
		fmt.Fprintf(&c, "%.3f %.3f %.3f RG %s w\n",
			float64(st.border.R)/255, float64(st.border.G)/255, float64(st.border.B)/255, pdfobj.Num(st.borderWidthPt))
		writeCirclePath(&c, cx, cy, r)
		c.WriteString("S\n")
	}
	if on {
		fmt.Fprintf(&c, "%.3f %.3f %.3f rg\n",
			float64(st.text.R)/255, float64(st.text.G)/255, float64(st.text.B)/255)
		writeCirclePath(&c, cx, cy, r*0.45)
		c.WriteString("f\n")
	}
	c.WriteString("Q\n")
	return c.String()
}

func formAPDict(widthPt, heightPt float64, helvRef pdfobj.Ref, withFont bool) string {
	dict := fmt.Sprintf("/Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 %s %s]",
		pdfobj.Num(widthPt), pdfobj.Num(heightPt))
	if withFont && helvRef != 0 {
		return dict + fmt.Sprintf(" /Resources << /Font << /Helv %s >> >>", helvRef)
	}
	return dict + " /Resources << >>"
}

func formRect(f core.FormField, p *page, k float64) (x1, y1, x2, y2, widthPt, heightPt float64) {
	x1 = f.X * k
	y1 = p.heightPt - (f.Y+f.Height)*k
	x2 = (f.X + f.Width) * k
	y2 = p.heightPt - f.Y*k
	widthPt = x2 - x1
	heightPt = y2 - y1
	return
}

func (d *Document) writeFormWidget(b *pdfobj.Builder, entry formFieldEntry, p *page, pageRef pdfobj.Ref, helvRef pdfobj.Ref) pdfobj.Ref {
	f := entry.field
	x1, y1, x2, y2, widthPt, heightPt := formRect(f, p, d.k)
	face := coreFaceOr("Helvetica", "")
	ref := b.Reserve()
	var body strings.Builder
	fmt.Fprintf(&body, "<< /Type /Annot /Subtype /Widget /Rect [%s %s %s %s] /F 4 /P %s /Border [0 0 0]",
		pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y2), pageRef)
	switch f.Type {
	case core.FormFieldText:
		flags := formFieldFlags(f)
		if f.Multiline {
			flags |= 4096
		}
		content := buildTextFormAppearance(f, face, widthPt, heightPt, d.k)
		apRef := b.Reserve()
		b.SetStream(apRef, formAPDict(widthPt, heightPt, helvRef, true), []byte(content))
		fmt.Fprintf(&body, " /FT /Tx /T %s /DA %s /Q 0 /Ff %d /AP << /N %s >>",
			pdfobj.TextString(f.Name), pdfobj.LiteralString(formFieldDA(f)), flags, apRef)
		if f.Value != "" {
			fmt.Fprintf(&body, " /V %s", pdfobj.TextString(f.Value))
		}
	case core.FormFieldDropdown:
		flags := formFieldFlags(f) | 131072
		content := buildDropdownAppearance(f, face, widthPt, heightPt, d.k)
		apRef := b.Reserve()
		b.SetStream(apRef, formAPDict(widthPt, heightPt, helvRef, true), []byte(content))
		fmt.Fprintf(&body, " /FT /Ch /T %s /Ff %d /Opt [", pdfobj.TextString(f.Name), flags)
		for i, opt := range f.Options {
			if i > 0 {
				body.WriteByte(' ')
			}
			body.WriteString(pdfobj.TextString(opt))
		}
		body.WriteString("]")
		if f.Value != "" {
			fmt.Fprintf(&body, " /V %s", pdfobj.TextString(f.Value))
		}
		fmt.Fprintf(&body, " /DA %s /AP << /N %s >>", pdfobj.LiteralString(formFieldDA(f)), apRef)
	case core.FormFieldListBox:
		flags := formFieldFlags(f)
		if f.Multi {
			flags |= 2097152
		}
		content := buildDropdownAppearance(f, face, widthPt, heightPt, d.k)
		apRef := b.Reserve()
		b.SetStream(apRef, formAPDict(widthPt, heightPt, helvRef, true), []byte(content))
		fmt.Fprintf(&body, " /FT /Ch /T %s /Ff %d /Opt [", pdfobj.TextString(f.Name), flags)
		for i, opt := range f.Options {
			if i > 0 {
				body.WriteByte(' ')
			}
			body.WriteString(pdfobj.TextString(opt))
		}
		body.WriteString("]")
		if f.Value != "" {
			fmt.Fprintf(&body, " /V %s", pdfobj.TextString(f.Value))
		}
		fmt.Fprintf(&body, " /DA %s /AP << /N %s >>", pdfobj.LiteralString(formFieldDA(f)), apRef)
	case core.FormFieldCheckbox:
		onState := f.Option
		if onState == "" {
			onState = "Yes"
		}
		onName := pdfobj.EscapeName(onState)
		onAP := b.Reserve()
		b.SetStream(onAP, formAPDict(widthPt, heightPt, 0, false), []byte(buildCheckboxAppearance(f, widthPt, heightPt, d.k, true)))
		offAP := b.Reserve()
		b.SetStream(offAP, formAPDict(widthPt, heightPt, 0, false), []byte(buildCheckboxAppearance(f, widthPt, heightPt, d.k, false)))
		state := "Off"
		if f.Checked {
			state = onName
		}
		fmt.Fprintf(&body, " /FT /Btn /T %s /Ff %d /V /%s /AS /%s /AP << /N << /%s %s /Off %s >> >>",
			pdfobj.TextString(f.Name), formFieldFlags(f), state, state, onName, onAP, offAP)
	}
	body.WriteString(" >>")
	b.SetObject(ref, body.String())
	return ref
}

type radioGroupState struct {
	name        string
	first       core.FormField
	parentRef   pdfobj.Ref
	entries     []formFieldEntry
	selected    string
	hasSelected bool
}

func (d *Document) writeAcroForm(b *pdfobj.Builder, pageRefs []pdfobj.Ref, pageAnnots *[][]pdfobj.Ref, helvRef pdfobj.Ref) (pdfobj.Ref, error) {
	if len(d.formFields) == 0 && helvRef == 0 {
		return 0, nil
	}
	var fields []pdfobj.Ref
	var radioGroups []*radioGroupState
	radioByName := make(map[string]*radioGroupState)
	for _, entry := range d.formFields {
		f := entry.field
		if f.Type == core.FormFieldRadio {
			group := radioByName[f.Name]
			if group == nil {
				group = &radioGroupState{name: f.Name, first: f, parentRef: b.Reserve()}
				radioByName[f.Name] = group
				radioGroups = append(radioGroups, group)
				fields = append(fields, group.parentRef)
			}
			group.entries = append(group.entries, entry)
			if f.Checked {
				group.selected = f.Option
				group.hasSelected = true
			}
			continue
		}
		page := d.pages[entry.page-1]
		widgetRef := d.writeFormWidget(b, entry, page, pageRefs[entry.page-1], helvRef)
		(*pageAnnots)[entry.page-1] = append((*pageAnnots)[entry.page-1], widgetRef)
		fields = append(fields, widgetRef)
	}
	for _, group := range radioGroups {
		var kidRefs []pdfobj.Ref
		for _, entry := range group.entries {
			f := entry.field
			page := d.pages[entry.page-1]
			x1, y1, x2, y2, widthPt, heightPt := formRect(f, page, d.k)
			apDict := formAPDict(widthPt, heightPt, 0, false)
			apOn := b.Reserve()
			b.SetStream(apOn, apDict, []byte(buildRadioAppearance(f, widthPt, heightPt, d.k, true)))
			apOff := b.Reserve()
			b.SetStream(apOff, apDict, []byte(buildRadioAppearance(f, widthPt, heightPt, d.k, false)))
			optionName := pdfobj.EscapeName(f.Option)
			state := "Off"
			if group.hasSelected && f.Option == group.selected {
				state = optionName
			}
			kidRef := b.Reserve()
			var kid strings.Builder
			fmt.Fprintf(&kid, "<< /Type /Annot /Subtype /Widget /Rect [%s %s %s %s] /F 4 /P %s /Parent %s /AS /%s /AP << /N << /%s %s /Off %s >> >> /Border [0 0 0] >>",
				pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y2),
				pageRefs[entry.page-1], group.parentRef, state, optionName, apOn, apOff)
			b.SetObject(kidRef, kid.String())
			(*pageAnnots)[entry.page-1] = append((*pageAnnots)[entry.page-1], kidRef)
			kidRefs = append(kidRefs, kidRef)
		}
		flags := 32768 | 16384 | formFieldFlags(group.first)
		selected := "Off"
		if group.hasSelected {
			selected = pdfobj.EscapeName(group.selected)
		}
		var parent strings.Builder
		fmt.Fprintf(&parent, "<< /FT /Btn /Ff %d /T %s /V /%s /Kids [",
			flags, pdfobj.TextString(group.name), selected)
		for i, ref := range kidRefs {
			if i > 0 {
				parent.WriteByte(' ')
			}
			parent.WriteString(ref.String())
		}
		parent.WriteString("] >>")
		b.SetObject(group.parentRef, parent.String())
	}
	acroRef := b.Reserve()
	var acro strings.Builder
	acro.WriteString("<< /Fields [")
	for i, ref := range fields {
		if i > 0 {
			acro.WriteByte(' ')
		}
		acro.WriteString(ref.String())
	}
	acro.WriteString("] /NeedAppearances false")
	if helvRef != 0 {
		acro.WriteString(" /DA (/Helv 12 Tf 0 g) /DR << /Font << /Helv ")
		acro.WriteString(helvRef.String())
		acro.WriteString(" >> >>")
	}
	acro.WriteString(" >>")
	b.SetObject(acroRef, acro.String())
	return acroRef, nil
}
