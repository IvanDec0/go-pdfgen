package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	pdfFont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

func finiteNumber(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func supportedAnnotationType(t core.AnnotationType) bool {
	switch t {
	case core.AnnotationText, core.AnnotationFreeText, core.AnnotationHighlight,
		core.AnnotationUnderline, core.AnnotationStrikeOut, core.AnnotationSquiggly,
		core.AnnotationStamp, core.AnnotationFileAttachment, core.AnnotationSquare,
		core.AnnotationCircle:
		return true
	default:
		return false
	}
}

func validateAnnotation(a core.Annotation) error {
	if !supportedAnnotationType(a.Type) {
		return core.NewError("annotation", fmt.Sprintf("unsupported annotation type %q", a.Type), core.ErrInvalidOption)
	}
	if !finiteNumber(a.X) || !finiteNumber(a.Y) || !finiteNumber(a.Width) || !finiteNumber(a.Height) ||
		a.Width <= 0 || a.Height <= 0 {
		return core.NewError("annotation", "annotation rectangle must have finite coordinates and positive size", core.ErrInvalidOption)
	}
	if !finiteNumber(a.Opacity) || a.Opacity < 0 || a.Opacity > 1 {
		return core.NewError("annotation", "opacity must be between 0 and 1", core.ErrInvalidOption)
	}
	if !finiteNumber(a.BorderWidth) || a.BorderWidth < 0 {
		return core.NewError("annotation", "border width must be finite and non-negative", core.ErrInvalidOption)
	}
	if !finiteNumber(a.FontSize) || (a.FontSize < 0) {
		return core.NewError("annotation", "font size must be finite and non-negative", core.ErrInvalidOption)
	}
	if a.Type == core.AnnotationFileAttachment && strings.TrimSpace(a.FileName) == "" {
		return core.NewError("annotation", "file attachment requires a file name", core.ErrInvalidOption)
	}
	return nil
}

// AddAnnotation places an annotation on the current page. It validates the
// annotation and records a typed sticky error on failure.
func (d *Document) AddAnnotation(annot core.Annotation) error {
	if !d.ensurePage("annotation") {
		return d.err
	}
	if err := validateAnnotation(annot); err != nil {
		return d.failErr("annotation", err)
	}
	if d.current.annotations == nil {
		d.current.annotations = make([]core.Annotation, 0, 1)
	}
	d.current.annotations = append(d.current.annotations, annot)
	return nil
}

// AddNote adds a sticky-note (Text) annotation with a 6 mm square icon
// anchored at (x, y) in document units from the top-left corner.
func (d *Document) AddNote(x, y float64, contents string) error {
	if !d.ensurePage("annotation") {
		return d.err
	}
	size := millimetersToUser(6, d.k)
	return d.AddAnnotation(core.Annotation{
		Type:     core.AnnotationText,
		X:        x,
		Y:        y,
		Width:    size,
		Height:   size,
		Contents: contents,
	})
}

// AddHighlight adds a yellow Highlight annotation over the rectangle.
func (d *Document) AddHighlight(x, y, w, h float64, contents string) error {
	if !d.ensurePage("annotation") {
		return d.err
	}
	return d.AddAnnotation(core.Annotation{
		Type:     core.AnnotationHighlight,
		X:        x,
		Y:        y,
		Width:    w,
		Height:   h,
		Contents: contents,
	})
}

func annotationColorSet(c core.Color) bool { return c != (core.Color{}) }

func writeAnnotationColor(b *strings.Builder, name string, c core.Color) {
	fmt.Fprintf(b, " /%s [%.3f %.3f %.3f]", name, float64(c.R)/255, float64(c.G)/255, float64(c.B)/255)
}

func coreFaceOr(family, style string) pdfFont.CoreFace {
	if face, ok := pdfFont.CoreFaceFor(family, style); ok {
		return face
	}
	face, _ := pdfFont.CoreFaceFor("Helvetica", "")
	return face
}

func coreTextWidthPt(face pdfFont.CoreFace, text string, size float64) float64 {
	return float64(face.Width(text)) * size / 1000
}

func wrapCoreTextLines(face pdfFont.CoreFace, text string, size, maxWidth float64) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	lines := make([]string, 0, 2)
	for _, paragraph := range strings.Split(text, "\n") {
		if paragraph == "" {
			lines = append(lines, "")
			continue
		}
		current := ""
		for _, word := range strings.Split(paragraph, " ") {
			candidate := word
			if current != "" {
				candidate = current + " " + word
			}
			if maxWidth <= 0 || coreTextWidthPt(face, candidate, size) <= maxWidth {
				current = candidate
				continue
			}
			if current != "" {
				lines = append(lines, current)
				current = ""
			}
			if coreTextWidthPt(face, word, size) <= maxWidth {
				current = word
				continue
			}
			// Break an overlong word on rune boundaries.
			var part []rune
			for _, r := range word {
				trial := append(part, r)
				if len(part) > 0 && coreTextWidthPt(face, string(trial), size) > maxWidth {
					lines = append(lines, string(part))
					part = []rune{r}
				} else {
					part = trial
				}
			}
			current = string(part)
		}
		if current != "" {
			lines = append(lines, current)
		}
	}
	return lines
}

func (d *Document) writeAnnotation(b *pdfobj.Builder, p *page, pageRef pdfobj.Ref, annot core.Annotation, index int, helvRef, helvBoldRef pdfobj.Ref) pdfobj.Ref {
	ref := b.Reserve()
	x1 := annot.X * d.k
	y1 := p.heightPt - (annot.Y+annot.Height)*d.k
	x2 := (annot.X + annot.Width) * d.k
	y2 := p.heightPt - annot.Y*d.k
	widthPt := x2 - x1
	heightPt := y2 - y1

	var body strings.Builder
	fmt.Fprintf(&body, "<< /Type /Annot /Subtype /%s /Rect [%s %s %s %s] /NM (annot-%d) /F 4 /P %s",
		annot.Type, pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y2), index, pageRef)
	if annot.BorderWidth > 0 {
		fmt.Fprintf(&body, " /BS << /W %s >>", pdfobj.Num(annot.BorderWidth*d.k))
	}
	if annot.Opacity > 0 && annot.Opacity < 1 {
		fmt.Fprintf(&body, " /CA %s", pdfobj.Num(annot.Opacity))
	}
	if title := strings.TrimSpace(annot.Title); title != "" {
		fmt.Fprintf(&body, " /T %s", pdfobj.TextString(title))
	}
	if subject := strings.TrimSpace(annot.Subject); subject != "" {
		fmt.Fprintf(&body, " /Subj %s", pdfobj.TextString(subject))
	}

	switch annot.Type {
	case core.AnnotationText:
		icon := strings.TrimSpace(annot.Icon)
		if icon == "" {
			icon = "Comment"
		}
		fmt.Fprintf(&body, " /Name /%s", pdfobj.EscapeName(icon))
		if annot.Open {
			body.WriteString(" /Open true")
		}
		if annotationColorSet(annot.Color) {
			writeAnnotationColor(&body, "C", annot.Color)
		}
		if annot.Contents != "" {
			fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(annot.Contents))
		}
	case core.AnnotationFreeText:
		size := annot.FontSize
		if size == 0 {
			size = 12
		}
		textColor := annot.Color
		if !annotationColorSet(textColor) {
			textColor = core.Black
		}
		da := fmt.Sprintf("/Helv %s Tf %.3f %.3f %.3f rg",
			pdfobj.Num(size), float64(textColor.R)/255, float64(textColor.G)/255, float64(textColor.B)/255)
		fmt.Fprintf(&body, " /DA %s /Q 0", pdfobj.LiteralString(da))
		if annot.Contents != "" {
			fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(annot.Contents))
		}
		if helvRef != 0 && annot.Contents != "" {
			face := coreFaceOr("Helvetica", "")
			pad := 2.0
			maxWidth := widthPt - 2*pad
			if maxWidth < 4 {
				maxWidth = 4
			}
			lines := wrapCoreTextLines(face, annot.Contents, size, maxWidth)
			var content strings.Builder
			content.WriteString("q\nBT\n")
			fmt.Fprintf(&content, "/Helv %s Tf\n", pdfobj.Num(size))
			fmt.Fprintf(&content, "%.3f %.3f %.3f rg\n", float64(textColor.R)/255, float64(textColor.G)/255, float64(textColor.B)/255)
			ascent := float64(face.Ascent) / 1000 * size
			if ascent <= 0 {
				ascent = 0.8 * size
			}
			baseline := heightPt - pad - ascent
			lineStep := size * 1.2
			for _, line := range lines {
				if line != "" {
					fmt.Fprintf(&content, "1 0 0 1 %s %s Tm %s Tj\n",
						pdfobj.Num(pad), pdfobj.Num(baseline), pdfobj.LiteralBytes(face.Encode(line)))
				}
				baseline -= lineStep
			}
			content.WriteString("ET\nQ\n")
			apRef := b.Reserve()
			dict := fmt.Sprintf("/Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 %s %s] /Resources << /Font << /Helv %s >> >>",
				pdfobj.Num(widthPt), pdfobj.Num(heightPt), helvRef)
			b.SetStream(apRef, dict, []byte(content.String()))
			fmt.Fprintf(&body, " /AP << /N %s >>", apRef)
		}
	case core.AnnotationHighlight, core.AnnotationUnderline, core.AnnotationStrikeOut, core.AnnotationSquiggly:
		color := annot.Color
		if !annotationColorSet(color) {
			color = core.RGB(255, 212, 0)
		}
		writeAnnotationColor(&body, "C", color)
		fmt.Fprintf(&body, " /QuadPoints [%s %s %s %s %s %s %s %s]",
			pdfobj.Num(x1), pdfobj.Num(y2), pdfobj.Num(x2), pdfobj.Num(y2),
			pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y1))
		if annot.Contents != "" {
			fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(annot.Contents))
		}
	case core.AnnotationStamp:
		icon := strings.TrimSpace(annot.Icon)
		if icon == "" {
			icon = "Draft"
		}
		fmt.Fprintf(&body, " /Name /%s", pdfobj.EscapeName(icon))
		color := annot.Color
		if !annotationColorSet(color) {
			color = core.RGB(200, 0, 0)
		}
		writeAnnotationColor(&body, "C", color)
		if annot.Contents != "" {
			fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(annot.Contents))
		}
		if helvBoldRef != 0 {
			face := coreFaceOr("Helvetica", "B")
			size := heightPt * 0.4
			if size < 4 {
				size = 4
			}
			available := widthPt - 8
			if available > 0 {
				if textWidth := coreTextWidthPt(face, icon, size); textWidth > available {
					size = size * available / textWidth
				}
			}
			if size < 2 {
				size = 2
			}
			textWidth := coreTextWidthPt(face, icon, size)
			x := (widthPt - textWidth) / 2
			capHeight := float64(face.CapHeight) / 1000 * size
			y := (heightPt-capHeight)/2 + float64(face.Descent)/1000*size
			if y < 0 {
				y = 0
			}
			var content strings.Builder
			content.WriteString("q\n")
			fmt.Fprintf(&content, "%.3f %.3f %.3f RG\n", float64(color.R)/255, float64(color.G)/255, float64(color.B)/255)
			content.WriteString("1.5 w\n")
			if widthPt > 6 && heightPt > 6 {
				fmt.Fprintf(&content, "2 2 %s %s re S\n", pdfobj.Num(widthPt-4), pdfobj.Num(heightPt-4))
			}
			content.WriteString("BT\n")
			fmt.Fprintf(&content, "/HelvB %s Tf\n", pdfobj.Num(size))
			fmt.Fprintf(&content, "%.3f %.3f %.3f rg\n", float64(color.R)/255, float64(color.G)/255, float64(color.B)/255)
			fmt.Fprintf(&content, "1 0 0 1 %s %s Tm %s Tj\nET\nQ\n",
				pdfobj.Num(x), pdfobj.Num(y), pdfobj.LiteralBytes(face.Encode(icon)))
			apRef := b.Reserve()
			dict := fmt.Sprintf("/Type /XObject /Subtype /Form /FormType 1 /BBox [0 0 %s %s] /Resources << /Font << /HelvB %s >> >>",
				pdfobj.Num(widthPt), pdfobj.Num(heightPt), helvBoldRef)
			b.SetStream(apRef, dict, []byte(content.String()))
			fmt.Fprintf(&body, " /AP << /N %s >>", apRef)
		}
	case core.AnnotationFileAttachment:
		icon := strings.TrimSpace(annot.Icon)
		if icon == "" {
			icon = "Paperclip"
		}
		fmt.Fprintf(&body, " /Name /%s", pdfobj.EscapeName(icon))
		fileName := strings.TrimSpace(annot.FileName)
		contents := annot.Contents
		if contents == "" {
			contents = fileName
		}
		fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(contents))
		streamRef := b.Reserve()
		b.SetStream(streamRef, fmt.Sprintf("/Type /EmbeddedFile /Params << /Size %d >>", len(annot.FileData)), annot.FileData)
		fsRef := b.Reserve()
		b.SetObject(fsRef, fmt.Sprintf("<< /Type /Filespec /F %s /UF %s /EF << /F %s >> >>",
			pdfobj.TextString(fileName), pdfobj.TextString(fileName), streamRef))
		fmt.Fprintf(&body, " /FS %s", fsRef)
	case core.AnnotationSquare, core.AnnotationCircle:
		if annotationColorSet(annot.Color) {
			writeAnnotationColor(&body, "C", annot.Color)
		}
		if annotationColorSet(annot.InteriorColor) {
			writeAnnotationColor(&body, "IC", annot.InteriorColor)
		}
		if annot.Contents != "" {
			fmt.Fprintf(&body, " /Contents %s", pdfobj.TextString(annot.Contents))
		}
	}
	body.WriteString(" >>")
	b.SetObject(ref, body.String())
	return ref
}
