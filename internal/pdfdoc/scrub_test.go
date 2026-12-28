package pdfdoc

import (
	"bytes"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

var richSentinels = []string{
	"SECRET_TITLE_SENTINEL",
	"SECRET_AUTHOR_SENTINEL",
	"SECRET_SUBJECT_SENTINEL",
	"SECRET_KEYWORD_SENTINEL",
	"SECRET_CREATOR_SENTINEL",
	"SECRET_PRODUCER_SENTINEL",
	"SECRET_CUSTOM_SENTINEL",
	"SECRET_XMP_TITLE_SENTINEL",
	"SECRET_XMP_CREATOR_SENTINEL",
	"SECRET_XMP_DESC_SENTINEL",
	"SECRET_XMP_SUBJECT_SENTINEL",
	"SECRET_XMP_KEYWORDS_SENTINEL",
	"SECRET_XMP_PRODUCER_SENTINEL",
	"SECRET_XMP_TOOL_SENTINEL",
	"SECRET_XMP_DATE_SENTINEL",
	"SECRET_OPENACTION_JS_SENTINEL",
	"SECRET_CATALOG_AA_JS_SENTINEL",
	"SECRET_NAMES_JS_SENTINEL",
	"SECRET_PAGE_AA_JS_SENTINEL",
	"SECRET_ANNOT_JS_SENTINEL",
	"SECRET_ANNOT_AA_JS_SENTINEL",
	"SECRET_ANNOT_AP_SENTINEL",
	"SECRET_FIELD_A_JS_SENTINEL",
	"SECRET_FIELD_AA_JS_SENTINEL",
	"SECRET_ANNOTATION_SENTINEL",
	"SECRET_ANNOT_AUTHOR_SENTINEL",
	"SECRET_ANNOT_SUBJECT_SENTINEL",
	"SECRET_SQUARE_ANNOT_SENTINEL",
	"SECRET_ATTACHMENT_NAME_SENTINEL",
	"SECRET_ATTACHMENT_DESC_SENTINEL",
	"SECRET_ATTACHMENT_CONTENT_SENTINEL",
	"SECRET_FORM_NAME_SENTINEL",
	"SECRET_FORM_VALUE_SENTINEL",
	"SECRET_THUMB_SENTINEL",
}

const richXMP = `<?xpacket begin="" id="W5M0MpCehiHzreSzNTczkc9d"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:dc="http://purl.org/dc/elements/1.1/"
      xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
      xmlns:xmp="http://ns.adobe.com/xap/1.0/"
      xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
      <dc:title><rdf:Alt><rdf:li xml:lang="x-default">SECRET_XMP_TITLE_SENTINEL</rdf:li></rdf:Alt></dc:title>
      <dc:creator><rdf:Seq><rdf:li>SECRET_XMP_CREATOR_SENTINEL</rdf:li></rdf:Seq></dc:creator>
      <dc:description><rdf:Alt><rdf:li xml:lang="x-default">SECRET_XMP_DESC_SENTINEL</rdf:li></rdf:Alt></dc:description>
      <dc:subject><rdf:Bag><rdf:li>SECRET_XMP_SUBJECT_SENTINEL</rdf:li></rdf:Bag></dc:subject>
      <pdf:Producer>SECRET_XMP_PRODUCER_SENTINEL</pdf:Producer>
      <pdf:Keywords>SECRET_XMP_KEYWORDS_SENTINEL</pdf:Keywords>
      <xmp:CreatorTool>SECRET_XMP_TOOL_SENTINEL</xmp:CreatorTool>
      <xmp:CreateDate>SECRET_XMP_DATE_SENTINEL</xmp:CreateDate>
      <xmp:ModifyDate>SECRET_XMP_DATE_SENTINEL</xmp:ModifyDate>
      <pdfaid:part>2</pdfaid:part>
      <pdfaid:conformance>B</pdfaid:conformance>
    </rdf:Description>
  </rdf:RDF>
</x:xmpmeta>
<?xpacket end="w"?>`

func makeRichPDF(t testing.TB) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	gen.SetTitle("SECRET_TITLE_SENTINEL")
	gen.SetAuthor("SECRET_AUTHOR_SENTINEL")
	gen.SetSubject("SECRET_SUBJECT_SENTINEL")
	gen.SetKeywords("SECRET_KEYWORD_SENTINEL")
	gen.SetCreator("SECRET_CREATOR_SENTINEL")
	gen.SetProducer("SECRET_PRODUCER_SENTINEL")
	gen.SetCustomMetadata("SecretCustom", "SECRET_CUSTOM_SENTINEL")
	gen.SetLanguage("en-US")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatalf("AddPage 1: %v", err)
	}
	gen.Text(50, 100, "KEEP_PAGE_CONTENT_SENTINEL page one")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText,
		X:    40, Y: 140, Width: 20, Height: 20,
		Contents: "SECRET_ANNOTATION_SENTINEL",
		Title:    "SECRET_ANNOT_AUTHOR_SENTINEL",
		Subject:  "SECRET_ANNOT_SUBJECT_SENTINEL",
	}); err != nil {
		t.Fatalf("AddAnnotation Text: %v", err)
	}
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationSquare,
		X:    80, Y: 140, Width: 30, Height: 30,
		Contents: "SECRET_SQUARE_ANNOT_SENTINEL",
	}); err != nil {
		t.Fatalf("AddAnnotation Square: %v", err)
	}
	if err := gen.AddFormField(pdfgen.FormField{
		Name: "SECRET_FORM_NAME_SENTINEL",
		Type: pdfgen.FormFieldText,
		X:    50, Y: 200, Width: 120, Height: 20,
		Value: "SECRET_FORM_VALUE_SENTINEL",
	}); err != nil {
		t.Fatalf("AddFormField: %v", err)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name:        "SECRET_ATTACHMENT_NAME_SENTINEL.txt",
		Description: "SECRET_ATTACHMENT_DESC_SENTINEL",
		MIMEType:    "text/plain",
		Data:        []byte("SECRET_ATTACHMENT_CONTENT_SENTINEL"),
	}); err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatalf("AddPage 2: %v", err)
	}
	gen.Text(50, 100, "KEEP_PAGE_CONTENT_SENTINEL page two")
	gen.AddBookmark(0, "Overview", 1, 0)
	base, err := gen.Bytes()
	if err != nil {
		t.Fatalf("gen.Bytes: %v", err)
	}

	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatalf("Open base: %v", err)
	}
	catalog := doc.Catalog()
	if err := doc.SetPageLabels([]PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "front-", StartNumber: 1},
		{StartPage: 1, Style: PageLabelStyleDecimal, Prefix: "p-", StartNumber: 3},
	}); err != nil {
		t.Fatalf("SetPageLabels: %v", err)
	}
	if err := doc.SetXMP([]byte(richXMP)); err != nil {
		t.Fatalf("SetXMP: %v", err)
	}
	// Keep XMP uncompressed so raw-byte verification sees the sentinel if the
	// metadata stream is ever left behind.
	xmpRef, ok := catalog["Metadata"].(pdfcore.Ref)
	if !ok {
		t.Fatal("catalog Metadata is not an indirect reference")
	}
	xmpObj, err := doc.file.Resolve(xmpRef)
	if err != nil {
		t.Fatalf("resolve XMP: %v", err)
	}
	xmpStream, ok := xmpObj.(*pdfcore.Stream)
	if !ok {
		t.Fatalf("XMP Metadata is %T", xmpObj)
	}
	delete(xmpStream.Dict, "Filter")
	delete(xmpStream.Dict, "DecodeParms")
	xmpStream.Data = []byte(richXMP)
	doc.file.SetObject(xmpRef.Num, xmpStream)

	page1 := doc.Pages()[0]
	page2 := doc.Pages()[1]

	// Locate the Text annotation and the form field dict.
	firstAnnotRef := pdfcore.Ref{}
	var annotsArr pdfcore.Array
	if annotsObj, ok := page1.Dict.Get("Annots"); ok {
		resolved, err := doc.file.Resolve(annotsObj)
		if err != nil {
			t.Fatalf("resolve Annots: %v", err)
		}
		if arr, ok := resolved.(pdfcore.Array); ok {
			annotsArr = arr
		}
	}
	for _, item := range annotsArr {
		ref, ok := item.(pdfcore.Ref)
		if !ok {
			continue
		}
		resolved, err := doc.file.GetObject(ref.Num)
		if err != nil {
			continue
		}
		if dict, ok := resolved.(pdfcore.Dict); ok {
			if subtype, _ := dict.NameValue("Subtype"); subtype == "Text" {
				firstAnnotRef = ref
				break
			}
		}
	}
	if firstAnnotRef.Num == 0 {
		t.Fatal("Text annotation reference not found")
	}
	annotObj, err := doc.file.GetObject(firstAnnotRef.Num)
	if err != nil {
		t.Fatalf("get annotation: %v", err)
	}
	annotDict := annotObj.(pdfcore.Dict)
	annotDict["A"] = pdfcore.Dict{
		"S":  pdfcore.Name("JavaScript"),
		"JS": pdfcore.EncodeTextString("SECRET_ANNOT_JS_SENTINEL"),
	}
	annotDict["AA"] = pdfcore.Dict{
		"E": pdfcore.Dict{
			"S":  pdfcore.Name("JavaScript"),
			"JS": pdfcore.EncodeTextString("SECRET_ANNOT_AA_JS_SENTINEL"),
		},
	}
	annotAPRef := doc.file.AddObject(&pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":    pdfcore.Name("XObject"),
			"Subtype": pdfcore.Name("Form"),
			"BBox":    pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(20), pdfcore.Int(20)},
		},
		Data: []byte("SECRET_ANNOT_AP_SENTINEL"),
	})
	annotDict["AP"] = pdfcore.Dict{"N": annotAPRef}
	doc.file.SetObject(firstAnnotRef.Num, annotDict)

	fields, err := doc.FormFields()
	if err != nil {
		t.Fatalf("FormFields: %v", err)
	}
	if len(fields) != 1 {
		t.Fatalf("form fields = %d, want 1", len(fields))
	}
	field := fields[0]
	field.fieldDict["A"] = pdfcore.Dict{
		"S":  pdfcore.Name("JavaScript"),
		"JS": pdfcore.EncodeTextString("SECRET_FIELD_A_JS_SENTINEL"),
	}
	field.fieldDict["AA"] = pdfcore.Dict{
		"K": pdfcore.Dict{
			"S":  pdfcore.Name("JavaScript"),
			"JS": pdfcore.EncodeTextString("SECRET_FIELD_AA_JS_SENTINEL"),
		},
	}
	doc.file.SetObject(field.fieldRef.Num, field.fieldDict)

	// Uncompress the attachment stream for raw-byte verification.
	entries, err := doc.embeddedFileEntries()
	if err != nil {
		t.Fatalf("embeddedFileEntries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("attachments = %d, want 1", len(entries))
	}
	specObj, err := doc.file.Resolve(entries[0].spec)
	if err != nil {
		t.Fatalf("resolve attachment spec: %v", err)
	}
	specDict := specObj.(pdfcore.Dict)
	efObj, _ := specDict.Get("EF")
	efResolved, err := doc.file.Resolve(efObj)
	if err != nil {
		t.Fatalf("resolve EF: %v", err)
	}
	efDict := efResolved.(pdfcore.Dict)
	streamObj, _ := efDict.Get("UF")
	streamRef, ok := streamObj.(pdfcore.Ref)
	if !ok {
		streamObj, _ = efDict.Get("F")
		streamRef, ok = streamObj.(pdfcore.Ref)
	}
	if !ok {
		t.Fatal("attachment stream reference not found")
	}
	attachObj, err := doc.file.GetObject(streamRef.Num)
	if err != nil {
		t.Fatalf("get attachment stream: %v", err)
	}
	attachStream := attachObj.(*pdfcore.Stream)
	delete(attachStream.Dict, "Filter")
	delete(attachStream.Dict, "DecodeParms")
	attachStream.Data = []byte("SECRET_ATTACHMENT_CONTENT_SENTINEL")
	doc.file.SetObject(streamRef.Num, attachStream)

	// Names: add a JavaScript name tree and keep a Dests tree to verify
	// non-JavaScript Names entries survive.
	namesObj, ok := catalog.Get("Names")
	if !ok {
		t.Fatal("catalog Names missing")
	}
	namesResolved, err := doc.file.Resolve(namesObj)
	if err != nil {
		t.Fatalf("resolve Names: %v", err)
	}
	names := namesResolved.(pdfcore.Dict)
	names["JavaScript"] = pdfcore.Dict{
		"Names": pdfcore.Array{
			pdfcore.EncodeTextString("secret.js"),
			pdfcore.Dict{
				"S":  pdfcore.Name("JavaScript"),
				"JS": pdfcore.EncodeTextString("SECRET_NAMES_JS_SENTINEL"),
			},
		},
	}
	names["Dests"] = pdfcore.Dict{
		"Names": pdfcore.Array{
			pdfcore.EncodeTextString("keep-destination"),
			pdfcore.Array{page1.Ref, pdfcore.Name("Fit")},
		},
	}
	if namesRef, ok := namesObj.(pdfcore.Ref); ok {
		doc.file.SetObject(namesRef.Num, names)
	}

	// Document OpenAction and additional actions.
	catalog["OpenAction"] = pdfcore.Dict{
		"S":  pdfcore.Name("JavaScript"),
		"JS": pdfcore.EncodeTextString("SECRET_OPENACTION_JS_SENTINEL"),
	}
	catalog["AA"] = pdfcore.Dict{
		"WC": pdfcore.Dict{
			"S":  pdfcore.Name("JavaScript"),
			"JS": pdfcore.EncodeTextString("SECRET_CATALOG_AA_JS_SENTINEL"),
		},
	}
	destProfileRef := doc.file.AddObject(&pdfcore.Stream{Dict: pdfcore.Dict{}})
	catalog["OutputIntents"] = pdfcore.Array{
		pdfcore.Dict{
			"Type":                      pdfcore.Name("OutputIntent"),
			"S":                         pdfcore.Name("GTS_PDFA1"),
			"OutputConditionIdentifier": pdfcore.EncodeTextString("sRGB"),
			"Info":                      pdfcore.EncodeTextString("sRGB profile"),
			"RegistryName":              pdfcore.EncodeTextString("http://www.color.org"),
			"DestOutputProfile":         destProfileRef,
		},
	}

	// Page actions, thumbnail and structure tree pointing at the annotation.
	page1.Dict["AA"] = pdfcore.Dict{
		"O": pdfcore.Dict{
			"S":  pdfcore.Name("JavaScript"),
			"JS": pdfcore.EncodeTextString("SECRET_PAGE_AA_JS_SENTINEL"),
		},
	}
	thumbRef := doc.file.AddObject(&pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":             pdfcore.Name("XObject"),
			"Subtype":          pdfcore.Name("Image"),
			"Width":            pdfcore.Int(1),
			"Height":           pdfcore.Int(1),
			"ColorSpace":       pdfcore.Name("DeviceGray"),
			"BitsPerComponent": pdfcore.Int(8),
		},
		Data: []byte("SECRET_THUMB_SENTINEL"),
	})
	page1.Dict["Thumb"] = thumbRef
	doc.file.SetObject(page1.Ref.Num, page1.Dict)

	structRootRef := doc.file.AddObject(pdfcore.Dict{
		"Type": pdfcore.Name("StructTreeRoot"),
		"K": pdfcore.Array{
			pdfcore.Dict{
				"Type": pdfcore.Name("StructElem"),
				"S":    pdfcore.Name("Link"),
				"K": pdfcore.Array{
					pdfcore.Dict{
						"Type": pdfcore.Name("OBJR"),
						"Obj":  firstAnnotRef,
					},
				},
			},
		},
	})
	catalog["StructTreeRoot"] = structRootRef
	catalog["MarkInfo"] = pdfcore.Dict{"Marked": pdfcore.Bool(true)}

	_ = page2
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("doc.Bytes: %v", err)
	}
	return out
}

func TestInspectRichDocument(t *testing.T) {
	data := makeRichPDF(t)
	for _, sentinel := range richSentinels {
		if !bytes.Contains(data, []byte(sentinel)) {
			t.Fatalf("fixture does not contain sentinel %q in raw bytes", sentinel)
		}
	}
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	beforeBytes, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes before inspect: %v", err)
	}
	report, err := doc.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	afterBytes, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes after inspect: %v", err)
	}
	if !bytes.Equal(beforeBytes, afterBytes) {
		t.Fatal("Inspect mutated the document")
	}
	if report.Version != doc.Version() || report.PageCount != 2 || report.Encrypted {
		t.Fatalf("basic report = %+v", report)
	}
	if len(report.Warnings) != 0 {
		t.Fatalf("inspect warnings = %+v", report.Warnings)
	}
	// Info entries sorted and complete.
	if len(report.Info) == 0 {
		t.Fatal("Info entries missing")
	}
	for i := 1; i < len(report.Info); i++ {
		if report.Info[i-1].Key >= report.Info[i].Key {
			t.Fatalf("Info entries not sorted: %+v", report.Info)
		}
	}
	info := map[string]string{}
	for _, entry := range report.Info {
		info[entry.Key] = entry.Value
	}
	if info["Title"] != "SECRET_TITLE_SENTINEL" || info["Author"] != "SECRET_AUTHOR_SENTINEL" ||
		info["SecretCustom"] != "SECRET_CUSTOM_SENTINEL" {
		t.Fatalf("Info entries = %+v", report.Info)
	}
	if !report.HasXMP || report.XMP.Title != "SECRET_XMP_TITLE_SENTINEL" ||
		report.XMP.Description != "SECRET_XMP_DESC_SENTINEL" ||
		report.XMP.PDFAPart != "2" || report.XMP.PDFAConformance != "B" {
		t.Fatalf("XMP report = %+v", report.XMP)
	}
	if !reflect.DeepEqual(report.XMP.Creator, []string{"SECRET_XMP_CREATOR_SENTINEL"}) ||
		!reflect.DeepEqual(report.XMP.Subject, []string{"SECRET_XMP_SUBJECT_SENTINEL"}) {
		t.Fatalf("XMP lists = %+v", report.XMP)
	}
	if string(report.XMP.Raw) != richXMP || len(report.XMP.Warnings) != 0 {
		t.Fatalf("XMP raw/warnings = len %d %+v", len(report.XMP.Raw), report.XMP.Warnings)
	}
	if len(report.Fonts) == 0 || report.Fonts[0].BaseFont != "Helvetica" || report.Fonts[0].Embedded {
		t.Fatalf("Fonts = %+v", report.Fonts)
	}
	if report.AnnotationCount < 3 {
		t.Fatalf("AnnotationCount = %d", report.AnnotationCount)
	}
	typeCounts := map[string]int{}
	for _, entry := range report.AnnotationTypes {
		typeCounts[entry.Type] = entry.Count
	}
	if typeCounts["Text"] != 1 || typeCounts["Square"] != 1 {
		t.Fatalf("AnnotationTypes = %+v", report.AnnotationTypes)
	}
	if len(report.PageAnnotations) == 0 || report.PageAnnotations[0].Page != 1 ||
		report.PageAnnotations[0].Count < 3 {
		t.Fatalf("PageAnnotations = %+v", report.PageAnnotations)
	}
	if report.AttachmentCount != 1 ||
		!reflect.DeepEqual(report.AttachmentNames, []string{"SECRET_ATTACHMENT_NAME_SENTINEL.txt"}) {
		t.Fatalf("attachments = %d %v", report.AttachmentCount, report.AttachmentNames)
	}
	if !report.HasJavaScript || report.JavaScriptCount == 0 || !report.HasOpenAction || !report.HasAdditionalActions {
		t.Fatalf("action summary = js:%v count:%d open:%v aa:%v",
			report.HasJavaScript, report.JavaScriptCount, report.HasOpenAction, report.HasAdditionalActions)
	}
	for i := 1; i < len(report.JavaScriptLocations); i++ {
		if report.JavaScriptLocations[i-1] >= report.JavaScriptLocations[i] {
			t.Fatalf("JavaScriptLocations not sorted: %v", report.JavaScriptLocations)
		}
	}
	locations := strings.Join(report.JavaScriptLocations, "\n")
	for _, want := range []string{
		"catalog/OpenAction",
		"catalog/AA",
		"catalog/Names/JavaScript",
		"page 1/AA",
		"page 1/annotation 1/A",
		"page 1/annotation 1/AA",
		"acroform/field:SECRET_FORM_NAME_SENTINEL/A",
		"acroform/field:SECRET_FORM_NAME_SENTINEL/AA",
	} {
		if !strings.Contains(locations, want) {
			t.Fatalf("JavaScriptLocations missing %q: %v", want, report.JavaScriptLocations)
		}
	}
	if report.FormFieldCount != 1 {
		t.Fatalf("FormFieldCount = %d", report.FormFieldCount)
	}
	if !report.HasOutputIntents || len(report.OutputIntents) != 1 || report.OutputIntents[0].Subtype != "GTS_PDFA1" ||
		report.OutputIntents[0].OutputConditionIdentifier != "sRGB" {
		t.Fatalf("OutputIntents = %+v", report.OutputIntents)
	}
	if !report.HasStructTreeRoot || !report.Tagged || report.Language != "en-US" || report.BookmarkCount != 1 {
		t.Fatalf("structure summary = %+v", report)
	}
	if !report.HasPageLabels || len(report.PageLabels) != 2 {
		t.Fatalf("PageLabels = %v %+v", report.HasPageLabels, report.PageLabels)
	}
	if !reflect.DeepEqual(report.ThumbnailPages, []int{1}) {
		t.Fatalf("ThumbnailPages = %v", report.ThumbnailPages)
	}
	wantFlags := []RiskFlag{
		RiskFlagAdditionalActions,
		RiskFlagAnnotations,
		RiskFlagAttachments,
		RiskFlagFormFields,
		RiskFlagInfoMetadata,
		RiskFlagJavaScript,
		RiskFlagOpenAction,
		RiskFlagThumbnails,
		RiskFlagXMPMetadata,
	}
	sort.Slice(wantFlags, func(i, j int) bool { return wantFlags[i] < wantFlags[j] })
	if !reflect.DeepEqual(report.RiskFlags, wantFlags) {
		t.Fatalf("RiskFlags = %v, want %v", report.RiskFlags, wantFlags)
	}
	second, err := doc.Inspect()
	if err != nil {
		t.Fatalf("second Inspect: %v", err)
	}
	if !reflect.DeepEqual(report, second) {
		t.Fatal("Inspect results are not deterministic")
	}
}

func TestInspectMalformedStructures(t *testing.T) {
	doc := openTestDoc(t, 1)
	doc.catalog["Metadata"] = pdfcore.Int(3)
	doc.catalog["PageLabels"] = pdfcore.Int(4)
	doc.Pages()[0].Dict["Annots"] = pdfcore.Int(5)
	doc.file.SetObject(doc.Pages()[0].Ref.Num, doc.Pages()[0].Dict)
	doc.file.Trailer()["Info"] = pdfcore.Int(6)
	report, err := doc.Inspect()
	if err != nil {
		t.Fatalf("Inspect returned error for malformed structures: %v", err)
	}
	if len(report.XMP.Warnings) == 0 || report.XMP.Warnings[0].Code != XMPWarningDecode {
		t.Fatalf("XMP warnings = %+v", report.XMP.Warnings)
	}
	if len(report.Warnings) == 0 {
		t.Fatal("expected inspection warnings")
	}
}

func TestScrubMetadataRemovesRawBytes(t *testing.T) {
	data := makeRichPDF(t)
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	contentBefore1, err := doc.PageContent(1)
	if err != nil {
		t.Fatalf("PageContent 1: %v", err)
	}
	contentBefore2, err := doc.PageContent(2)
	if err != nil {
		t.Fatalf("PageContent 2: %v", err)
	}
	labelsBefore, err := doc.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels before: %v", err)
	}
	report, err := doc.ScrubMetadata(ScrubOptions{})
	if err != nil {
		t.Fatalf("ScrubMetadata: %v", err)
	}
	if report.RemovedInfoEntries == 0 || len(report.RemovedInfoKeys) == 0 {
		t.Fatalf("report info = %+v", report)
	}
	if sort.StringsAreSorted(report.RemovedInfoKeys) == false {
		t.Fatalf("RemovedInfoKeys not sorted: %v", report.RemovedInfoKeys)
	}
	if !report.RemovedXMP || !report.RemovedOpenAction || report.RemovedJavaScript == 0 ||
		report.RemovedAdditionalActions == 0 {
		t.Fatalf("report actions = %+v", report)
	}
	if report.RemovedAnnotations < 3 {
		t.Fatalf("RemovedAnnotations = %d", report.RemovedAnnotations)
	}
	if report.RemovedAttachments != 1 || !reflect.DeepEqual(report.RemovedAttachmentNames, []string{"SECRET_ATTACHMENT_NAME_SENTINEL.txt"}) {
		t.Fatalf("report attachments = %+v", report)
	}
	if report.RemovedFormFields != 1 || report.RemovedThumbnails != 1 {
		t.Fatalf("report forms/thumbs = %+v", report)
	}
	if doc.PageCount() != 2 {
		t.Fatalf("PageCount = %d", doc.PageCount())
	}
	contentAfter1, _ := doc.PageContent(1)
	contentAfter2, _ := doc.PageContent(2)
	if !bytes.Equal(contentBefore1, contentAfter1) || !bytes.Equal(contentBefore2, contentAfter2) {
		t.Fatal("page content changed during scrub")
	}
	labelsAfter, err := doc.PageLabels()
	if err != nil || !reflect.DeepEqual(labelsAfter, labelsBefore) {
		t.Fatalf("PageLabels changed: %#v, %v", labelsAfter, err)
	}
	if count := countStructOBJR(t, doc); count != 0 {
		t.Fatalf("struct tree still has %d OBJR entries", count)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate after scrub: %v", err)
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes after scrub: %v", err)
	}
	for _, sentinel := range richSentinels {
		if bytes.Contains(out, []byte(sentinel)) {
			t.Fatalf("raw output still contains sentinel %q", sentinel)
		}
	}
	reopened, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen scrubbed: %v", err)
	}
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate scrubbed: %v", err)
	}
	if reopened.PageCount() != 2 {
		t.Fatalf("reopened PageCount = %d", reopened.PageCount())
	}
	p1, _ := reopened.PageContent(1)
	p2, _ := reopened.PageContent(2)
	if !bytes.Equal(p1, contentBefore1) || !bytes.Equal(p2, contentBefore2) {
		t.Fatal("page content differs after reopen")
	}
	meta, err := reopened.Metadata()
	if err != nil || meta != (Metadata{}) {
		t.Fatalf("Metadata after scrub = %+v, %v", meta, err)
	}
	props, err := reopened.Properties()
	if err != nil || len(props) != 0 {
		t.Fatalf("Properties after scrub = %v, %v", props, err)
	}
	if xmp, err := reopened.XMP(); err != nil || xmp != nil {
		t.Fatalf("XMP after scrub = %v, %v", xmp, err)
	}
	if attachments, err := reopened.Attachments(); err != nil || len(attachments) != 0 {
		t.Fatalf("Attachments after scrub = %v, %v", attachments, err)
	}
	if fields, err := reopened.FormFields(); err != nil || len(fields) != 0 {
		t.Fatalf("FormFields after scrub = %v, %v", fields, err)
	}
	if infos, err := reopened.Annotations(0); err != nil || len(infos) != 0 {
		t.Fatalf("Annotations after scrub = %v, %v", infos, err)
	}
	if reopened.AnnotationCount() != 0 {
		t.Fatalf("AnnotationCount = %d", reopened.AnnotationCount())
	}
	labels, err := reopened.PageLabels()
	if err != nil || !reflect.DeepEqual(labels, labelsBefore) {
		t.Fatalf("labels after reopen = %#v, %v", labels, err)
	}
	inspected, err := reopened.Inspect()
	if err != nil {
		t.Fatalf("Inspect scrubbed: %v", err)
	}
	if len(inspected.Info) != 0 || inspected.HasXMP || inspected.AttachmentCount != 0 ||
		inspected.AnnotationCount != 0 || inspected.FormFieldCount != 0 ||
		inspected.HasJavaScript || inspected.HasOpenAction || inspected.HasAdditionalActions ||
		len(inspected.ThumbnailPages) != 0 {
		t.Fatalf("scrubbed inspect = %+v", inspected)
	}
	if len(inspected.RiskFlags) != 0 {
		t.Fatalf("scrubbed RiskFlags = %v", inspected.RiskFlags)
	}
	if !inspected.HasStructTreeRoot || inspected.BookmarkCount != 1 {
		t.Fatalf("scrubbed structure = %+v", inspected)
	}
	// Names/Dests survives even though JavaScript and EmbeddedFiles were removed.
	names := catalogNamesForTest(t, reopened)
	if _, ok := names["Dests"]; !ok {
		t.Fatal("Names/Dests was removed")
	}
	if _, ok := names["JavaScript"]; ok {
		t.Fatal("Names/JavaScript remains")
	}
	if _, ok := names["EmbeddedFiles"]; ok {
		t.Fatal("Names/EmbeddedFiles remains")
	}

	// Idempotent second scrub produces the same sanitized bytes.
	second, err := reopened.ScrubMetadata(ScrubOptions{})
	if err != nil {
		t.Fatalf("second scrub: %v", err)
	}
	if second.RemovedInfoEntries != 0 || second.RemovedXMP || second.RemovedAnnotations != 0 ||
		second.RemovedAttachments != 0 || second.RemovedFormFields != 0 ||
		second.RemovedThumbnails != 0 || second.RemovedJavaScript != 0 {
		t.Fatalf("second scrub report = %+v", second)
	}
	out2, err := reopened.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("second bytes: %v", err)
	}
	if !bytes.Equal(out, out2) {
		t.Fatal("second scrub changed serialized output")
	}
}

func TestScrubMetadataKeepOptions(t *testing.T) {
	data := makeRichPDF(t)
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	contentBefore, _ := doc.PageContent(1)
	report, err := doc.ScrubMetadata(ScrubOptions{KeepAnnotations: true, KeepAttachments: true})
	if err != nil {
		t.Fatalf("ScrubMetadata keep: %v", err)
	}
	if report.RemovedAttachments != 0 || report.RemovedFormFields != 1 {
		t.Fatalf("keep report = %+v", report)
	}
	if report.RemovedAnnotations == 0 {
		t.Fatal("widget annotations should still be removed with form fields")
	}
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	// Kept content remains in raw bytes.
	for _, kept := range []string{
		"SECRET_ATTACHMENT_CONTENT_SENTINEL",
		"SECRET_ATTACHMENT_NAME_SENTINEL",
		"SECRET_ANNOTATION_SENTINEL",
		"SECRET_SQUARE_ANNOT_SENTINEL",
	} {
		if !bytes.Contains(out, []byte(kept)) {
			t.Fatalf("kept sentinel %q missing from output", kept)
		}
	}
	// Everything scrubbed regardless of keep options is gone.
	for _, removed := range []string{
		"SECRET_TITLE_SENTINEL",
		"SECRET_XMP_TITLE_SENTINEL",
		"SECRET_OPENACTION_JS_SENTINEL",
		"SECRET_CATALOG_AA_JS_SENTINEL",
		"SECRET_NAMES_JS_SENTINEL",
		"SECRET_PAGE_AA_JS_SENTINEL",
		"SECRET_ANNOT_JS_SENTINEL",
		"SECRET_ANNOT_AA_JS_SENTINEL",
		"SECRET_FIELD_A_JS_SENTINEL",
		"SECRET_FIELD_AA_JS_SENTINEL",
		"SECRET_FORM_NAME_SENTINEL",
		"SECRET_FORM_VALUE_SENTINEL",
		"SECRET_THUMB_SENTINEL",
	} {
		if bytes.Contains(out, []byte(removed)) {
			t.Fatalf("removed sentinel %q remains in output", removed)
		}
	}
	reopened, err := Open(out, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	attachments, err := reopened.Attachments()
	if err != nil || len(attachments) != 1 ||
		string(attachments[0].Data) != "SECRET_ATTACHMENT_CONTENT_SENTINEL" {
		t.Fatalf("kept attachments = %+v, %v", attachments, err)
	}
	fields, err := reopened.FormFields()
	if err != nil || len(fields) != 0 {
		t.Fatalf("form fields after keep scrub = %+v, %v", fields, err)
	}
	infos, err := reopened.Annotations(0)
	if err != nil {
		t.Fatalf("Annotations: %v", err)
	}
	if len(infos) != 2 {
		t.Fatalf("kept annotations = %+v, want 2 non-widget", infos)
	}
	for _, info := range infos {
		if info.Type == "Widget" {
			t.Fatalf("widget annotation survived: %+v", info)
		}
	}
	// Retained annotations must have no JavaScript actions or AA entries.
	for _, item := range annotationObjects(t, reopened) {
		if _, ok := item.Get("AA"); ok {
			t.Fatal("annotation AA survived")
		}
		if aObj, ok := item.Get("A"); ok && reopened.countJSActions(aObj, 0, nil) > 0 {
			t.Fatal("annotation JavaScript survived")
		}
	}
	contentAfter, _ := reopened.PageContent(1)
	if !bytes.Equal(contentBefore, contentAfter) {
		t.Fatal("page content changed with keep options")
	}
	inspected, err := reopened.Inspect()
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if inspected.HasJavaScript || inspected.HasOpenAction || inspected.HasAdditionalActions {
		t.Fatalf("actions remain after keep scrub: %+v", inspected)
	}
	if inspected.FormFieldCount != 0 || inspected.AttachmentCount != 1 || inspected.AnnotationCount != 2 {
		t.Fatalf("keep inspect = %+v", inspected)
	}
	names := catalogNamesForTest(t, reopened)
	if _, ok := names["EmbeddedFiles"]; !ok {
		t.Fatal("EmbeddedFiles not kept")
	}
	if _, ok := names["JavaScript"]; ok {
		t.Fatal("JavaScript name tree remains")
	}
	if _, ok := names["Dests"]; !ok {
		t.Fatal("Dests was removed")
	}
}

func TestScrubMetadataEncrypted(t *testing.T) {
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	gen.SetTitle("SECRET_TITLE_SENTINEL")
	gen.SetAuthor("SECRET_AUTHOR_SENTINEL")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	if err := gen.AddPage(); err != nil {
		t.Fatalf("AddPage: %v", err)
	}
	gen.Text(50, 100, "KEEP_PAGE_CONTENT_SENTINEL")
	if err := gen.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationText, X: 40, Y: 140, Width: 20, Height: 20,
		Contents: "SECRET_ANNOTATION_SENTINEL",
	}); err != nil {
		t.Fatalf("AddAnnotation: %v", err)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name: "SECRET_ATTACHMENT_NAME_SENTINEL.txt",
		Data: []byte("SECRET_ATTACHMENT_CONTENT_SENTINEL"),
	}); err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}
	base, err := gen.Bytes()
	if err != nil {
		t.Fatalf("gen.Bytes: %v", err)
	}
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := doc.SetXMP([]byte(richXMP)); err != nil {
		t.Fatalf("SetXMP: %v", err)
	}
	if err := doc.Encrypt(EncryptionOptions{
		UserPassword:  "reader",
		OwnerPassword: "owner",
		Algorithm:     "aes-128",
	}); err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	encrypted, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("encrypted bytes: %v", err)
	}
	if _, err := Open(encrypted, OpenOptions{}); err == nil {
		t.Fatal("expected password requirement")
	}
	opened, err := Open(encrypted, OpenOptions{Password: "reader"})
	if err != nil {
		t.Fatalf("Open encrypted: %v", err)
	}
	if !opened.Encrypted() {
		t.Fatal("opened document reports unencrypted")
	}
	contentBefore, _ := opened.PageContent(1)
	report, err := opened.ScrubMetadata(ScrubOptions{})
	if err != nil {
		t.Fatalf("scrub encrypted: %v", err)
	}
	if !report.RemovedXMP || report.RemovedInfoEntries == 0 || report.RemovedAttachments != 1 ||
		report.RemovedAnnotations == 0 {
		t.Fatalf("encrypted scrub report = %+v", report)
	}
	// Preserve encryption by default.
	stillEncrypted, err := opened.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("encrypted save: %v", err)
	}
	if _, err := Open(stillEncrypted, OpenOptions{}); err == nil {
		t.Fatal("scrubbed output lost encryption")
	}
	reopened, err := Open(stillEncrypted, OpenOptions{Password: "reader"})
	if err != nil {
		t.Fatalf("reopen encrypted scrubbed: %v", err)
	}
	contentAfter, _ := reopened.PageContent(1)
	if !bytes.Equal(contentBefore, contentAfter) {
		t.Fatal("page content changed in encrypted scrub")
	}
	inspected, err := reopened.Inspect()
	if err != nil {
		t.Fatalf("Inspect encrypted scrubbed: %v", err)
	}
	if len(inspected.Info) != 0 || inspected.HasXMP || inspected.AnnotationCount != 0 ||
		inspected.AttachmentCount != 0 {
		t.Fatalf("encrypted scrubbed inspect = %+v", inspected)
	}
	if err := reopened.Decrypt(); err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	plain, err := reopened.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("plain bytes: %v", err)
	}
	for _, sentinel := range []string{
		"SECRET_TITLE_SENTINEL",
		"SECRET_AUTHOR_SENTINEL",
		"SECRET_XMP_TITLE_SENTINEL",
		"SECRET_ANNOTATION_SENTINEL",
		"SECRET_ATTACHMENT_CONTENT_SENTINEL",
		"SECRET_ATTACHMENT_NAME_SENTINEL",
	} {
		if bytes.Contains(plain, []byte(sentinel)) {
			t.Fatalf("decrypted output still contains %q", sentinel)
		}
	}
	plainDoc, err := Open(plain, OpenOptions{})
	if err != nil || plainDoc.Encrypted() {
		t.Fatalf("open decrypted output = %v, encrypted=%v", err, plainDoc != nil && plainDoc.Encrypted())
	}
}

func countStructOBJR(t testing.TB, doc *Document) int {
	t.Helper()
	rootObj, ok := doc.Catalog().Get("StructTreeRoot")
	if !ok {
		return 0
	}
	visited := make(map[int]bool)
	count := 0
	var walk func(obj pdfcore.Object, depth int)
	walk = func(obj pdfcore.Object, depth int) {
		if depth > 64 {
			return
		}
		if ref, ok := obj.(pdfcore.Ref); ok {
			if visited[ref.Num] {
				return
			}
			visited[ref.Num] = true
		}
		resolved, err := doc.file.Resolve(obj)
		if err != nil {
			return
		}
		switch value := resolved.(type) {
		case pdfcore.Array:
			for _, item := range value {
				walk(item, depth+1)
			}
		case pdfcore.Dict:
			if typ, _ := value.NameValue("Type"); typ == "OBJR" {
				count++
			}
			if kid, ok := value.Get("K"); ok {
				walk(kid, depth+1)
			}
		}
	}
	walk(rootObj, 0)
	return count
}

func catalogNamesForTest(t testing.TB, doc *Document) pdfcore.Dict {
	t.Helper()
	obj, ok := doc.Catalog().Get("Names")
	if !ok {
		return pdfcore.Dict{}
	}
	resolved, err := doc.file.Resolve(obj)
	if err != nil {
		t.Fatalf("resolve Names: %v", err)
	}
	names, ok := resolved.(pdfcore.Dict)
	if !ok {
		t.Fatalf("Names is %T", resolved)
	}
	return names
}

func annotationObjects(t testing.TB, doc *Document) []pdfcore.Dict {
	t.Helper()
	var out []pdfcore.Dict
	for _, page := range doc.Pages() {
		obj, ok := page.Dict.Get("Annots")
		if !ok {
			continue
		}
		resolved, err := doc.file.Resolve(obj)
		if err != nil {
			t.Fatalf("resolve Annots: %v", err)
		}
		arr, ok := resolved.(pdfcore.Array)
		if !ok {
			continue
		}
		for _, item := range arr {
			resolvedItem, err := doc.file.Resolve(item)
			if err != nil {
				t.Fatalf("resolve annotation: %v", err)
			}
			if dict, ok := resolvedItem.(pdfcore.Dict); ok {
				out = append(out, dict)
			}
		}
	}
	return out
}

func TestInspectScrubErrors(t *testing.T) {
	var nilDoc *Document
	if _, err := nilDoc.Inspect(); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("nil Inspect err = %v", err)
	}
	if _, err := nilDoc.ScrubMetadata(ScrubOptions{}); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("nil scrub err = %v", err)
	}
	if _, err := nilDoc.XMPMetadata(); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("nil XMPMetadata err = %v", err)
	}
}

func BenchmarkInspect(b *testing.B) {
	data := makeRichPDF(b)
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := doc.Inspect(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkScrubMetadata(b *testing.B) {
	data := makeRichPDF(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		doc, err := Open(data, OpenOptions{})
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		if _, err := doc.ScrubMetadata(ScrubOptions{}); err != nil {
			b.Fatal(err)
		}
	}
}
