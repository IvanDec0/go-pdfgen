package pdfgen

import (
	"errors"
	"strings"
	"testing"
)

func TestEmbeddedFileAttachments(t *testing.T) {
	doc := mustDocument(t, WithDeterministicOutput(true))
	if err := doc.AttachFile("zeta.txt", []byte("zeta data")); err != nil {
		t.Fatalf("AttachFile zeta: %v", err)
	}
	if err := doc.AddAttachment(Attachment{
		Name:        "café.csv",
		Description: "Monthly report",
		MIMEType:    "text/csv",
		Data:        []byte("a,b\n1,2\n"),
	}); err != nil {
		t.Fatalf("AddAttachment cafe: %v", err)
	}
	if err := doc.AddAttachment(Attachment{
		Name: "alpha.bin",
		Data: []byte{},
	}); err != nil {
		t.Fatalf("AddAttachment alpha: %v", err)
	}
	data := mustBytes(t, doc)
	objects := parsePDFObjects(t, data)

	var catalog, nameTree string
	filespecs := 0
	embedded := 0
	for _, obj := range objects {
		switch {
		case strings.Contains(obj.body, "/Type /Catalog"):
			catalog = obj.body
		case strings.Contains(obj.body, "/Names ["):
			nameTree = obj.body
		case strings.Contains(obj.body, "/Type /Filespec"):
			filespecs++
			if strings.Contains(obj.body, "/Desc (Monthly report)") {
				if !strings.Contains(obj.body, "/EF << /F ") {
					t.Errorf("Filespec missing EF: %s", obj.body)
				}
			}
		case strings.Contains(obj.body, "/Type /EmbeddedFile"):
			embedded++
			if strings.Contains(obj.body, "/Subtype /text#2Fcsv") {
				for _, want := range []string{"/Params << /Size 8 /ModDate (D:", ">>"} {
					if !strings.Contains(obj.body, want) {
						t.Errorf("EmbeddedFile dict missing %q: %s", want, obj.body)
					}
				}
			}
		}
	}
	if !strings.Contains(catalog, "/Names << /EmbeddedFiles ") {
		t.Errorf("catalog missing /Names /EmbeddedFiles: %s", catalog)
	}
	if filespecs != 3 || embedded != 3 {
		t.Errorf("filespecs=%d embedded=%d, want 3 each", filespecs, embedded)
	}
	if nameTree == "" {
		t.Fatal("name tree object not found")
	}
	alphaPos := strings.Index(nameTree, "(alpha.bin)")
	cafePos := strings.Index(nameTree, "<FEFF")
	zetaPos := strings.Index(nameTree, "(zeta.txt)")
	if alphaPos < 0 || cafePos < 0 || zetaPos < 0 {
		t.Fatalf("name tree missing names: %s", nameTree)
	}
	if !(alphaPos < cafePos && cafePos < zetaPos) {
		t.Errorf("name tree entries not sorted: alpha=%d cafe=%d zeta=%d\n%s", alphaPos, cafePos, zetaPos, nameTree)
	}

	payloads := map[string]bool{}
	for _, stream := range pdfStreams(t, data) {
		if !strings.Contains(stream.dict, "/Type /EmbeddedFile") {
			continue
		}
		payloads[string(stream.bytes)] = true
	}
	if !payloads["zeta data"] || !payloads["a,b\n1,2\n"] || !payloads[""] {
		t.Errorf("embedded payloads mismatch: %v", payloads)
	}

	// Validation: empty and duplicate names record typed sticky errors.
	bad := mustDocument(t)
	if err := bad.AttachFile("  ", []byte("x")); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("AttachFile empty name = %v, want ErrInvalidOption", err)
	}
	if !errors.Is(bad.Err(), ErrInvalidOption) {
		t.Fatalf("sticky error = %v", bad.Err())
	}
	dup := mustDocument(t)
	if err := dup.AttachFile("same.txt", []byte("1")); err != nil {
		t.Fatalf("first AttachFile: %v", err)
	}
	if err := dup.AttachFile("same.txt", []byte("2")); !errors.Is(err, ErrInvalidOption) {
		t.Fatalf("duplicate AttachFile = %v, want ErrInvalidOption", err)
	}
	// Mutating the input slice after adding must not change the embedded data.
	original := []byte("immutable")
	snapshot := mustDocument(t)
	if err := snapshot.AttachFile("snap.txt", original); err != nil {
		t.Fatalf("AttachFile snap: %v", err)
	}
	original[0] = 'X'
	found := false
	for _, stream := range pdfStreams(t, mustBytes(t, snapshot)) {
		if strings.Contains(stream.dict, "/Type /EmbeddedFile") && string(stream.bytes) == "immutable" {
			found = true
		}
	}
	if !found {
		t.Error("attached data was not copied defensively")
	}
}
