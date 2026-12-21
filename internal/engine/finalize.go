package engine

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

const identityToUnicodeCMap = `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo
<</Registry (Adobe)
/Ordering (UCS)
/Supplement 0
>> def
/CMapName /Adobe-Identity-UCS def
/CMapType 2 def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
1 beginbfrange
<0000> <FFFF> <0000>
endbfrange
endcmap
CMapName currentdict /CMap defineresource pop
end
end
`

func (d *Document) finalize() ([]byte, error) {
	if d.err != nil {
		return nil, d.err
	}
	if d.closed {
		return nil, core.NewError("finalize", "", core.ErrClosed)
	}
	if d.clipDepth > 0 {
		return nil, d.fail("finalize", "clip procedure must be explicitly ended", core.ErrInvalidState)
	}
	if d.current == nil {
		if err := d.AddPage(); err != nil {
			return nil, err
		}
	}
	// Render footer on the final page.
	state := d.saveState()
	if d.footerFunc != nil {
		d.inFooter = true
		d.footerFunc()
		d.inFooter = false
	}
	d.restoreState(state)
	if d.err != nil {
		return nil, d.err
	}
	if d.clipDepth > 0 {
		return nil, d.fail("finalize", "clip procedure must be explicitly ended", core.ErrInvalidState)
	}

	aliases := make(map[string]string, len(d.aliases)+1)
	for alias, replacement := range d.aliases {
		aliases[alias] = replacement
	}
	if d.aliasNbPages != "" {
		aliases[d.aliasNbPages] = strconv.Itoa(len(d.pages))
	}
	pageContents := make([][]byte, len(d.pages))
	for i, p := range d.pages {
		data := append([]byte(nil), p.content.Bytes()...)
		for alias, replacement := range aliases {
			data = replaceAliasInContent(data, alias, replacement)
		}
		pageContents[i] = data
	}

	encryptionHandler, err := d.encryptionHandler()
	if err != nil {
		return nil, err
	}

	b := pdfobj.NewBuilder(d.compression)
	var encryptRef pdfobj.Ref
	if encryptionHandler != nil {
		encryptRef = b.Reserve()
		b.SetObject(encryptRef, encryptionHandler.EncryptDictionary())
		b.SetEncrypter(encryptionHandler, encryptRef)
		fileID := encryptionHandler.FileID()
		b.SetTrailerExtra(fmt.Sprintf("/ID [%s %s] /Encrypt %s",
			pdfobj.HexString(fileID), pdfobj.HexString(fileID), encryptRef))
	}
	catalogRef := b.Reserve()
	pagesRef := b.Reserve()
	resourcesRef := b.Reserve()
	infoRef := b.Reserve()

	pageRefs := make([]pdfobj.Ref, len(d.pages))
	contentRefs := make([]pdfobj.Ref, len(d.pages))
	for i := range d.pages {
		pageRefs[i] = b.Reserve()
		contentRefs[i] = b.Reserve()
	}

	// Ensure digits are present in every embedded subset for page-count alias
	// substitution and pagination text.
	for _, entry := range d.fontOrder {
		if entry.ttf != nil {
			for r := '0'; r <= '9'; r++ {
				entry.ttf.MarkUsed(r)
			}
		}
	}

	fontResources := make(map[string]pdfobj.Ref)
	for _, entry := range d.fontOrder {
		if !entry.used {
			continue
		}
		ref, err := d.writeFont(b, entry)
		if err != nil {
			return nil, err
		}
		fontResources[entry.resourceName] = ref
	}

	imageResources := make(map[string]pdfobj.Ref)
	for _, entry := range d.imageOrder {
		if !entry.used {
			continue
		}
		ref := d.writeImage(b, entry)
		imageResources[entry.resourceName] = ref
	}

	gsResources := make(map[string]pdfobj.Ref)
	for _, entry := range d.gsOrder {
		ref := b.Reserve()
		b.SetObject(ref, fmt.Sprintf("<< /Type /ExtGState /ca %s /CA %s /BM /%s >>",
			pdfobj.Num(entry.fillAlpha), pdfobj.Num(entry.strokeAlpha), pdfobj.EscapeName(string(entry.blend))))
		gsResources[entry.resourceName] = ref
	}

	shadingResources := make(map[string]pdfobj.Ref)
	for _, entry := range d.shadingOrder {
		ref := b.Reserve()
		b.SetObject(ref, entry.body)
		shadingResources[entry.resourceName] = ref
	}

	// Standard font helpers for FreeText/Stamp annotations and form fields.
	needsHelvetica := len(d.formFields) > 0
	needsHelveticaBold := false
	for _, p := range d.pages {
		for _, annot := range p.annotations {
			if annot.Type == core.AnnotationFreeText {
				needsHelvetica = true
			}
			if annot.Type == core.AnnotationStamp {
				needsHelveticaBold = true
			}
		}
	}
	var helvRef, helvBoldRef pdfobj.Ref
	if needsHelvetica {
		helvRef = b.Reserve()
		b.SetObject(helvRef, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	}
	if needsHelveticaBold {
		helvBoldRef = b.Reserve()
		b.SetObject(helvBoldRef, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
	}

	// Page annotations (links and explicit annotations).
	pageAnnots := make([][]pdfobj.Ref, len(d.pages))
	annotIndex := 0
	for i, p := range d.pages {
		for _, link := range p.links {
			if link.url == "" && (link.page < 1 || link.page > len(d.pages)) {
				continue
			}
			ref := b.Reserve()
			x1 := link.x * d.k
			y1 := p.heightPt - (link.y+link.h)*d.k
			x2 := (link.x + link.w) * d.k
			y2 := p.heightPt - link.y*d.k
			var body strings.Builder
			fmt.Fprintf(&body, "<< /Type /Annot /Subtype /Link /Rect [%s %s %s %s] /Border [0 0 0] ",
				pdfobj.Num(x1), pdfobj.Num(y1), pdfobj.Num(x2), pdfobj.Num(y2))
			if link.url != "" {
				fmt.Fprintf(&body, "/A << /S /URI /URI %s >>", pdfobj.LiteralString(link.url))
			} else {
				target := d.pages[link.page-1]
				topPt := target.heightPt - link.top*d.k
				fmt.Fprintf(&body, "/Dest [%s /XYZ 0 %s null]", pageRefs[link.page-1], pdfobj.Num(topPt))
			}
			body.WriteString(" >>")
			b.SetObject(ref, body.String())
			pageAnnots[i] = append(pageAnnots[i], ref)
		}
		for _, annot := range p.annotations {
			annotIndex++
			ref := d.writeAnnotation(b, p, pageRefs[i], annot, annotIndex, helvRef, helvBoldRef)
			pageAnnots[i] = append(pageAnnots[i], ref)
		}
	}

	// Interactive form fields and catalog AcroForm.
	acroFormRef, err := d.writeAcroForm(b, pageRefs, &pageAnnots, helvRef)
	if err != nil {
		return nil, err
	}

	// Outline tree (bookmarks).
	outlinesRef, err := d.writeOutlines(b, pageRefs)
	if err != nil {
		return nil, err
	}

	// Embedded file attachments.
	embeddedFilesRef, err := d.writeAttachments(b)
	if err != nil {
		return nil, err
	}

	// Page objects and content streams.
	for i, p := range d.pages {
		var body strings.Builder
		fmt.Fprintf(&body, "<< /Type /Page /Parent %s /MediaBox [0 0 %s %s] /Resources %s /Contents %s",
			pagesRef, pdfobj.Num(p.widthPt), pdfobj.Num(p.heightPt), resourcesRef, contentRefs[i])
		if p.rotation != 0 {
			fmt.Fprintf(&body, " /Rotate %d", p.rotation)
		}
		for _, boxName := range []string{"CropBox", "BleedBox", "TrimBox", "ArtBox"} {
			if box, ok := p.boxes[boxName]; ok {
				fmt.Fprintf(&body, " /%s [%s %s %s %s]", boxName,
					pdfobj.Num(box[0]), pdfobj.Num(box[1]), pdfobj.Num(box[2]), pdfobj.Num(box[3]))
			}
		}
		if len(pageAnnots[i]) > 0 {
			body.WriteString(" /Annots [")
			for j, ref := range pageAnnots[i] {
				if j > 0 {
					body.WriteByte(' ')
				}
				body.WriteString(ref.String())
			}
			body.WriteString("]")
		}
		body.WriteString(" >>")
		b.SetObject(pageRefs[i], body.String())
		b.SetStream(contentRefs[i], "", pageContents[i])
	}

	var kids strings.Builder
	kids.WriteString("[")
	for i, ref := range pageRefs {
		if i > 0 {
			kids.WriteByte(' ')
		}
		kids.WriteString(ref.String())
	}
	kids.WriteString("]")
	b.SetObject(pagesRef, fmt.Sprintf("<< /Type /Pages /Kids %s /Count %d >>", kids.String(), len(pageRefs)))

	// Resources dictionary shared by all pages.
	var res strings.Builder
	res.WriteString("<< /ProcSet [/PDF /Text /ImageB /ImageC /ImageI]")
	if len(fontResources) > 0 {
		res.WriteString(" /Font <<")
		for _, name := range sortedKeys(fontResources) {
			fmt.Fprintf(&res, " /%s %s", pdfobj.EscapeName(name), fontResources[name])
		}
		res.WriteString(" >>")
	}
	if len(imageResources) > 0 {
		res.WriteString(" /XObject <<")
		for _, name := range sortedKeys(imageResources) {
			fmt.Fprintf(&res, " /%s %s", pdfobj.EscapeName(name), imageResources[name])
		}
		res.WriteString(" >>")
	}
	if len(gsResources) > 0 {
		res.WriteString(" /ExtGState <<")
		for _, name := range sortedKeys(gsResources) {
			fmt.Fprintf(&res, " /%s %s", pdfobj.EscapeName(name), gsResources[name])
		}
		res.WriteString(" >>")
	}
	if len(shadingResources) > 0 {
		res.WriteString(" /Shading <<")
		for _, name := range sortedKeys(shadingResources) {
			fmt.Fprintf(&res, " /%s %s", pdfobj.EscapeName(name), shadingResources[name])
		}
		res.WriteString(" >>")
	}
	res.WriteString(" >>")
	b.SetObject(resourcesRef, res.String())

	// Metadata info dictionary.
	b.SetObject(infoRef, d.infoDictionary())

	// Catalog.
	var catalog strings.Builder
	fmt.Fprintf(&catalog, "<< /Type /Catalog /Pages %s", pagesRef)
	if outlinesRef != 0 {
		fmt.Fprintf(&catalog, " /Outlines %s", outlinesRef)
	}
	if embeddedFilesRef != 0 {
		fmt.Fprintf(&catalog, " /Names << /EmbeddedFiles %s >>", embeddedFilesRef)
	}
	pageMode := d.pageMode
	if !d.pageModeSet {
		pageMode = ""
		if outlinesRef != 0 {
			pageMode = core.PageModeUseOutlines
		}
	}
	if pageMode != "" {
		fmt.Fprintf(&catalog, " /PageMode /%s", pageMode)
	}
	if d.pageLayout != "" {
		fmt.Fprintf(&catalog, " /PageLayout /%s", d.pageLayout)
	}
	if d.hasViewerPrefs {
		prefs := d.viewerPrefs
		var vp strings.Builder
		addBool := func(name string, value bool) {
			if value {
				fmt.Fprintf(&vp, " /%s true", name)
			}
		}
		addBool("HideToolbar", prefs.HideToolbar)
		addBool("HideMenubar", prefs.HideMenubar)
		addBool("HideWindowUI", prefs.HideWindowUI)
		addBool("FitWindow", prefs.FitWindow)
		addBool("CenterWindow", prefs.CenterWindow)
		addBool("DisplayDocTitle", prefs.DisplayDocTitle)
		if prefs.NonFullScreenPageMode != "" {
			fmt.Fprintf(&vp, " /NonFullScreenPageMode /%s", prefs.NonFullScreenPageMode)
		}
		if vp.Len() > 0 {
			catalog.WriteString(" /ViewerPreferences <<")
			catalog.WriteString(vp.String())
			catalog.WriteString(" >>")
		}
	}
	if strings.TrimSpace(d.metadata.Language) != "" {
		fmt.Fprintf(&catalog, " /Lang %s", pdfobj.LiteralString(strings.TrimSpace(d.metadata.Language)))
	}
	if acroFormRef != 0 {
		fmt.Fprintf(&catalog, " /AcroForm %s", acroFormRef)
	}
	catalog.WriteString(" >>")
	b.SetObject(catalogRef, catalog.String())

	b.SetRoot(catalogRef)
	b.SetInfo(infoRef)
	return b.Bytes()
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func replaceAliasInContent(data []byte, alias, replacement string) []byte {
	if alias == "" {
		return data
	}
	rawAlias := []byte(alias)
	rawRepl := []byte(replacement)
	data = bytes.ReplaceAll(data, rawAlias, rawRepl)
	hexAlias := []byte(strings.ToUpper(hex.EncodeToString(utf16Units(alias))))
	hexRepl := []byte(strings.ToUpper(hex.EncodeToString(utf16Units(replacement))))
	if len(hexAlias) > 0 && !bytes.Equal(hexAlias, rawAlias) {
		data = bytes.ReplaceAll(data, hexAlias, hexRepl)
	}
	return data
}

func (d *Document) writeFont(b *pdfobj.Builder, entry *fontEntry) (pdfobj.Ref, error) {
	if entry.core != nil {
		ref := b.Reserve()
		var body strings.Builder
		fmt.Fprintf(&body, "<< /Type /Font /Subtype /Type1 /BaseFont /%s", pdfobj.EscapeName(entry.core.PDFName))
		if entry.core.PDFName != "Symbol" && entry.core.PDFName != "ZapfDingbats" {
			body.WriteString(" /Encoding /WinAnsiEncoding")
		}
		body.WriteString(" >>")
		b.SetObject(ref, body.String())
		return ref, nil
	}
	if entry.ttf == nil {
		return 0, core.NewError("finalize font", "font has neither core nor TrueType data", core.ErrInvalidFont)
	}
	ttf := entry.ttf
	// Mark measurement-only runes as used too; usedRunes is maintained by the
	// font as text is measured and drawn.
	usedRunes := ttf.UsedRunes()
	subset, err := ttf.Subset()
	if err != nil {
		return 0, core.NewError("finalize font", err.Error(), core.ErrInvalidFont)
	}
	tag := subsetTag(ttf.PostScriptName(), usedRunes)
	baseName := tag + "+" + ttf.PostScriptName()

	fontFileRef := b.Reserve()
	b.SetStream(fontFileRef, fmt.Sprintf("/Length1 %d", len(subset)), subset)

	descRef := b.Reserve()
	desc := ttf.Descriptor()
	flags := (desc.Flags | 4) &^ 32
	b.SetObject(descRef, fmt.Sprintf(
		"<< /Type /FontDescriptor /FontName /%s /Ascent %d /Descent %d /CapHeight %d /Flags %d /FontBBox [%d %d %d %d] /ItalicAngle %d /StemV %d /MissingWidth %d /FontFile2 %s >>",
		pdfobj.EscapeName(baseName), desc.Ascent, desc.Descent, desc.CapHeight, flags,
		desc.XMin, desc.YMin, desc.XMax, desc.YMax, desc.ItalicAngle, desc.StemV, desc.MissingWidth, fontFileRef))

	cidMapRef := b.Reserve()
	cidMap := make([]byte, 65536*2)
	for _, r := range usedRunes {
		if r < 0 || r > 0xFFFF {
			continue
		}
		gid := ttf.GlyphIndex(r)
		if gid == 0 {
			continue
		}
		binary.BigEndian.PutUint16(cidMap[int(r)*2:int(r)*2+2], gid)
	}
	b.SetStream(cidMapRef, "", cidMap)

	toUnicodeRef := b.Reserve()
	b.SetStream(toUnicodeRef, "", []byte(identityToUnicodeCMap))

	var widths strings.Builder
	widths.WriteString("[")
	for _, r := range usedRunes {
		if r < 0 || r > 0xFFFF {
			continue
		}
		fmt.Fprintf(&widths, " %d [%d]", int(r), ttf.Width1000(r))
	}
	widths.WriteString(" ]")

	cidFontRef := b.Reserve()
	b.SetObject(cidFontRef, fmt.Sprintf(
		"<< /Type /Font /Subtype /CIDFontType2 /BaseFont /%s /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor %s /DW 500 /W %s /CIDToGIDMap %s >>",
		pdfobj.EscapeName(baseName), descRef, widths.String(), cidMapRef))

	type0Ref := b.Reserve()
	b.SetObject(type0Ref, fmt.Sprintf(
		"<< /Type /Font /Subtype /Type0 /BaseFont /%s /Encoding /Identity-H /DescendantFonts [%s] /ToUnicode %s >>",
		pdfobj.EscapeName(baseName), cidFontRef, toUnicodeRef))
	return type0Ref, nil
}

func subsetTag(name string, runes []rune) string {
	h := sha1.New()
	h.Write([]byte(name))
	for _, r := range runes {
		h.Write([]byte(strconv.FormatInt(int64(r), 10)))
		h.Write([]byte{','})
	}
	sum := h.Sum(nil)
	var tag [6]byte
	for i := 0; i < 6; i++ {
		tag[i] = byte('A' + int(sum[i])%26)
	}
	return string(tag[:])
}

func (d *Document) writeImage(b *pdfobj.Builder, entry *imageEntry) pdfobj.Ref {
	info := entry.data
	ref := b.Reserve()
	var maskRef pdfobj.Ref
	if info.SMask != nil {
		maskRef = b.Reserve()
		dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceGray /BitsPerComponent 8 /Filter /FlateDecode",
			info.SMask.Width, info.SMask.Height)
		b.SetEncodedStream(maskRef, dict, info.SMask.Data)
	}
	dict := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent %d /Filter /%s",
		info.Width, info.Height, info.ColorSpace, info.BitsPerComponent, info.Filter)
	if info.Decode != "" {
		dict += " /Decode " + info.Decode
	}
	if maskRef != 0 {
		dict += fmt.Sprintf(" /SMask %s", maskRef)
	}
	b.SetEncodedStream(ref, dict, info.Data)
	return ref
}

func (d *Document) infoDictionary() string {
	var b strings.Builder
	b.WriteString("<< ")
	producer := strings.TrimSpace(d.metadata.Producer)
	if producer == "" {
		producer = "pdfgen"
	}
	fmt.Fprintf(&b, "/Producer %s ", pdfobj.TextString(producer))
	if v := d.metadata.Title; v != "" {
		fmt.Fprintf(&b, "/Title %s ", pdfobj.TextString(v))
	}
	if v := d.metadata.Author; v != "" {
		fmt.Fprintf(&b, "/Author %s ", pdfobj.TextString(v))
	}
	if v := d.metadata.Subject; v != "" {
		fmt.Fprintf(&b, "/Subject %s ", pdfobj.TextString(v))
	}
	if v := d.metadata.Keywords; v != "" {
		fmt.Fprintf(&b, "/Keywords %s ", pdfobj.TextString(v))
	}
	if v := d.metadata.Creator; v != "" {
		fmt.Fprintf(&b, "/Creator %s ", pdfobj.TextString(v))
	}
	for _, key := range sortedKeys(d.metadata.Custom) {
		value := d.metadata.Custom[key]
		fmt.Fprintf(&b, "/%s %s ", pdfobj.EscapeName(key), pdfobj.TextString(value))
	}
	creation := d.metadata.CreationDate
	if creation == "" {
		creation = formatPDFDate(d.creationDate)
	}
	mod := d.metadata.ModificationDate
	if mod == "" {
		mod = formatPDFDate(d.modDate)
	}
	fmt.Fprintf(&b, "/CreationDate %s /ModDate %s ", pdfobj.TextString(creation), pdfobj.TextString(mod))
	b.WriteString(">>")
	return b.String()
}

func formatPDFDate(t time.Time) string {
	if t.IsZero() {
		t = time.Now()
	}
	return "D:" + t.Format("20060102150405")
}

type outlineNode struct {
	entry    outlineEntry
	children []*outlineNode
	ref      pdfobj.Ref
	parent   pdfobj.Ref
	first    pdfobj.Ref
	last     pdfobj.Ref
	prev     pdfobj.Ref
	next     pdfobj.Ref
	count    int
}

func (d *Document) writeOutlines(b *pdfobj.Builder, pageRefs []pdfobj.Ref) (pdfobj.Ref, error) {
	if len(d.outlines) == 0 {
		return 0, nil
	}
	root := &outlineNode{}
	// Build nested tree from levels.
	stack := []*outlineNode{root}
	for _, e := range d.outlines {
		if e.page < 1 || e.page > len(d.pages) {
			return 0, core.NewError("finalize outlines", "bookmark page out of range", core.ErrInvalidPage)
		}
		for len(stack) > 1 && stack[len(stack)-1].entry.level >= e.level {
			stack = stack[:len(stack)-1]
		}
		parent := stack[len(stack)-1]
		node := &outlineNode{entry: e}
		parent.children = append(parent.children, node)
		stack = append(stack, node)
	}
	rootRef := b.Reserve()
	root.ref = rootRef
	var assign func(n *outlineNode, parentRef pdfobj.Ref)
	assign = func(n *outlineNode, parentRef pdfobj.Ref) {
		var total int
		for i, child := range n.children {
			child.ref = b.Reserve()
			child.parent = parentRef
			if i == 0 {
				n.first = child.ref
			}
			if i > 0 {
				child.prev = n.children[i-1].ref
				n.children[i-1].next = child.ref
			}
			if i == len(n.children)-1 {
				n.last = child.ref
			}
			assign(child, n.ref)
			total += 1 + child.count
		}
		n.count = total
	}
	assign(root, rootRef)
	var writeNode func(n *outlineNode)
	writeNode = func(n *outlineNode) {
		for _, child := range n.children {
			writeNode(child)
			p := d.pages[child.entry.page-1]
			yPt := p.heightPt - child.entry.y*d.k
			var body strings.Builder
			fmt.Fprintf(&body, "<< /Title %s /Parent %s /Dest [%s /XYZ 0 %s null]",
				pdfobj.TextString(child.entry.title), child.parent, pageRefs[child.entry.page-1], pdfobj.Num(yPt))
			if child.prev != 0 {
				fmt.Fprintf(&body, " /Prev %s", child.prev)
			}
			if child.next != 0 {
				fmt.Fprintf(&body, " /Next %s", child.next)
			}
			if child.first != 0 {
				fmt.Fprintf(&body, " /First %s", child.first)
			}
			if child.last != 0 {
				fmt.Fprintf(&body, " /Last %s", child.last)
			}
			if len(child.children) > 0 {
				fmt.Fprintf(&body, " /Count %d", child.count)
			}
			body.WriteString(" >>")
			b.SetObject(child.ref, body.String())
		}
	}
	writeNode(root)
	var rootBody strings.Builder
	fmt.Fprintf(&rootBody, "<< /Type /Outlines /Count %d", root.count)
	if root.first != 0 {
		fmt.Fprintf(&rootBody, " /First %s", root.first)
	}
	if root.last != 0 {
		fmt.Fprintf(&rootBody, " /Last %s", root.last)
	}
	rootBody.WriteString(" >>")
	b.SetObject(rootRef, rootBody.String())
	return rootRef, nil
}
