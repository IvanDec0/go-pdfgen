package pdfdoc

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func makePNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png: %v", err)
	}
	return buf.Bytes()
}

func TestMetadataRoundTrip(t *testing.T) {
	doc := openTestDoc(t, 1)
	if err := doc.SetMetadata(Metadata{
		Title:    "Hola",
		Author:   "Ivan",
		Subject:  "Testing",
		Keywords: "one, two",
		Creator:  "FileForge",
		Producer: "go-pdfgen",
	}); err != nil {
		t.Fatalf("set metadata: %v", err)
	}
	if err := doc.AddKeywords([]string{"two", "three"}); err != nil {
		t.Fatalf("add keywords: %v", err)
	}
	if err := doc.AddProperty("Custom", "Value"); err != nil {
		t.Fatalf("add property: %v", err)
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	meta, err := reopened.Metadata()
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if meta.Title != "Hola" || meta.Author != "Ivan" || meta.Keywords != "one, two, three" {
		t.Fatalf("metadata = %+v", meta)
	}
	props, err := reopened.Properties()
	if err != nil || props["Custom"] != "Value" {
		t.Fatalf("props = %v, %v", props, err)
	}
	if err := reopened.RemoveKeywords([]string{"TWO"}); err != nil {
		t.Fatalf("remove keyword: %v", err)
	}
	meta, _ = reopened.Metadata()
	if meta.Keywords != "one, three" {
		t.Fatalf("keywords after remove = %q", meta.Keywords)
	}
	if err := reopened.SetXMP([]byte("<x:xmpmeta/>")); err != nil {
		t.Fatalf("set xmp: %v", err)
	}
	xmp, err := reopened.XMP()
	if err != nil || string(xmp) != "<x:xmpmeta/>" {
		t.Fatalf("xmp = %q, %v", xmp, err)
	}
}

func TestBookmarksRoundTrip(t *testing.T) {
	doc := openTestDoc(t, 3)
	bookmarks := []Bookmark{
		{Title: "Chapter 1", Page: 1, Open: true, Children: []Bookmark{
			{Title: "Section 1.1", Page: 2},
		}},
		{Title: "Chapter 2", Page: 3, Open: true},
	}
	if err := doc.SetBookmarks(bookmarks); err != nil {
		t.Fatalf("set bookmarks: %v", err)
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	tree, err := reopened.Bookmarks()
	if err != nil {
		t.Fatalf("bookmarks: %v", err)
	}
	if len(tree) != 2 || tree[0].Title != "Chapter 1" || len(tree[0].Children) != 1 {
		t.Fatalf("tree = %+v", tree)
	}
	if tree[0].Children[0].Page != 2 || tree[1].Page != 3 {
		t.Fatalf("pages = %+v", tree)
	}
	flat, err := reopened.FlatBookmarks()
	if err != nil || len(flat) != 3 || flat[1].Level != 1 {
		t.Fatalf("flat = %+v, %v", flat, err)
	}
}

func TestAttachmentsRoundTrip(t *testing.T) {
	doc := openTestDoc(t, 1)
	if err := doc.AddAttachment(Attachment{
		Name:        "data.txt",
		Description: "hello",
		MIMEType:    "text/plain",
		Data:        []byte("payload"),
	}); err != nil {
		t.Fatalf("add attachment: %v", err)
	}
	if err := doc.AddAttachment(Attachment{Name: "other.bin", Data: []byte{1, 2, 3}}); err != nil {
		t.Fatalf("add second attachment: %v", err)
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	attachments, err := reopened.Attachments()
	if err != nil {
		t.Fatalf("attachments: %v", err)
	}
	if len(attachments) != 2 || attachments[0].Name != "data.txt" || string(attachments[0].Data) != "payload" {
		t.Fatalf("attachments = %+v", attachments)
	}
	payload, err := reopened.ExtractAttachment("other.bin")
	if err != nil || !bytes.Equal(payload, []byte{1, 2, 3}) {
		t.Fatalf("payload = %v, %v", payload, err)
	}
	if err := reopened.RemoveAttachment("data.txt"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	attachments, _ = reopened.Attachments()
	if len(attachments) != 1 {
		t.Fatalf("remaining = %+v", attachments)
	}
}

func TestAnnotationsAddReadFlatten(t *testing.T) {
	doc := openTestDoc(t, 2)
	before, err := doc.pageContent(doc.Pages()[0])
	if err != nil {
		t.Fatalf("content: %v", err)
	}
	if err := doc.AddTextAnnotation(1, Rect{X1: 50, Y1: 50, X2: 120, Y2: 90}, "Note", TextAnnotationOptions{Author: "Ivan"}); err != nil {
		t.Fatalf("add text annotation: %v", err)
	}
	if err := doc.AddLinkAnnotation(2, Rect{X1: 10, Y1: 10, X2: 100, Y2: 30}, "https://example.com"); err != nil {
		t.Fatalf("add link: %v", err)
	}
	infos, err := doc.Annotations(0)
	if err != nil || len(infos) != 2 {
		t.Fatalf("annotations = %+v, %v", infos, err)
	}
	if infos[0].Type != "Text" || infos[0].Contents != "Note" || infos[1].URI != "https://example.com" {
		t.Fatalf("annotation infos = %+v", infos)
	}
	if err := doc.FlattenAnnotations(); err != nil {
		t.Fatalf("flatten: %v", err)
	}
	if count := doc.AnnotationCount(); count != 0 {
		t.Fatalf("annotations after flatten = %d", count)
	}
	after, err := doc.pageContent(doc.Pages()[0])
	if err != nil {
		t.Fatalf("content after: %v", err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("page content did not change after flatten")
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.AnnotationCount() != 0 {
		t.Fatalf("reopened annotations = %d", reopened.AnnotationCount())
	}
}

func TestStampModes(t *testing.T) {
	doc := openTestDoc(t, 2)
	before, _ := doc.pageContent(doc.Pages()[0])

	count, err := doc.Stamp(StampOptions{
		Mode:          StampModePageNumbers,
		PageSelection: "1-2",
		Anchor:        "bc",
		TextFormat:    "Page %p of %P",
		FontSize:      10,
		Opacity:       1,
		OnTop:         true,
	}, 0)
	if err != nil || count != 2 {
		t.Fatalf("page numbers: count=%d err=%v", count, err)
	}
	after, _ := doc.pageContent(doc.Pages()[0])
	if bytes.Equal(before, after) || !bytes.Contains(after, []byte("Page 1 of 2")) {
		t.Fatalf("page content not stamped: %s", after)
	}

	if _, err := doc.Stamp(StampOptions{
		Mode:          StampModeBates,
		PageSelection: "1-2",
		Anchor:        "br",
		Prefix:        "DOC",
		Suffix:        "END",
		Separator:     "-",
		Padding:       4,
		StartNumber:   7,
		FontSize:      9,
		Opacity:       1,
		OnTop:         true,
	}, 0); err != nil {
		t.Fatalf("bates: %v", err)
	}
	page2, _ := doc.pageContent(doc.Pages()[1])
	if !bytes.Contains(page2, []byte("DOC-0008-END")) {
		t.Fatalf("bates text missing: %s", page2)
	}

	if _, err := doc.Stamp(StampOptions{
		Mode:          StampModeWatermark,
		PageSelection: "1",
		Text:          "CONFIDENTIAL",
		FontSize:      36,
		Color:         "#ff0000",
		Opacity:       0.3,
		Diagonal:      true,
		OnTop:         true,
	}, 0); err != nil {
		t.Fatalf("watermark: %v", err)
	}
	if _, err := doc.Stamp(StampOptions{
		Mode:          StampModeWatermark,
		PageSelection: "2",
		Text:          "REPEAT",
		FontSize:      12,
		Opacity:       0.5,
		Repeat:        true,
		OnTop:         true,
	}, 0); err != nil {
		t.Fatalf("repeat watermark: %v", err)
	}
	pngData := makePNG(t, 40, 20)
	if _, err := doc.Stamp(StampOptions{
		Mode:          StampModeImageStamp,
		PageSelection: "1",
		ImageData:     pngData,
		X:             0.5,
		Y:             0.5,
		Scale:         0.25,
		Opacity:       1,
		OnTop:         true,
	}, 0); err != nil {
		t.Fatalf("image stamp: %v", err)
	}
	if _, err := doc.Stamp(StampOptions{
		Mode:          StampModeWatermark,
		PageSelection: "1",
		ImageData:     pngData,
		Opacity:       0.5,
		OnTop:         true,
	}, 0); err != nil {
		t.Fatalf("image watermark: %v", err)
	}

	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if reopened.PageCount() != 2 {
		t.Fatalf("page count = %d", reopened.PageCount())
	}
	images, err := reopened.ExtractImages()
	if err != nil || len(images) < 1 {
		t.Fatalf("extracted images = %d, %v", len(images), err)
	}
	if images[0].Format != "png" || images[0].Width != 40 {
		t.Fatalf("image = %+v", images[0])
	}
}

func TestExtractImagesFromGeneratedPDF(t *testing.T) {
	doc, err := pdfgen.New()
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	pngData := makePNG(t, 30, 20)
	if err := doc.RegisterImageBytes("logo", pngData, pdfgen.ImageOptions{ImageType: pdfgen.ImageTypePNG}); err != nil {
		t.Fatalf("register: %v", err)
	}
	if err := doc.AddPage(); err != nil {
		t.Fatalf("page: %v", err)
	}
	if err := doc.Image("logo", 20, 20, 60, 40, false); err != nil {
		t.Fatalf("image: %v", err)
	}
	data, err := doc.Bytes()
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	opened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	images, err := opened.ExtractImages()
	if err != nil || len(images) != 1 {
		t.Fatalf("images = %+v, %v", images, err)
	}
	if images[0].Width != 30 || images[0].Height != 20 || images[0].Format != "png" {
		t.Fatalf("image = %+v", images[0])
	}
}

func TestNUpAndBooklet(t *testing.T) {
	doc := openTestDoc(t, 5)
	out, err := doc.NUp(NUpOptions{PerSheet: 2, Paper: "A4", Orientation: "portrait"})
	if err != nil {
		t.Fatalf("nup: %v", err)
	}
	if out.PageCount() != 3 {
		t.Fatalf("nup page count = %d", out.PageCount())
	}
	w, h, err := out.PageDimensions(1)
	if err != nil || w != 595 || h != 842 {
		t.Fatalf("nup dims = %v x %v, %v", w, h, err)
	}
	data, err := out.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("nup bytes: %v", err)
	}
	if _, err := Open(data, OpenOptions{}); err != nil {
		t.Fatalf("reopen nup: %v", err)
	}

	bookletDoc := openTestDoc(t, 3)
	booklet, err := bookletDoc.NUp(NUpOptions{PerSheet: 2, Paper: "A4", Orientation: "portrait", Booklet: true})
	if err != nil {
		t.Fatalf("booklet: %v", err)
	}
	if booklet.PageCount() != 2 {
		t.Fatalf("booklet page count = %d", booklet.PageCount())
	}
	bookletData, err := booklet.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("booklet bytes: %v", err)
	}
	reopened, err := Open(bookletData, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen booklet: %v", err)
	}
	if reopened.PageCount() != 2 {
		t.Fatalf("reopened booklet count = %d", reopened.PageCount())
	}

	fourUpDoc := openTestDoc(t, 8)
	booklet4, err := fourUpDoc.NUp(NUpOptions{PerSheet: 4, Paper: "A4", Orientation: "portrait", Booklet: true})
	if err != nil {
		t.Fatalf("4up booklet: %v", err)
	}
	if booklet4.PageCount() != NUpExpectedPageCount(8, 4, true) {
		t.Fatalf("4up booklet count = %d", booklet4.PageCount())
	}
}

func TestEncryptDecryptPermissions(t *testing.T) {
	doc := openTestDoc(t, 1)
	restricted := pdfcorePermissions(false, true, false, false)
	if err := doc.Encrypt(EncryptionOptions{
		UserPassword:  "user",
		OwnerPassword: "owner",
		Algorithm:     "aes-128",
		Permissions:   &restricted,
	}); err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	if _, err := Open(data, OpenOptions{}); err == nil {
		t.Fatal("expected encrypted document to need a password")
	}
	opened, err := Open(data, OpenOptions{Password: "user"})
	if err != nil {
		t.Fatalf("open user: %v", err)
	}
	perms := opened.Permissions()
	if perms.Print || !perms.Copy || perms.Modify {
		t.Fatalf("permissions = %+v", perms)
	}
	if opened.EncryptionAlgorithm() != "aes-128" {
		t.Fatalf("algorithm = %q", opened.EncryptionAlgorithm())
	}
	if err := opened.Decrypt(); err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	plain, err := opened.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("decrypted bytes: %v", err)
	}
	if _, err := Open(plain, OpenOptions{}); err != nil {
		t.Fatalf("open decrypted: %v", err)
	}

	// AES-256 round trip.
	doc2 := openTestDoc(t, 1)
	if err := doc2.Encrypt(EncryptionOptions{UserPassword: "pw", Algorithm: "aes-256"}); err != nil {
		t.Fatalf("encrypt aes256: %v", err)
	}
	enc256, err := doc2.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes aes256: %v", err)
	}
	if _, err := Open(enc256, OpenOptions{Password: "pw"}); err != nil {
		t.Fatalf("open aes256: %v", err)
	}
}

func pdfcorePermissions(print, copy, modify, annotate bool) (p pdfcore.Permissions) {
	p.Print = print
	p.Copy = copy
	p.Modify = modify
	p.Annotate = annotate
	p.FillForms = false
	p.Accessibility = true
	p.Assemble = false
	p.HighQualityPrint = false
	return p
}

func TestOptimizeRemovesUnreachableObjects(t *testing.T) {
	doc := openTestDoc(t, 2)
	if err := doc.SetBookmarks([]Bookmark{{Title: "One", Page: 1}}); err != nil {
		t.Fatalf("bookmarks 1: %v", err)
	}
	if err := doc.SetBookmarks([]Bookmark{{Title: "Two", Page: 2}}); err != nil {
		t.Fatalf("bookmarks 2: %v", err)
	}
	removed, err := doc.Optimize()
	if err != nil {
		t.Fatalf("optimize: %v", err)
	}
	if removed == 0 {
		t.Fatal("expected unreachable outline objects to be removed")
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	bookmarks, err := reopened.Bookmarks()
	if err != nil || len(bookmarks) != 1 || bookmarks[0].Title != "Two" {
		t.Fatalf("bookmarks = %+v, %v", bookmarks, err)
	}
}

func TestFormFieldsFillLockAndFlatten(t *testing.T) {
	gen, err := pdfgen.New()
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("font: %v", err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatalf("page: %v", err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "fullName", Type: pdfgen.FormFieldText, X: 20, Y: 20, Width: 120, Height: 20,
	}); err != nil {
		t.Fatalf("text field: %v", err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "agree", Type: pdfgen.FormFieldCheckbox, X: 20, Y: 50, Width: 14, Height: 14,
	}); err != nil {
		t.Fatalf("checkbox: %v", err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "color", Type: pdfgen.FormFieldDropdown, X: 20, Y: 80, Width: 100, Height: 20,
		Options: []string{"Red", "Green", "Blue"}, Value: "Red",
	}); err != nil {
		t.Fatalf("dropdown: %v", err)
	}
	data, err := gen.Bytes()
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	fields, err := doc.FormFields()
	if err != nil {
		t.Fatalf("fields: %v", err)
	}
	if len(fields) != 3 {
		t.Fatalf("fields = %+v", fields)
	}
	byName := map[string]FormField{}
	for _, field := range fields {
		byName[field.Name] = field
	}
	if byName["fullName"].Type != FormFieldTypeText || byName["agree"].Type != FormFieldTypeCheckbox || byName["color"].Type != FormFieldTypeCombo {
		t.Fatalf("field types = %+v", byName)
	}
	if err := doc.FillForm(map[string]any{
		"fullName": "Ada Lovelace",
		"agree":    true,
		"color":    "Blue",
	}); err != nil {
		t.Fatalf("fill: %v", err)
	}
	locked, err := doc.LockFormFields()
	if err != nil || locked != 3 {
		t.Fatalf("lock = %d, %v", locked, err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	fields, err = reopened.FormFields()
	if err != nil {
		t.Fatalf("fields after: %v", err)
	}
	byName = map[string]FormField{}
	for _, field := range fields {
		byName[field.Name] = field
	}
	if byName["fullName"].Value != "Ada Lovelace" || byName["agree"].Value != true || byName["color"].Value != "Blue" {
		t.Fatalf("filled values = %+v", byName)
	}
	acroObj, ok := reopened.Catalog().Get("AcroForm")
	if !ok {
		t.Fatal("filled form lost its AcroForm dictionary")
	}
	acroResolved, err := reopened.file.Resolve(acroObj)
	if err != nil {
		t.Fatalf("resolve AcroForm: %v", err)
	}
	acroForm, ok := acroResolved.(pdfcore.Dict)
	if !ok {
		t.Fatalf("AcroForm is %T", acroResolved)
	}
	if need, ok := acroForm.BoolValue("NeedAppearances"); ok && need {
		t.Fatal("NeedAppearances was left true even though appearances were generated")
	}
	if !byName["fullName"].ReadOnly {
		t.Fatal("expected field to be read-only after lock")
	}
	jsonData, err := reopened.ExportFormJSON()
	if err != nil || len(jsonData) == 0 {
		t.Fatalf("export json: %v", err)
	}
	if err := reopened.FlattenForm(); err != nil {
		t.Fatalf("flatten: %v", err)
	}
	fields, _ = reopened.FormFields()
	if len(fields) != 0 {
		t.Fatalf("fields after flatten = %+v", fields)
	}
	flatData, err := reopened.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("flat bytes: %v", err)
	}
	if _, err := Open(flatData, OpenOptions{}); err != nil {
		t.Fatalf("reopen flat: %v", err)
	}
}
