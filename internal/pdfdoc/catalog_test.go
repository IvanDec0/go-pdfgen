package pdfdoc

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

const catalogXMP = `<x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about="" xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title><rdf:Alt><rdf:li xml:lang="x-default">CATALOG_XMP_TITLE</rdf:li></rdf:Alt></dc:title></rdf:Description></rdf:RDF></x:xmpmeta>`

func makeCatalogFixture(t testing.TB) []byte {
	t.Helper()
	return makeCatalogFixtureNamed(t, "CAT", 5, true)
}

func makeSmallFixture(t testing.TB) []byte {
	t.Helper()
	return makeCatalogFixtureNamed(t, "SMALL", 2, false)
}

// makeCatalogFixtureNamed builds a deterministic generated PDF rich enough to
// exercise every supported catalog structure. When full is false a compact
// two-page document with the same field/attachment/outline/label patterns is
// built for merge collisions.
func makeCatalogFixtureNamed(t testing.TB, prefix string, pages int, full bool) []byte {
	t.Helper()
	return makeCatalogFixtureOrdered(t, prefix, pages, full)
}

func makeCatalogFixtureOrdered(t testing.TB, prefix string, pages int, full bool) []byte {
	t.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		t.Fatalf("pdfgen.New: %v", err)
	}
	gen.SetTitle(prefix + "_TITLE")
	gen.SetAuthor(prefix + "_AUTHOR")
	gen.SetLanguage("en-US")
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		t.Fatalf("SetFont: %v", err)
	}
	for i := 1; i <= pages; i++ {
		if err := gen.AddPage(); err != nil {
			t.Fatalf("AddPage %d: %v", i, err)
		}
		gen.Text(40, 60, fmt.Sprintf("%s_PAGE%d_TEXT", prefix, i))
		if i == 1 {
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "fullName", Type: pdfgen.FormFieldText,
				X: 40, Y: 100, Width: 120, Height: 20, Value: prefix + "_FULLNAME",
			}); err != nil {
				t.Fatalf("AddFormField fullName: %v", err)
			}
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "choice", Type: pdfgen.FormFieldRadio,
				X: 40, Y: 130, Width: 10, Height: 10, Option: "A", Checked: true,
			}); err != nil {
				t.Fatalf("AddFormField radio A: %v", err)
			}
		}
		if i == 2 {
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "agree", Type: pdfgen.FormFieldCheckbox,
				X: 40, Y: 100, Width: 12, Height: 12, Checked: true,
			}); err != nil {
				t.Fatalf("AddFormField agree: %v", err)
			}
		}
		if i == 3 && full {
			if err := gen.AddFormField(pdfgen.FormField{
				Name: "choice", Type: pdfgen.FormFieldRadio,
				X: 40, Y: 130, Width: 10, Height: 10, Option: "B",
			}); err != nil {
				t.Fatalf("AddFormField radio B: %v", err)
			}
		}
	}
	gen.AddBookmark(0, "Chapter 1", 1, 0)
	if full {
		gen.AddBookmark(1, "Section 1.1", 2, 10)
		gen.AddBookmark(0, "Chapter 2", 3, 0)
		gen.AddBookmark(1, "Section 2.1", 3, 20)
		gen.AddBookmark(0, "Chapter 4", 4, 0)
		gen.AddBookmark(1, "Section 4.1", 3, 30)
		gen.AddBookmark(0, "Appendix", 5, 40)
	} else {
		gen.AddBookmark(0, "Second", 2, 10)
	}
	if err := gen.AddAttachment(pdfgen.Attachment{
		Name:        prefix + "_attachment.txt",
		Description: prefix + "_ATTACHMENT_DESC",
		MIMEType:    "text/plain",
		Data:        []byte(prefix + "_ATTACHMENT_DATA"),
	}); err != nil {
		t.Fatalf("AddAttachment: %v", err)
	}
	base, err := gen.Bytes()
	if err != nil {
		t.Fatalf("gen.Bytes: %v", err)
	}
	return enrichCatalogFixture(t, base, prefix, full)
}

func enrichCatalogFixture(t testing.TB, base []byte, prefix string, full bool) []byte {
	t.Helper()
	doc, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatalf("Open base: %v", err)
	}
	pages := doc.Pages()
	// Replace bookmarks with explicit open/closed states.
	if full {
		bookmarks := []Bookmark{
			{Title: "Chapter 1", Page: 1, Open: true, Children: []Bookmark{{Title: "Section 1.1", Page: 2, Open: true}}},
			{Title: "Chapter 2", Page: 3, Open: false, Children: []Bookmark{{Title: "Section 2.1", Page: 3, Open: true}}},
			{Title: "Chapter 4", Page: 4, Open: true, Children: []Bookmark{{Title: "Section 4.1", Page: 3, Open: true}}},
			{Title: "Appendix", Page: 5, Open: true},
		}
		if err := doc.SetBookmarks(bookmarks); err != nil {
			t.Fatalf("SetBookmarks: %v", err)
		}
	} else {
		bookmarks := []Bookmark{
			{Title: "First", Page: 1, Open: true},
			{Title: "Second", Page: 2, Open: true},
		}
		if err := doc.SetBookmarks(bookmarks); err != nil {
			t.Fatalf("SetBookmarks small: %v", err)
		}
	}

	// Named destination trees.
	destsNames := pdfcore.Array{}
	addDest := func(name string, dest pdfcore.Object) {
		destsNames = append(destsNames, pdfcore.EncodeTextString(name), dest)
	}
	if full {
		addDest("chapter2", pdfcore.Array{pages[2].Ref, pdfcore.Name("XYZ"), pdfcore.Int(0), pdfcore.Real(700), pdfcore.Null{}})
		addDest("chapter1", pdfcore.Array{pages[0].Ref, pdfcore.Name("Fit")})
		addDest("shared", pdfcore.Array{pages[0].Ref, pdfcore.Name("Fit")})
		addDest("appendix", pdfcore.Array{pages[4].Ref, pdfcore.Name("Fit")})
		addDest("oldname", pdfcore.Array{pages[3].Ref, pdfcore.Name("Fit")})
	} else {
		addDest("shared", pdfcore.Array{pages[1].Ref, pdfcore.Name("Fit")})
		addDest("second", pdfcore.Array{pages[0].Ref, pdfcore.Name("Fit")})
	}
	destsTreeRef := doc.file.AddObject(pdfcore.Dict{"Names": destsNames})
	setTestCatalogName(doc, "Dests", destsTreeRef)

	// Catalog /Dests legacy dictionary.
	if full {
		doc.catalog["Dests"] = pdfcore.Dict{
			"legacy": pdfcore.Array{pages[1].Ref, pdfcore.Name("Fit")},
		}
	} else {
		doc.catalog["Dests"] = pdfcore.Dict{
			"shared": pdfcore.Array{pages[1].Ref, pdfcore.Name("Fit")},
		}
	}

	// JavaScript and custom name trees.
	jsName := "script"
	jsTreeRef := doc.file.AddObject(pdfcore.Dict{
		"Names": pdfcore.Array{
			pdfcore.EncodeTextString(jsName),
			pdfcore.Dict{
				"S":  pdfcore.Name("JavaScript"),
				"JS": pdfcore.EncodeTextString(prefix + "_JS_SENTINEL"),
			},
		},
	})
	setTestCatalogName(doc, "JavaScript", jsTreeRef)
	customTreeRef := doc.file.AddObject(pdfcore.Dict{
		"Names": pdfcore.Array{
			pdfcore.EncodeTextString("key1"),
			pdfcore.EncodeTextString(prefix + "_CUSTOM_NAME_VALUE"),
		},
	})
	setTestCatalogName(doc, "Custom", customTreeRef)

	// Named destination references and outline styles.
	if full {
		if ref, item := findOutlineItem(t, doc, "Chapter 2"); ref.Num > 0 {
			item["Dest"] = pdfcore.Name("chapter2")
			item["C"] = pdfcore.Array{pdfcore.Real(1), pdfcore.Real(0), pdfcore.Real(0)}
			item["F"] = pdfcore.Int(2)
			doc.file.SetObject(ref.Num, item)
		}
		if ref, item := findOutlineItem(t, doc, "Appendix"); ref.Num > 0 {
			item["Dest"] = pdfcore.Name("appendix")
			doc.file.SetObject(ref.Num, item)
		}
	} else {
		if ref, item := findOutlineItem(t, doc, "Second"); ref.Num > 0 {
			item["Dest"] = pdfcore.Name("shared")
			doc.file.SetObject(ref.Num, item)
		}
		if ref, item := findOutlineItem(t, doc, "First"); ref.Num > 0 {
			item["Dest"] = pdfcore.Name("shared")
			doc.file.SetObject(ref.Num, item)
		}
	}
	// Make "First" point to page 1 via explicit dest for small fixture.
	if !full {
		if ref, item := findOutlineItem(t, doc, "First"); ref.Num > 0 {
			item["Dest"] = pdfcore.Array{pages[0].Ref, pdfcore.Name("Fit")}
			doc.file.SetObject(ref.Num, item)
		}
	}

	// Page labels.
	labels := []PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: prefix + "-front-", StartNumber: 1},
		{StartPage: 1, Style: PageLabelStyleAlphaUpper, Prefix: prefix + "-alpha-", StartNumber: 1},
	}
	if full {
		labels = []PageLabelRange{
			{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: prefix + "-front-", StartNumber: 1},
			{StartPage: 2, Style: PageLabelStyleDecimal, Prefix: prefix + "-p-", StartNumber: 5},
			{StartPage: 4, Prefix: prefix + "-App-", StartNumber: 1},
		}
	}
	if err := doc.SetPageLabels(labels); err != nil {
		t.Fatalf("SetPageLabels: %v", err)
	}
	if err := doc.SetXMP([]byte(catalogXMP)); err != nil {
		t.Fatalf("SetXMP: %v", err)
	}

	// OutputIntents with a stream destination profile.
	profileRef := doc.file.AddObject(&pdfcore.Stream{Dict: pdfcore.Dict{"N": pdfcore.Int(3)}, Data: []byte(prefix + "_PROFILE_BYTES")})
	doc.catalog["OutputIntents"] = pdfcore.Array{
		pdfcore.Dict{
			"Type":                      pdfcore.Name("OutputIntent"),
			"S":                         pdfcore.Name("GTS_PDFA1"),
			"OutputConditionIdentifier": pdfcore.EncodeTextString(prefix + "_sRGB"),
			"Info":                      pdfcore.EncodeTextString(prefix + "_sRGB profile"),
			"RegistryName":              pdfcore.EncodeTextString("http://www.color.org"),
			"DestOutputProfile":         profileRef,
		},
	}

	// Structure tree with figures pointing at pages.
	fig1Ref := doc.file.AddObject(pdfcore.Dict{
		"Type": pdfcore.Name("StructElem"),
		"S":    pdfcore.Name("Figure"),
		"Pg":   pages[1].Ref,
		"Alt":  pdfcore.EncodeTextString(prefix + "_FIG_ALT_1"),
		"K":    pdfcore.Array{pdfcore.Int(1)},
	})
	structKids := pdfcore.Array{fig1Ref}
	if full {
		fig3Ref := doc.file.AddObject(pdfcore.Dict{
			"Type": pdfcore.Name("StructElem"),
			"S":    pdfcore.Name("Figure"),
			"Pg":   pages[2].Ref,
			"Alt":  pdfcore.EncodeTextString(prefix + "_FIG_ALT_3"),
			"K":    pdfcore.Array{pdfcore.Int(3)},
		})
		structKids = append(structKids, fig3Ref)
	}
	rootRef := doc.file.AddObject(pdfcore.Dict{
		"Type": pdfcore.Name("StructTreeRoot"),
		"K":    structKids,
	})
	doc.catalog["StructTreeRoot"] = rootRef
	doc.catalog["MarkInfo"] = pdfcore.Dict{"Marked": pdfcore.Bool(true)}

	// Link annotation on page 1 pointing to page 3 (or page 2 for the small
	// fixture).
	linkTarget := pages[1].Ref
	if full {
		linkTarget = pages[2].Ref
	}
	linkRef := doc.file.AddObject(pdfcore.Dict{
		"Type":    pdfcore.Name("Annot"),
		"Subtype": pdfcore.Name("Link"),
		"Rect":    pdfcore.Array{pdfcore.Int(10), pdfcore.Int(10), pdfcore.Int(70), pdfcore.Int(30)},
		"Border":  pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(0)},
		"Dest":    pdfcore.Array{linkTarget, pdfcore.Name("Fit")},
	})
	addPageAnnotation(t, doc, pages[0], linkRef)

	// Document-level OpenAction and additional actions.
	doc.catalog["OpenAction"] = pdfcore.Dict{
		"S": pdfcore.Name("GoTo"),
		"D": pdfcore.Name("chapter2"),
	}
	if !full {
		doc.catalog["OpenAction"] = pdfcore.Dict{
			"S": pdfcore.Name("GoTo"),
			"D": pdfcore.Name("shared"),
		}
	}
	doc.catalog["AA"] = pdfcore.Dict{
		"WC": pdfcore.Dict{
			"S":  pdfcore.Name("JavaScript"),
			"JS": pdfcore.EncodeTextString(prefix + "_DOC_AA_SENTINEL"),
		},
	}
	doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
	out, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("fixture Bytes: %v", err)
	}
	return out
}

func setTestCatalogName(doc *Document, key string, value pdfcore.Object) {
	var namesDict pdfcore.Dict
	var namesRef pdfcore.Ref
	hasRef := false
	if obj, ok := doc.catalog.Get("Names"); ok {
		if resolved, err := doc.file.Resolve(obj); err == nil {
			if dict, ok := resolved.(pdfcore.Dict); ok {
				namesDict = dict
				if ref, ok := obj.(pdfcore.Ref); ok {
					namesRef = ref
					hasRef = true
				}
			}
		}
	}
	if namesDict == nil {
		namesDict = make(pdfcore.Dict)
	}
	namesDict[key] = value
	if hasRef {
		doc.file.SetObject(namesRef.Num, namesDict)
	} else {
		ref := doc.file.AddObject(namesDict)
		doc.catalog["Names"] = ref
	}
	doc.file.SetObject(doc.catalogRef.Num, doc.catalog)
}

func addPageAnnotation(t testing.TB, doc *Document, page *Page, annot pdfcore.Object) {
	t.Helper()
	var arr pdfcore.Array
	if obj, ok := page.Dict.Get("Annots"); ok {
		if resolved, err := doc.file.Resolve(obj); err == nil {
			if existing, ok := resolved.(pdfcore.Array); ok {
				arr = append(arr, existing...)
			}
		}
	}
	arr = append(arr, annot)
	page.Dict["Annots"] = arr
	doc.file.SetObject(page.Ref.Num, page.Dict)
}

func findOutlineItem(t testing.TB, doc *Document, title string) (pdfcore.Ref, pdfcore.Dict) {
	t.Helper()
	nodes, err := doc.readOutlineNodes()
	if err != nil {
		t.Fatalf("readOutlineNodes: %v", err)
	}
	var find func(nodes []*outlineNode) (pdfcore.Ref, pdfcore.Dict, bool)
	find = func(nodes []*outlineNode) (pdfcore.Ref, pdfcore.Dict, bool) {
		for _, node := range nodes {
			if value, _ := node.dict.TextValue("Title"); value == title {
				return node.ref, node.dict, true
			}
			if ref, item, ok := find(node.children); ok {
				return ref, item, true
			}
		}
		return pdfcore.Ref{}, nil, false
	}
	ref, item, ok := find(nodes)
	if !ok {
		t.Fatalf("outline item %q not found", title)
	}
	return ref, item
}

func openCatalogFixture(t testing.TB) *Document {
	t.Helper()
	data := makeCatalogFixture(t)
	doc, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("Open fixture: %v", err)
	}
	return doc
}

func reopenDoc(t testing.TB, doc *Document) *Document {
	t.Helper()
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("Bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	return reopened
}

func containsOperationWarning(report OperationReport, code OperationWarningCode) bool {
	for _, warning := range report.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

func hasString(list []string, target string) bool {
	for _, value := range list {
		if value == target {
			return true
		}
	}
	return false
}

func flattenBookmarks(t testing.TB, doc *Document) []Bookmark {
	t.Helper()
	tree, err := doc.Bookmarks()
	if err != nil {
		t.Fatalf("Bookmarks: %v", err)
	}
	var out []Bookmark
	var walk func(items []Bookmark)
	walk = func(items []Bookmark) {
		for _, item := range items {
			children := item.Children
			item.Children = nil
			out = append(out, item)
			walk(children)
		}
	}
	walk(tree)
	return out
}

func bookmarkPages(t testing.TB, doc *Document) map[string]int {
	t.Helper()
	out := make(map[string]int)
	for _, item := range flattenBookmarks(t, doc) {
		out[item.Title] = item.Page
	}
	return out
}

func TestExtractPagesPreservesAndRemapsCatalog(t *testing.T) {
	src := openCatalogFixture(t)
	out, report, err := src.ExtractPagesWithReport([]int{3, 1})
	if err != nil {
		t.Fatalf("ExtractPagesWithReport: %v", err)
	}
	if out.PageCount() != 2 {
		t.Fatalf("page count = %d, want 2", out.PageCount())
	}
	reopened := reopenDoc(t, out)
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if _, err := reopened.Inspect(); err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	// Content order: page 3 then page 1.
	content1, err := reopened.PageContent(1)
	if err != nil || !bytes.Contains(content1, []byte("CAT_PAGE3_TEXT")) {
		t.Fatalf("page 1 content = %q, %v", content1, err)
	}
	content2, err := reopened.PageContent(2)
	if err != nil || !bytes.Contains(content2, []byte("CAT_PAGE1_TEXT")) {
		t.Fatalf("page 2 content = %q, %v", content2, err)
	}

	// Page labels must match the new page order.
	labels, err := reopened.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels: %v", err)
	}
	wantLabels := []PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
		{StartPage: 1, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 1},
	}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Fatalf("labels = %#v, want %#v", labels, wantLabels)
	}

	// Bookmarks: kept targets remapped, removed targets dropped and children
	// promoted; opening state and styles preserved.
	pagesByTitle := bookmarkPages(t, reopened)
	if pagesByTitle["Chapter 1"] != 2 {
		t.Fatalf("Chapter 1 page = %d, want 2", pagesByTitle["Chapter 1"])
	}
	if pagesByTitle["Chapter 2"] != 1 {
		t.Fatalf("Chapter 2 page = %d, want 1", pagesByTitle["Chapter 2"])
	}
	if _, ok := pagesByTitle["Section 1.1"]; ok {
		t.Fatal("Section 1.1 targeting removed page should be dropped")
	}
	if _, ok := pagesByTitle["Chapter 4"]; ok {
		t.Fatal("Chapter 4 targeting removed page should be dropped")
	}
	if pagesByTitle["Section 4.1"] != 1 {
		t.Fatalf("Section 4.1 promoted page = %d, want 1", pagesByTitle["Section 4.1"])
	}
	if _, ok := pagesByTitle["Appendix"]; ok {
		t.Fatal("Appendix targeting removed page should be dropped")
	}
	tree, err := reopened.Bookmarks()
	if err != nil {
		t.Fatalf("Bookmarks: %v", err)
	}
	var chapter2, chapter1 *Bookmark
	for i := range tree {
		switch tree[i].Title {
		case "Chapter 2":
			chapter2 = &tree[i]
		case "Chapter 1":
			chapter1 = &tree[i]
		}
	}
	if chapter2 == nil || len(chapter2.Children) != 1 || chapter2.Children[0].Title != "Section 2.1" || chapter2.Open {
		t.Fatalf("Chapter 2 tree = %+v", chapter2)
	}
	if chapter1 == nil || len(chapter1.Children) != 0 {
		t.Fatalf("Chapter 1 tree = %+v", chapter1)
	}
	_, item2 := findOutlineItem(t, reopened, "Chapter 2")
	if _, ok := item2["C"]; !ok {
		t.Fatal("outline color style lost")
	}
	if f, ok := item2.IntValue("F"); !ok || f != 2 {
		t.Fatalf("outline style F = %v ok=%v", f, ok)
	}
	if _, ok := item2.Get("Dest"); !ok {
		t.Fatal("outline named destination missing")
	}

	// Named destinations: chapter2 remapped to page 3 -> new page 1.
	if value, ok := reopened.lookupNamedDestinationValue("chapter2"); !ok {
		t.Fatal("named destination chapter2 missing")
	} else if page, pageBased := (&carryContext{src: reopened, dst: reopened, oldPageRefToNum: pageRefMapOf(reopened)}).destTargetPage(value, 0); !pageBased || page != 1 {
		t.Fatalf("chapter2 target = %d pageBased=%v, want 1", page, pageBased)
	}
	if _, ok := reopened.lookupNamedDestinationValue("appendix"); ok {
		t.Fatal("named destination appendix targeting removed page should be dropped")
	}
	if _, ok := reopened.lookupNamedDestinationValue("legacy"); ok {
		t.Fatal("legacy catalog Dests entry targeting removed page should be dropped")
	}
	// JavaScript and custom names trees survive.
	if !nameTreeContains(t, reopened, "JavaScript", "script", "CAT_JS_SENTINEL") {
		t.Fatal("JavaScript name tree not preserved")
	}
	if !nameTreeContains(t, reopened, "Custom", "key1", "CAT_CUSTOM_NAME_VALUE") {
		t.Fatal("custom name tree not preserved")
	}

	// Attachments survive with payloads.
	attachments, err := reopened.Attachments()
	if err != nil {
		t.Fatalf("Attachments: %v", err)
	}
	if len(attachments) != 1 || attachments[0].Name != "CAT_attachment.txt" ||
		attachments[0].Description != "CAT_ATTACHMENT_DESC" ||
		attachments[0].MIMEType != "text/plain" ||
		string(attachments[0].Data) != "CAT_ATTACHMENT_DATA" {
		t.Fatalf("attachments = %+v", attachments)
	}
	if report.Preserved == nil || !hasString(report.Preserved, "attachments") {
		t.Fatalf("report preserved = %v", report.Preserved)
	}

	// Forms: fullName on kept page 1 -> new page 2; agree on removed page 2
	// dropped; radio choice keeps both widgets on new pages 1 and 2.
	fields, err := reopened.FormFields()
	if err != nil {
		t.Fatalf("FormFields: %v", err)
	}
	byName := map[string]FormField{}
	for _, field := range fields {
		byName[field.Name] = field
	}
	if _, ok := byName["agree"]; ok {
		t.Fatal("agree field on removed page should be dropped")
	}
	fullName, ok := byName["fullName"]
	if !ok || fullName.Page != 2 || fullName.Value != "CAT_FULLNAME" || fullName.Type != FormFieldTypeText {
		t.Fatalf("fullName = %+v ok=%v", fullName, ok)
	}
	choice, ok := byName["choice"]
	if !ok || !reflect.DeepEqual(choice.Pages, []int{1, 2}) || choice.Value != "A" || choice.Type != FormFieldTypeRadio {
		t.Fatalf("choice = %+v ok=%v", choice, ok)
	}
	if err := reopened.FillForm(map[string]any{"fullName": "Updated"}); err != nil {
		t.Fatalf("FillForm on result: %v", err)
	}
	fields, _ = reopened.FormFields()
	for _, field := range fields {
		if field.Name == "fullName" && field.Value != "Updated" {
			t.Fatalf("filled value = %v", field.Value)
		}
	}

	// Output intents and XMP metadata.
	intents := reopened.OutputIntents()
	if len(intents) != 1 || intents[0].OutputConditionIdentifier != "CAT_sRGB" || !intents[0].HasDestProfile {
		t.Fatalf("output intents = %+v", intents)
	}
	if xmp, err := reopened.XMP(); err != nil || !bytes.Contains(xmp, []byte("CATALOG_XMP_TITLE")) {
		t.Fatalf("xmp = %q, %v", xmp, err)
	}

	// Structure tree is dropped on non-identity extraction with a warning.
	if reopened.HasStructTreeRoot() || reopened.Tagged() {
		t.Fatal("structure tree should be dropped on subset/reordered extraction")
	}
	if !containsOperationWarning(report, OperationWarningStructure) || !hasString(report.Dropped, "structure") {
		t.Fatalf("report = %+v", report)
	}
	if report.Operation != "extract-pages" || out.OperationReport().Operation != "extract-pages" {
		t.Fatalf("operation report = %+v / %+v", report, out.OperationReport())
	}

	// Link annotation on page 1 -> new page 2 should now target new page 1.
	destPage := findLinkDestPage(t, reopened, 2)
	if destPage != 1 {
		t.Fatalf("link annotation target page = %d, want 1", destPage)
	}

	// Deterministic bytes from the same operation on a fresh fixture.
	src2 := openCatalogFixture(t)
	out2, _, err := src2.ExtractPagesWithReport([]int{3, 1})
	if err != nil {
		t.Fatalf("second extract: %v", err)
	}
	b1, err := out.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes1: %v", err)
	}
	b2, err := out2.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("ExtractPages output is not deterministic")
	}
	assertReachableReferences(t, reopened)
}

func pageRefMapOf(doc *Document) map[int]int {
	out := make(map[int]int, len(doc.pages))
	for i, page := range doc.pages {
		out[page.Ref.Num] = i + 1
	}
	return out
}

func nameTreeContains(t testing.TB, doc *Document, treeName, key, needle string) bool {
	t.Helper()
	namesObj, ok := doc.catalog.Get("Names")
	if !ok {
		return false
	}
	resolved, err := doc.file.Resolve(namesObj)
	if err != nil {
		return false
	}
	names, ok := resolved.(pdfcore.Dict)
	if !ok {
		return false
	}
	obj, ok := names.Get(treeName)
	if !ok {
		return false
	}
	entries, err := doc.collectNameTree(obj)
	if err != nil {
		t.Fatalf("collectNameTree(%s): %v", treeName, err)
	}
	for _, entry := range entries {
		if entry.key != key {
			continue
		}
		resolvedValue, err := doc.file.Resolve(entry.value)
		if err != nil {
			return false
		}
		if dict, ok := resolvedValue.(pdfcore.Dict); ok {
			if js, ok := dict.TextValue("JS"); ok && js == needle {
				return true
			}
		}
		if value, ok := resolvedValue.(pdfcore.String); ok && pdfcore.DecodeTextString(value.Value) == needle {
			return true
		}
	}
	return false
}

func findLinkDestPage(t testing.TB, doc *Document, pageNumber int) int {
	t.Helper()
	page, err := doc.Page(pageNumber)
	if err != nil {
		t.Fatalf("Page %d: %v", pageNumber, err)
	}
	annotsObj, ok := page.Dict.Get("Annots")
	if !ok {
		t.Fatalf("page %d has no Annots", pageNumber)
	}
	resolved, err := doc.file.Resolve(annotsObj)
	if err != nil {
		t.Fatalf("resolve Annots: %v", err)
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok {
		t.Fatalf("Annots not array")
	}
	pageByRef := pageRefMapByNum(doc)
	for _, item := range arr {
		resolvedItem, err := doc.file.Resolve(item)
		if err != nil {
			continue
		}
		annot, ok := resolvedItem.(pdfcore.Dict)
		if !ok {
			continue
		}
		subtype, _ := annot.NameValue("Subtype")
		if subtype != "Link" {
			continue
		}
		destObj, ok := annot.Get("Dest")
		if !ok {
			continue
		}
		resolvedDest, err := doc.file.Resolve(destObj)
		if err != nil {
			continue
		}
		destArr, ok := resolvedDest.(pdfcore.Array)
		if !ok || len(destArr) == 0 {
			continue
		}
		if ref, ok := destArr[0].(pdfcore.Ref); ok {
			return pageByRef[ref.Num]
		}
		if n, ok := pdfcore.IsInteger(destArr[0]); ok {
			return int(n)
		}
	}
	t.Fatalf("no link annotation found on page %d", pageNumber)
	return 0
}

func pageRefMapByNum(doc *Document) map[int]int {
	out := make(map[int]int, len(doc.pages))
	for i, page := range doc.pages {
		out[page.Ref.Num] = i + 1
	}
	return out
}

func assertReachableReferences(t testing.TB, doc *Document) {
	t.Helper()
	seen := make(map[int]bool)
	queue := make([]pdfcore.Ref, 0)
	enqueue := func(obj pdfcore.Object) {
		if ref, ok := obj.(pdfcore.Ref); ok && ref.Num > 0 && !seen[ref.Num] {
			seen[ref.Num] = true
			queue = append(queue, ref)
		}
	}
	for _, key := range []string{"Root", "Info"} {
		if obj, ok := doc.file.Trailer().Get(key); ok {
			enqueue(obj)
		}
	}
	var walk func(obj pdfcore.Object)
	walk = func(obj pdfcore.Object) {
		switch v := obj.(type) {
		case pdfcore.Ref:
			enqueue(v)
		case pdfcore.Array:
			for _, item := range v {
				walk(item)
			}
		case pdfcore.Dict:
			for _, item := range v {
				walk(item)
			}
		case *pdfcore.Stream:
			if v != nil {
				for _, item := range v.Dict {
					walk(item)
				}
			}
		}
	}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		obj, err := doc.file.GetObject(ref.Num)
		if err != nil {
			t.Fatalf("reachable ref %d failed to load: %v", ref.Num, err)
		}
		if _, isNull := obj.(pdfcore.Null); isNull {
			t.Fatalf("reachable ref %d resolves to null", ref.Num)
		}
		walk(obj)
	}
	if err := doc.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestExtractIdentityPreservesStructureTree(t *testing.T) {
	src := openCatalogFixture(t)
	out, report, err := src.ExtractPagesWithReport([]int{1, 2, 3, 4, 5})
	if err != nil {
		t.Fatalf("Extract identity: %v", err)
	}
	reopened := reopenDoc(t, out)
	if !reopened.HasStructTreeRoot() || !reopened.Tagged() {
		t.Fatal("identity extract should preserve structure tree and MarkInfo")
	}
	figures := reopened.StructureFigures()
	if len(figures) != 2 || figures[0].Alt != "CAT_FIG_ALT_1" || figures[0].Page != 2 ||
		figures[1].Alt != "CAT_FIG_ALT_3" || figures[1].Page != 3 {
		t.Fatalf("figures = %+v", figures)
	}
	if !containsOperationWarning(report, OperationWarningStructure) {
		// No warning expected for a clean identity remap.
	}
	for _, warning := range report.Warnings {
		if warning.Code == OperationWarningStructure {
			t.Fatalf("unexpected structure warning on identity extract: %+v", warning)
		}
	}
	assertReachableReferences(t, reopened)
}

func TestMergePreservesAndCombinesCatalogStructures(t *testing.T) {
	doc1 := openCatalogFixture(t)
	doc2Data := makeSmallFixture(t)
	doc2, err := Open(doc2Data, OpenOptions{})
	if err != nil {
		t.Fatalf("open doc2: %v", err)
	}
	merged, report, err := MergeWithReport([]*Document{doc1, doc2})
	if err != nil {
		t.Fatalf("MergeWithReport: %v", err)
	}
	if merged.PageCount() != 7 {
		t.Fatalf("merged page count = %d, want 7", merged.PageCount())
	}
	reopened := reopenDoc(t, merged)
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	// Content of each source page survives in order.
	for i := 1; i <= 5; i++ {
		content, err := reopened.PageContent(i)
		if err != nil || !bytes.Contains(content, []byte(fmt.Sprintf("CAT_PAGE%d_TEXT", i))) {
			t.Fatalf("merged page %d content = %q, %v", i, content, err)
		}
	}
	for i := 1; i <= 2; i++ {
		content, err := reopened.PageContent(5 + i)
		if err != nil || !bytes.Contains(content, []byte(fmt.Sprintf("SMALL_PAGE%d_TEXT", i))) {
			t.Fatalf("merged page %d content = %q, %v", 5+i, content, err)
		}
	}

	// Bookmarks from both documents remapped with offset.
	pagesByTitle := bookmarkPages(t, reopened)
	if pagesByTitle["Chapter 1"] != 1 || pagesByTitle["Chapter 2"] != 3 || pagesByTitle["Section 4.1"] != 3 {
		t.Fatalf("doc1 bookmarks = %v", pagesByTitle)
	}
	if pagesByTitle["First"] != 6 || pagesByTitle["Second"] != 7 {
		t.Fatalf("doc2 bookmarks = %v", pagesByTitle)
	}

	// Named destination collision: doc1 keeps "shared" (also legacy duplicate),
	// doc2's "shared" is renamed; outline destinations follow the rename.
	names, err := reopened.namedDestinationNames()
	if err != nil {
		t.Fatalf("namedDestinationNames: %v", err)
	}
	if !hasString(names, "chapter2") || !hasString(names, "shared") || !hasString(names, "shared_2") {
		t.Fatalf("merged named dests = %v", names)
	}
	if value, ok := reopened.lookupNamedDestinationValue("shared"); !ok {
		t.Fatal("shared missing")
	} else if page := resolvePageOnDoc(t, reopened, value); page != 1 {
		t.Fatalf("shared target = %d, want 1", page)
	}
	// doc2's colliding "shared" was renamed to shared_2 and points at doc2
	// page 2 (merged page 7).
	if value, ok := reopened.lookupNamedDestinationValue("shared_2"); !ok {
		t.Fatal("shared_2 missing")
	} else if page := resolvePageOnDoc(t, reopened, value); page != 7 {
		t.Fatalf("shared_2 target = %d, want 7", page)
	}

	// Attachments combined with deterministic collision rename.
	attachments, err := reopened.Attachments()
	if err != nil {
		t.Fatalf("Attachments: %v", err)
	}
	if len(attachments) != 2 {
		t.Fatalf("attachments = %+v", attachments)
	}
	if attachments[0].Name != "CAT_attachment.txt" || string(attachments[0].Data) != "CAT_ATTACHMENT_DATA" {
		t.Fatalf("attachment[0] = %+v", attachments[0])
	}
	if attachments[1].Name != "SMALL_attachment.txt" || string(attachments[1].Data) != "SMALL_ATTACHMENT_DATA" {
		t.Fatalf("attachment[1] = %+v", attachments[1])
	}
	// Same-name collision across merge.
	collisionDoc1 := openCatalogFixture(t)
	collisionDoc2, err := Open(makeSmallFixture(t), OpenOptions{})
	if err != nil {
		t.Fatalf("open collision doc2: %v", err)
	}
	// Rename doc1 attachment temporarily to match doc2's name? Simpler: make
	// both attachments share a name by adding one to doc2 with the same name.
	if err := collisionDoc2.AddAttachment(Attachment{
		Name: "CAT_attachment.txt", Description: "duplicate", MIMEType: "text/plain", Data: []byte("DUPLICATE_DATA"),
	}); err != nil {
		t.Fatalf("AddAttachment dup: %v", err)
	}
	collisionDoc2Data, err := collisionDoc2.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("collision doc2 bytes: %v", err)
	}
	collisionDoc2, err = Open(collisionDoc2Data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen collision doc2: %v", err)
	}
	collisionDoc1Data := makeCatalogFixture(t)
	collisionDoc1, err = Open(collisionDoc1Data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen collision doc1: %v", err)
	}
	collisionMerged, collisionReport, err := MergeWithReport([]*Document{collisionDoc1, collisionDoc2})
	if err != nil {
		t.Fatalf("collision merge: %v", err)
	}
	collisionAttachments, err := collisionMerged.Attachments()
	if err != nil {
		t.Fatalf("collision attachments: %v", err)
	}
	collisionByPayload := map[string]string{}
	for _, attachment := range collisionAttachments {
		collisionByPayload[string(attachment.Data)] = attachment.Name
	}
	if len(collisionAttachments) != 3 ||
		collisionByPayload["CAT_ATTACHMENT_DATA"] != "CAT_attachment.txt" ||
		collisionByPayload["DUPLICATE_DATA"] != "CAT_attachment (2).txt" ||
		collisionByPayload["SMALL_ATTACHMENT_DATA"] != "SMALL_attachment.txt" {
		t.Fatalf("collision attachments = %+v", collisionAttachments)
	}
	if !containsOperationWarning(collisionReport, OperationWarningAttachments) {
		t.Fatalf("collision report missing attachment warning: %+v", collisionReport)
	}

	// Forms combined with unique names and working existing APIs.
	fields, err := reopened.FormFields()
	if err != nil {
		t.Fatalf("FormFields: %v", err)
	}
	byName := map[string]FormField{}
	for _, field := range fields {
		byName[field.Name] = field
	}
	if byName["fullName"].Page != 1 || byName["fullName"].Value != "CAT_FULLNAME" {
		t.Fatalf("fullName = %+v", byName["fullName"])
	}
	if byName["fullName_2"].Page != 6 || byName["fullName_2"].Value != "SMALL_FULLNAME" {
		t.Fatalf("fullName_2 = %+v", byName["fullName_2"])
	}
	if _, ok := byName["agree"]; !ok {
		t.Fatal("agree field missing")
	}
	if choice, ok := byName["choice"]; !ok || !reflect.DeepEqual(choice.Pages, []int{1, 3}) {
		t.Fatalf("choice = %+v ok=%v", choice, ok)
	}
	if err := reopened.FillForm(map[string]any{"fullName": "New1", "fullName_2": "New2"}); err != nil {
		t.Fatalf("FillForm merged: %v", err)
	}
	if _, err := reopened.LockFormFields(); err != nil {
		t.Fatalf("LockFormFields merged: %v", err)
	}

	// Combined page labels shifted by the first document's page count.
	labels, err := reopened.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels: %v", err)
	}
	wantLabels := []PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 1},
		{StartPage: 2, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
		{StartPage: 4, Prefix: "CAT-App-", StartNumber: 1},
		{StartPage: 5, Style: PageLabelStyleRomanLower, Prefix: "SMALL-front-", StartNumber: 1},
		{StartPage: 6, Style: PageLabelStyleAlphaUpper, Prefix: "SMALL-alpha-", StartNumber: 1},
	}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Fatalf("merged labels = %#v, want %#v", labels, wantLabels)
	}

	// Output intents: first document kept; differing second dropped with warning.
	intents := reopened.OutputIntents()
	if len(intents) != 1 || intents[0].OutputConditionIdentifier != "CAT_sRGB" {
		t.Fatalf("intents = %+v", intents)
	}
	if !containsOperationWarning(report, OperationWarningOutputIntents) {
		t.Fatalf("expected output intent warning: %+v", report)
	}

	// JavaScript trees combined with deterministic collision rename.
	if !nameTreeContains(t, reopened, "JavaScript", "script", "CAT_JS_SENTINEL") ||
		!nameTreeContains(t, reopened, "JavaScript", "script_2", "SMALL_JS_SENTINEL") {
		t.Fatal("JavaScript trees not combined")
	}
	// Also verify custom name tree from both docs (keys collide: key1 -> key1_2).
	customNames := map[string]string{}
	if namesObj, ok := reopened.catalog.Get("Names"); ok {
		if resolvedNames, err := reopened.file.Resolve(namesObj); err == nil {
			if namesDict, ok := resolvedNames.(pdfcore.Dict); ok {
				if customObj, ok := namesDict.Get("Custom"); ok {
					entries, err := reopened.collectNameTree(customObj)
					if err != nil {
						t.Fatalf("collect custom: %v", err)
					}
					for _, entry := range entries {
						if s, ok := entry.value.(pdfcore.String); ok {
							customNames[entry.key] = pdfcore.DecodeTextString(s.Value)
						}
					}
				}
			}
		}
	}
	if customNames["key1"] != "CAT_CUSTOM_NAME_VALUE" || customNames["key1_2"] != "SMALL_CUSTOM_NAME_VALUE" {
		t.Fatalf("custom names = %v", customNames)
	}

	// Structure tree dropped on merge with warning.
	if reopened.HasStructTreeRoot() || reopened.Tagged() {
		t.Fatal("merged document should drop structure tree")
	}
	if !containsOperationWarning(report, OperationWarningStructure) || !hasString(report.Dropped, "structure") {
		t.Fatalf("merge report = %+v", report)
	}
	if !hasString(report.Preserved, "outlines") || !hasString(report.Preserved, "attachments") ||
		!hasString(report.Preserved, "forms") || !hasString(report.Preserved, "destinations") ||
		!hasString(report.Preserved, "page-labels") || !hasString(report.Preserved, "output-intents") {
		t.Fatalf("merge preserved = %v", report.Preserved)
	}

	// OpenAction from first doc remapped to page 1; later doc's OpenAction
	// dropped with warning.
	openAction, ok := reopened.catalog.Get("OpenAction")
	if !ok {
		t.Fatal("merged document lost OpenAction")
	}
	resolvedAction, err := reopened.file.Resolve(openAction)
	if err != nil {
		t.Fatalf("resolve OpenAction: %v", err)
	}
	actionDict, ok := resolvedAction.(pdfcore.Dict)
	if !ok {
		t.Fatalf("OpenAction is %T", resolvedAction)
	}
	if subtype, _ := actionDict.NameValue("S"); subtype != "GoTo" {
		t.Fatalf("OpenAction subtype = %q", subtype)
	}
	dest, _ := actionDict.Get("D")
	if page := resolvePageOnDoc(t, reopened, dest); page != 3 {
		t.Fatalf("OpenAction dest page = %d, want 3", page)
	}
	if !containsOperationWarning(report, OperationWarningActions) {
		t.Fatalf("expected dropped second OpenAction warning: %+v", report.Warnings)
	}

	// Link annotation from doc1 page 1 remapped to merged page 3.
	if page := findLinkDestPage(t, reopened, 1); page != 3 {
		t.Fatalf("merged link dest page = %d, want 3", page)
	}

	// Deterministic merge output.
	doc1b := openCatalogFixture(t)
	doc2b, err := Open(makeSmallFixture(t), OpenOptions{})
	if err != nil {
		t.Fatalf("open doc2b: %v", err)
	}
	merged2, _, err := MergeWithReport([]*Document{doc1b, doc2b})
	if err != nil {
		t.Fatalf("merge2: %v", err)
	}
	b1, err := merged.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes1: %v", err)
	}
	b2, err := merged2.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes2: %v", err)
	}
	if !bytes.Equal(b1, b2) {
		t.Fatal("Merge output is not deterministic")
	}
	assertReachableReferences(t, reopened)
}

func resolvePageOnDoc(t testing.TB, doc *Document, dest pdfcore.Object) int {
	t.Helper()
	// Resolve named destinations using the document's own catalog.
	switch v := dest.(type) {
	case pdfcore.Name:
		value, ok := doc.lookupNamedDestinationValue(string(v))
		if !ok {
			t.Fatalf("named destination %q not found", string(v))
		}
		return resolvePageOnDoc(t, doc, value)
	case pdfcore.String:
		value, ok := doc.lookupNamedDestinationValue(pdfcore.DecodeTextString(v.Value))
		if !ok {
			t.Fatalf("named destination %q not found", pdfcore.DecodeTextString(v.Value))
		}
		return resolvePageOnDoc(t, doc, value)
	}
	resolved, err := doc.file.Resolve(dest)
	if err != nil {
		t.Fatalf("resolve dest: %v", err)
	}
	if dict, ok := resolved.(pdfcore.Dict); ok {
		if d, ok := dict.Get("D"); ok {
			return resolvePageOnDoc(t, doc, d)
		}
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok || len(arr) == 0 {
		t.Fatalf("dest is not an array: %T", resolved)
	}
	pageByRef := pageRefMapByNum(doc)
	if ref, ok := arr[0].(pdfcore.Ref); ok {
		page := pageByRef[ref.Num]
		if page == 0 {
			t.Fatalf("dest page ref %d is not in page tree", ref.Num)
		}
		return page
	}
	if n, ok := pdfcore.IsInteger(arr[0]); ok {
		return int(n)
	}
	t.Fatalf("unsupported dest first element %T", arr[0])
	return 0
}

func TestMergeWithRangesPreservesRemappedStructures(t *testing.T) {
	doc1 := openCatalogFixture(t)
	doc2, err := Open(makeSmallFixture(t), OpenOptions{})
	if err != nil {
		t.Fatalf("open doc2: %v", err)
	}
	merged, report, err := MergeWithRangesWithReport([]*Document{doc1, doc2}, []string{"3,5", "2"})
	if err != nil {
		t.Fatalf("MergeWithRangesWithReport: %v", err)
	}
	if merged.PageCount() != 3 {
		t.Fatalf("page count = %d, want 3", merged.PageCount())
	}
	reopened := reopenDoc(t, merged)
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	// Content order: doc1 page3, doc1 page5, doc2 page2.
	for i, needle := range []string{"CAT_PAGE3_TEXT", "CAT_PAGE5_TEXT", "SMALL_PAGE2_TEXT"} {
		content, err := reopened.PageContent(i + 1)
		if err != nil || !bytes.Contains(content, []byte(needle)) {
			t.Fatalf("page %d content = %q, %v", i+1, content, err)
		}
	}
	// Bookmarks whose targets were excluded are dropped; chapter2 on kept page
	// 3 maps to new page 1; doc2 Second maps to page 3.
	pagesByTitle := bookmarkPages(t, reopened)
	if pagesByTitle["Chapter 2"] != 1 {
		t.Fatalf("Chapter 2 page = %d, want 1", pagesByTitle["Chapter 2"])
	}
	if pagesByTitle["Chapter 1"] != 0 {
		t.Fatalf("Chapter 1 should be dropped: %v", pagesByTitle)
	}
	if pagesByTitle["Section 4.1"] != 1 {
		t.Fatalf("Section 4.1 promoted page = %d, want 1", pagesByTitle["Section 4.1"])
	}
	if pagesByTitle["Second"] != 3 {
		t.Fatalf("Second page = %d, want 3", pagesByTitle["Second"])
	}
	// Page labels: old page3 was CAT-p-5 at new 0; old page5 was CAT-App- at new 1; doc2 page2 alpha -> new 2.
	labels, err := reopened.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels: %v", err)
	}
	wantLabels := []PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
		{StartPage: 1, Prefix: "CAT-App-", StartNumber: 1},
		{StartPage: 2, Style: PageLabelStyleAlphaUpper, Prefix: "SMALL-alpha-", StartNumber: 1},
	}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Fatalf("labels = %#v, want %#v", labels, wantLabels)
	}
	// Forms on excluded pages dropped: doc1 fullName and its choice/agree
	// widgets on excluded pages are gone, while doc1 choice keeps its widget
	// on old page 3 (new page 1). doc2's agree field on selected page 2
	// survives on new page 3; doc2 fullName on excluded page 1 is dropped.
	fields, err := reopened.FormFields()
	if err != nil {
		t.Fatalf("FormFields: %v", err)
	}
	foundChoice := false
	foundAgree := false
	for _, field := range fields {
		switch field.Name {
		case "agree":
			foundAgree = true
			if !reflect.DeepEqual(field.Pages, []int{3}) {
				t.Fatalf("agree pages = %v, want [3]", field.Pages)
			}
		case "choice":
			foundChoice = true
			if !reflect.DeepEqual(field.Pages, []int{1}) {
				t.Fatalf("choice pages = %v, want [1]", field.Pages)
			}
		case "fullName", "fullName_2":
			t.Fatalf("field on excluded page survived: %+v", field)
		default:
			t.Fatalf("unexpected field survived: %+v", field)
		}
	}
	if !foundChoice || !foundAgree {
		t.Fatalf("expected choice and agree fields: %+v", fields)
	}
	// Attachments both preserved.
	attachments, err := reopened.Attachments()
	if err != nil || len(attachments) != 2 {
		t.Fatalf("attachments = %+v, %v", attachments, err)
	}
	// Output intents: first document has them (kept), second differs (dropped).
	if len(reopened.OutputIntents()) != 1 || !containsOperationWarning(report, OperationWarningOutputIntents) {
		t.Fatalf("output intents/report = %+v / %+v", reopened.OutputIntents(), report)
	}
	if !hasString(report.Preserved, "outlines") || !hasString(report.Preserved, "forms") {
		t.Fatalf("report = %+v", report)
	}
	assertReachableReferences(t, reopened)
}

func TestNUpPreservesAndRemapsCatalogStructures(t *testing.T) {
	src := openCatalogFixture(t)
	out, report, err := src.NUpWithReport(NUpOptions{PerSheet: 2, Paper: "A4", Orientation: "portrait"})
	if err != nil {
		t.Fatalf("NUpWithReport: %v", err)
	}
	if out.PageCount() != 3 {
		t.Fatalf("n-up page count = %d, want 3", out.PageCount())
	}
	reopened := reopenDoc(t, out)
	if err := reopened.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	// Text from source pages appears on the expected sheets.
	for sheet := 1; sheet <= 3; sheet++ {
		texts, err := reopened.ExtractPageText(sheet, TextOptions{})
		if err != nil {
			t.Fatalf("ExtractPageText(%d): %v", sheet, err)
		}
		first := 2*sheet - 1
		second := 2 * sheet
		for _, pageNum := range []int{first, second} {
			if pageNum > 5 {
				continue
			}
			needle := fmt.Sprintf("CAT_PAGE%d_TEXT", pageNum)
			if !bytes.Contains([]byte(texts.Text), []byte(needle)) {
				t.Fatalf("sheet %d text %q missing %q", sheet, texts.Text, needle)
			}
		}
	}
	// Outlines mapped to output sheets (pages 1,2 -> sheet1; 3,4 -> sheet2;
	// 5 -> sheet3).
	pagesByTitle := bookmarkPages(t, reopened)
	if pagesByTitle["Chapter 1"] != 1 || pagesByTitle["Chapter 2"] != 2 ||
		pagesByTitle["Section 4.1"] != 2 || pagesByTitle["Appendix"] != 3 {
		t.Fatalf("n-up bookmarks = %v", pagesByTitle)
	}
	tree, err := reopened.Bookmarks()
	if err != nil {
		t.Fatalf("Bookmarks: %v", err)
	}
	for _, item := range tree {
		if item.Title == "Chapter 2" && item.Open {
			t.Fatal("Chapter 2 open state not preserved")
		}
	}
	_, item2 := findOutlineItem(t, reopened, "Chapter 2")
	if _, ok := item2["C"]; !ok {
		t.Fatal("n-up outline style lost")
	}
	// Named destinations remapped to output sheet page refs.
	if value, ok := reopened.lookupNamedDestinationValue("chapter2"); !ok {
		t.Fatal("chapter2 missing after n-up")
	} else if page := resolvePageOnDoc(t, reopened, value); page != 2 {
		t.Fatalf("n-up chapter2 dest page = %d, want 2", page)
	}
	// Attachments and output intents preserved.
	attachments, err := reopened.Attachments()
	if err != nil || len(attachments) != 1 || string(attachments[0].Data) != "CAT_ATTACHMENT_DATA" {
		t.Fatalf("n-up attachments = %+v, %v", attachments, err)
	}
	if intents := reopened.OutputIntents(); len(intents) != 1 || intents[0].OutputConditionIdentifier != "CAT_sRGB" {
		t.Fatalf("n-up intents = %+v", intents)
	}
	// Labels: sheet1 takes source page1, sheet2 source page3, sheet3 source page5.
	labels, err := reopened.PageLabels()
	if err != nil {
		t.Fatalf("PageLabels: %v", err)
	}
	wantLabels := []PageLabelRange{
		{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 1},
		{StartPage: 1, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
		{StartPage: 2, Prefix: "CAT-App-", StartNumber: 1},
	}
	if !reflect.DeepEqual(labels, wantLabelExpect(wantLabels)) {
		t.Fatalf("n-up labels = %#v, want %#v", labels, wantLabels)
	}
	// Forms and structure tree dropped with warnings.
	if fields, _ := reopened.FormFields(); len(fields) != 0 {
		t.Fatalf("n-up fields should be dropped: %+v", fields)
	}
	if reopened.HasStructTreeRoot() || reopened.Tagged() {
		t.Fatal("n-up should drop structure tree")
	}
	if !containsOperationWarning(report, OperationWarningForms) || !containsOperationWarning(report, OperationWarningStructure) {
		t.Fatalf("n-up report = %+v", report)
	}
	if !hasString(report.Preserved, "outlines") || !hasString(report.Preserved, "attachments") ||
		!hasString(report.Preserved, "destinations") || !hasString(report.Preserved, "page-labels") {
		t.Fatalf("n-up preserved = %v", report.Preserved)
	}
	if reopened.Title() != "CAT_TITLE" || !nameTreeContains(t, reopened, "JavaScript", "script", "CAT_JS_SENTINEL") {
		t.Fatal("n-up metadata or JavaScript lost")
	}
	// Determinism.
	src2 := openCatalogFixture(t)
	out2, _, err := src2.NUpWithReport(NUpOptions{PerSheet: 2, Paper: "A4", Orientation: "portrait"})
	if err != nil {
		t.Fatalf("n-up2: %v", err)
	}
	b1, _ := out.Bytes(SaveOptions{})
	b2, _ := out2.Bytes(SaveOptions{})
	if !bytes.Equal(b1, b2) {
		t.Fatal("NUp output is not deterministic")
	}
	assertReachableReferences(t, reopened)
}

func wantLabelExpect(ranges []PageLabelRange) []PageLabelRange {
	// SetPageLabels canonicalizes StartNumber zero to one for styled ranges and
	// drops St for empty-style prefix-only ranges.
	out := make([]PageLabelRange, len(ranges))
	copy(out, ranges)
	for i := range out {
		if out[i].StartNumber == 0 {
			out[i].StartNumber = 1
		}
	}
	return out
}

func TestInPlaceRemoveAndReorderRemapCatalog(t *testing.T) {
	t.Run("remove", func(t *testing.T) {
		doc := openCatalogFixture(t)
		if err := doc.RemovePages([]int{2, 4}); err != nil {
			t.Fatalf("RemovePages: %v", err)
		}
		if doc.PageCount() != 3 {
			t.Fatalf("page count = %d", doc.PageCount())
		}
		report := doc.OperationReport()
		if report.Operation != "remove-pages" {
			t.Fatalf("operation = %q", report.Operation)
		}
		reopened := reopenDoc(t, doc)
		if err := reopened.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		// Content new order: old 1,3,5.
		for i, needle := range []string{"CAT_PAGE1_TEXT", "CAT_PAGE3_TEXT", "CAT_PAGE5_TEXT"} {
			content, err := reopened.PageContent(i + 1)
			if err != nil || !bytes.Contains(content, []byte(needle)) {
				t.Fatalf("page %d content = %q, %v", i+1, content, err)
			}
		}
		// Bookmarks: old page2 Section 1.1 dropped; Chapter 2 page3 -> new 2;
		// Chapter 4 page4 removed -> Section 4.1 page3 kept promoted -> new 2;
		// Appendix page5 -> new 3.
		pagesByTitle := bookmarkPages(t, reopened)
		if pagesByTitle["Chapter 1"] != 1 || pagesByTitle["Chapter 2"] != 2 ||
			pagesByTitle["Section 4.1"] != 2 || pagesByTitle["Appendix"] != 3 {
			t.Fatalf("bookmarks = %v", pagesByTitle)
		}
		if _, ok := pagesByTitle["Section 1.1"]; ok {
			t.Fatal("Section 1.1 should be dropped")
		}
		if _, ok := pagesByTitle["Chapter 4"]; ok {
			t.Fatal("Chapter 4 should be dropped")
		}
		// Labels: old0 front-i -> new0; old2 p-5 -> new1; old4 App- -> new2.
		labels, err := reopened.PageLabels()
		if err != nil {
			t.Fatalf("PageLabels: %v", err)
		}
		want := []PageLabelRange{
			{StartPage: 0, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 1},
			{StartPage: 1, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
			{StartPage: 2, Prefix: "CAT-App-", StartNumber: 1},
		}
		if !reflect.DeepEqual(labels, wantLabelExpect(want)) {
			t.Fatalf("labels = %#v, want %#v", labels, want)
		}
		// Forms: agree/removed page2 dropped; fullName old page1 new1;
		// choice widgets old page1/3 -> new1/2.
		fields, err := reopened.FormFields()
		if err != nil {
			t.Fatalf("FormFields: %v", err)
		}
		byName := map[string]FormField{}
		for _, field := range fields {
			byName[field.Name] = field
		}
		if _, ok := byName["agree"]; ok {
			t.Fatalf("agree should be dropped: %+v", fields)
		}
		if byName["fullName"].Page != 1 || byName["fullName"].Value != "CAT_FULLNAME" {
			t.Fatalf("fullName = %+v", byName["fullName"])
		}
		if choice, ok := byName["choice"]; !ok || !reflect.DeepEqual(choice.Pages, []int{1, 2}) {
			t.Fatalf("choice = %+v ok=%v", choice, ok)
		}
		if err := reopened.FillForm(map[string]any{"fullName": "AfterRemove"}); err != nil {
			t.Fatalf("FillForm: %v", err)
		}
		// Attachments, intents, JS, Dests preserved and remapped.
		if attachments, err := reopened.Attachments(); err != nil || len(attachments) != 1 || string(attachments[0].Data) != "CAT_ATTACHMENT_DATA" {
			t.Fatalf("attachments = %+v, %v", attachments, err)
		}
		if intents := reopened.OutputIntents(); len(intents) != 1 || intents[0].OutputConditionIdentifier != "CAT_sRGB" {
			t.Fatalf("intents = %+v", intents)
		}
		if !nameTreeContains(t, reopened, "JavaScript", "script", "CAT_JS_SENTINEL") {
			t.Fatal("JS lost")
		}
		if value, ok := reopened.lookupNamedDestinationValue("chapter2"); !ok {
			t.Fatal("chapter2 missing")
		} else if page := resolvePageOnDoc(t, reopened, value); page != 2 {
			t.Fatalf("chapter2 target = %d, want 2", page)
		}
		if _, ok := reopened.lookupNamedDestinationValue("appendix"); !ok {
			t.Fatal("appendix (page5 kept) should remain")
		}
		if _, ok := reopened.lookupNamedDestinationValue("oldname"); ok {
			t.Fatal("oldname targeting removed page4 should be dropped")
		}
		if _, ok := reopened.lookupNamedDestinationValue("legacy"); ok {
			t.Fatal("legacy targeting removed page2 should be dropped")
		}
		// Link annotation on old page1 pointing old page3 -> new page2.
		if page := findLinkDestPage(t, reopened, 1); page != 2 {
			t.Fatalf("link target = %d, want 2", page)
		}
		// Structure dropped with warning.
		if reopened.HasStructTreeRoot() || reopened.Tagged() {
			t.Fatal("structure should be dropped on RemovePages")
		}
		if !containsOperationWarning(report, OperationWarningStructure) || !hasString(report.Dropped, "structure") {
			t.Fatalf("report = %+v", report)
		}
		if !hasString(report.Preserved, "outlines") || !hasString(report.Preserved, "forms") ||
			!hasString(report.Preserved, "attachments") || !hasString(report.Preserved, "destinations") ||
			!hasString(report.Preserved, "page-labels") || !hasString(report.Preserved, "output-intents") {
			t.Fatalf("preserved = %v", report.Preserved)
		}
		assertReachableReferences(t, reopened)
	})

	t.Run("reorder", func(t *testing.T) {
		doc := openCatalogFixture(t)
		if err := doc.ReorderPages([]int{3, 1, 4, 2, 5}); err != nil {
			t.Fatalf("ReorderPages: %v", err)
		}
		report := doc.OperationReport()
		if report.Operation != "reorder-pages" {
			t.Fatalf("operation = %q", report.Operation)
		}
		reopened := reopenDoc(t, doc)
		if err := reopened.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
		for i, needle := range []string{"CAT_PAGE3_TEXT", "CAT_PAGE1_TEXT", "CAT_PAGE4_TEXT", "CAT_PAGE2_TEXT", "CAT_PAGE5_TEXT"} {
			content, err := reopened.PageContent(i + 1)
			if err != nil || !bytes.Contains(content, []byte(needle)) {
				t.Fatalf("page %d content = %q, %v", i+1, content, err)
			}
		}
		// Old page3 -> new1, old1 -> new2, old4 -> new3, old2 -> new4, old5 -> new5.
		pagesByTitle := bookmarkPages(t, reopened)
		if pagesByTitle["Chapter 1"] != 2 || pagesByTitle["Section 1.1"] != 4 ||
			pagesByTitle["Chapter 2"] != 1 || pagesByTitle["Section 2.1"] != 1 ||
			pagesByTitle["Chapter 4"] != 3 || pagesByTitle["Section 4.1"] != 1 ||
			pagesByTitle["Appendix"] != 5 {
			t.Fatalf("reordered bookmarks = %v", pagesByTitle)
		}
		// Old labels: idx0 front-i -> new page index 1; idx1 alpha-A -> idx3;
		// idx2 p-5 -> idx0; idx3 p-6 -> idx2; idx4 App- -> idx4.
		labels, err := reopened.PageLabels()
		if err != nil {
			t.Fatalf("PageLabels: %v", err)
		}
		want := []PageLabelRange{
			{StartPage: 0, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 5},
			{StartPage: 1, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 1},
			{StartPage: 2, Style: PageLabelStyleDecimal, Prefix: "CAT-p-", StartNumber: 6},
			{StartPage: 3, Style: PageLabelStyleRomanLower, Prefix: "CAT-front-", StartNumber: 2},
			{StartPage: 4, Prefix: "CAT-App-", StartNumber: 1},
		}
		if !reflect.DeepEqual(labels, wantLabelExpect(want)) {
			t.Fatalf("labels = %#v, want %#v", labels, wantLabelExpect(want))
		}
		fields, err := reopened.FormFields()
		if err != nil {
			t.Fatalf("FormFields: %v", err)
		}
		byName := map[string]FormField{}
		for _, field := range fields {
			byName[field.Name] = field
		}
		if byName["fullName"].Page != 2 || byName["agree"].Page != 4 {
			t.Fatalf("reordered fields = %+v", byName)
		}
		if choice, ok := byName["choice"]; !ok || !reflect.DeepEqual(choice.Pages, []int{1, 2}) {
			t.Fatalf("choice = %+v", choice)
		}
		if attachments, err := reopened.Attachments(); err != nil || len(attachments) != 1 {
			t.Fatalf("attachments = %+v, %v", attachments, err)
		}
		if reopened.HasStructTreeRoot() || reopened.Tagged() || !containsOperationWarning(report, OperationWarningStructure) {
			t.Fatalf("structure should drop on reorder: %+v %+v", reopened.HasStructTreeRoot(), report)
		}
		assertReachableReferences(t, reopened)
	})
}

func TestExtractDropsDeadLinkAndOpenAction(t *testing.T) {
	src := openCatalogFixture(t)
	out, report, err := src.ExtractPagesWithReport([]int{1, 2})
	if err != nil {
		t.Fatalf("ExtractPagesWithReport: %v", err)
	}
	reopened := reopenDoc(t, out)
	// Link annotation on page 1 targeted page 3, which was removed.
	page1, _ := reopened.Page(1)
	annotsObj, ok := page1.Dict.Get("Annots")
	if ok {
		if resolved, err := reopened.file.Resolve(annotsObj); err == nil {
			if arr, ok := resolved.(pdfcore.Array); ok {
				for _, item := range arr {
					resolvedItem, err := reopened.file.Resolve(item)
					if err != nil {
						continue
					}
					if dict, ok := resolvedItem.(pdfcore.Dict); ok {
						if subtype, _ := dict.NameValue("Subtype"); subtype == "Link" {
							t.Fatal("link annotation to removed page survived")
						}
					}
				}
			}
		}
	}
	// OpenAction pointed to named destination chapter2 (page 3, removed).
	if _, ok := reopened.catalog.Get("OpenAction"); ok {
		t.Fatal("OpenAction targeting removed page survived")
	}
	if !containsOperationWarning(report, OperationWarningAnnotations) || !containsOperationWarning(report, OperationWarningActions) {
		t.Fatalf("report warnings = %+v", report.Warnings)
	}
	assertReachableReferences(t, reopened)
}

func TestMergeDedupesIdenticalOutputIntents(t *testing.T) {
	doc1 := openCatalogFixture(t)
	doc2 := openCatalogFixture(t)
	merged, report, err := MergeWithReport([]*Document{doc1, doc2})
	if err != nil {
		t.Fatalf("MergeWithReport: %v", err)
	}
	if intents := merged.OutputIntents(); len(intents) != 1 || intents[0].OutputConditionIdentifier != "CAT_sRGB" {
		t.Fatalf("intents = %+v", intents)
	}
	if containsOperationWarning(report, OperationWarningOutputIntents) {
		t.Fatalf("identical output intents should dedupe silently: %+v", report.Warnings)
	}
	// Deterministic attachment collision handling on identical fixtures too.
	attachments, err := merged.Attachments()
	if err != nil || len(attachments) != 2 {
		t.Fatalf("attachments = %+v, %v", attachments, err)
	}
	if attachments[0].Name != "CAT_attachment (2).txt" || attachments[1].Name != "CAT_attachment.txt" {
		t.Fatalf("attachments = %+v", attachments)
	}
	reopened := reopenDoc(t, merged)
	assertReachableReferences(t, reopened)
}

func TestExtractPreservesCyclicIndirectObjects(t *testing.T) {
	base := makeTestDoc(t, 1)
	src, err := Open(base, OpenOptions{})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	nodeRef := src.file.Reserve()
	node := pdfcore.Dict{
		"Type":  pdfcore.Name("CyclicNode"),
		"Self":  nodeRef,
		"Label": pdfcore.EncodeTextString("CYCLE_VALUE"),
	}
	src.file.SetObject(nodeRef.Num, node)
	treeRef := src.file.AddObject(pdfcore.Dict{
		"Names": pdfcore.Array{pdfcore.EncodeTextString("cycle"), nodeRef},
	})
	setTestCatalogName(src, "Custom", treeRef)
	srcData, err := src.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("fixture bytes: %v", err)
	}
	src, err = Open(srcData, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen fixture: %v", err)
	}
	out, err := src.ExtractPages([]int{1})
	if err != nil {
		t.Fatalf("ExtractPages: %v", err)
	}
	reopened := reopenDoc(t, out)
	namesObj, ok := reopened.catalog.Get("Names")
	if !ok {
		t.Fatal("Names missing")
	}
	resolvedNames, err := reopened.file.Resolve(namesObj)
	if err != nil {
		t.Fatalf("resolve Names: %v", err)
	}
	names := resolvedNames.(pdfcore.Dict)
	entries, err := reopened.collectNameTree(names["Custom"])
	if err != nil {
		t.Fatalf("collect custom: %v", err)
	}
	if len(entries) != 1 || entries[0].key != "cycle" {
		t.Fatalf("custom entries = %+v", entries)
	}
	valueRef, ok := entries[0].value.(pdfcore.Ref)
	if !ok {
		t.Fatalf("cycle value is %T, want Ref", entries[0].value)
	}
	resolved, err := reopened.file.Resolve(valueRef)
	if err != nil {
		t.Fatalf("resolve node: %v", err)
	}
	nodeDict, ok := resolved.(pdfcore.Dict)
	if !ok {
		t.Fatalf("node is %T", resolved)
	}
	selfRef, ok := nodeDict.RefValue("Self")
	if !ok {
		t.Fatal("Self reference lost")
	}
	if selfRef.Num != valueRef.Num {
		t.Fatalf("Self = %+v, want %+v", selfRef, valueRef)
	}
	selfObj, err := reopened.file.Resolve(selfRef)
	if err != nil {
		t.Fatalf("resolve self: %v", err)
	}
	if selfDict, ok := selfObj.(pdfcore.Dict); !ok || selfDict["Type"] != pdfcore.Name("CyclicNode") {
		t.Fatalf("self resolved = %#v", selfObj)
	}
	if _, err := src.ExtractPages([]int{1, 1}); err == nil {
		t.Fatal("expected duplicate page error")
	}
	assertReachableReferences(t, reopened)
}

func TestRotateCropKeepCatalogStructures(t *testing.T) {
	doc := openCatalogFixture(t)
	if err := doc.RotatePages([]int{1}, 90); err != nil {
		t.Fatalf("RotatePages: %v", err)
	}
	if err := doc.CropPages([]int{2}, Rect{X1: 10, Y1: 10, X2: 400, Y2: 600}); err != nil {
		t.Fatalf("CropPages: %v", err)
	}
	reopened := reopenDoc(t, doc)
	if reopened.PageCount() != 5 || !reopened.HasStructTreeRoot() || !reopened.Tagged() {
		t.Fatalf("rotate/crop lost pages or structure")
	}
	if pagesByTitle := bookmarkPages(t, reopened); pagesByTitle["Chapter 2"] != 3 {
		t.Fatalf("bookmarks = %v", pagesByTitle)
	}
	if labels, err := reopened.PageLabels(); err != nil || len(labels) != 3 {
		t.Fatalf("labels = %+v, %v", labels, err)
	}
	if fields, err := reopened.FormFields(); err != nil || len(fields) != 3 {
		t.Fatalf("fields = %+v, %v", fields, err)
	}
	if attachments, err := reopened.Attachments(); err != nil || len(attachments) != 1 {
		t.Fatalf("attachments = %+v, %v", attachments, err)
	}
	assertReachableReferences(t, reopened)
}
