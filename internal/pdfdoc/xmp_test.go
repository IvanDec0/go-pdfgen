package pdfdoc

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

const fullXMPPacket = `<?xml version="1.0" encoding="UTF-8"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:dc="http://purl.org/dc/elements/1.1/"
      xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
      xmlns:xmp="http://ns.adobe.com/xap/1.0/"
      xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/">
      <dc:title>
        <rdf:Alt>
          <rdf:li xml:lang="fr">Titre français</rdf:li>
          <rdf:li xml:lang="x-default">Title &amp; more</rdf:li>
        </rdf:Alt>
      </dc:title>
      <dc:creator>
        <rdf:Seq>
          <rdf:li>Ada Lovelace</rdf:li>
          <rdf:li>Grace Hopper</rdf:li>
        </rdf:Seq>
      </dc:creator>
      <dc:description>
        <rdf:Alt>
          <rdf:li xml:lang="x-default">A PDF/A sample</rdf:li>
        </rdf:Alt>
      </dc:description>
      <dc:subject>
        <rdf:Bag>
          <rdf:li>pdf</rdf:li>
          <rdf:li>metadata</rdf:li>
        </rdf:Bag>
      </dc:subject>
      <pdf:Producer>go-pdfgen</pdf:Producer>
      <pdf:Keywords>pdf, xmp</pdf:Keywords>
      <xmp:CreatorTool>Editor</xmp:CreatorTool>
      <xmp:CreateDate>2026-01-01T10:00:00Z</xmp:CreateDate>
      <xmp:ModifyDate>2026-01-02T11:00:00Z</xmp:ModifyDate>
      <pdfaid:part>2</pdfaid:part>
      <pdfaid:conformance>B</pdfaid:conformance>
    </rdf:Description>
  </rdf:RDF>
</x:xmpmeta>`

func TestParseXMPCommonFields(t *testing.T) {
	md := ParseXMP([]byte(fullXMPPacket))
	if len(md.Warnings) != 0 {
		t.Fatalf("warnings = %+v", md.Warnings)
	}
	if md.Truncated {
		t.Fatal("valid packet reported truncated")
	}
	if !bytes.Equal(md.Raw, []byte(fullXMPPacket)) {
		t.Fatal("raw XML was not preserved")
	}
	if md.Title != "Title & more" {
		t.Errorf("Title = %q", md.Title)
	}
	if want := []string{"Ada Lovelace", "Grace Hopper"}; !reflect.DeepEqual(md.Creator, want) {
		t.Errorf("Creator = %#v, want %#v", md.Creator, want)
	}
	if md.Description != "A PDF/A sample" {
		t.Errorf("Description = %q", md.Description)
	}
	if want := []string{"pdf", "metadata"}; !reflect.DeepEqual(md.Subject, want) {
		t.Errorf("Subject = %#v, want %#v", md.Subject, want)
	}
	if md.Producer != "go-pdfgen" || md.Keywords != "pdf, xmp" || md.CreatorTool != "Editor" {
		t.Errorf("producer/keywords/tool = %q / %q / %q", md.Producer, md.Keywords, md.CreatorTool)
	}
	if md.CreateDate != "2026-01-01T10:00:00Z" || md.ModifyDate != "2026-01-02T11:00:00Z" {
		t.Errorf("dates = %q / %q", md.CreateDate, md.ModifyDate)
	}
	if md.PDFAPart != "2" || md.PDFAConformance != "B" {
		t.Errorf("PDF/A = %q-%q", md.PDFAPart, md.PDFAConformance)
	}
}

func TestParseXMPAttributeFormAndNamespaces(t *testing.T) {
	raw := `<?xml version="1.0"?>
<x:xmpmeta xmlns:x="adobe:ns:meta/">
  <rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">
    <rdf:Description rdf:about=""
      xmlns:dc="http://purl.org/dc/elements/1.1/"
      xmlns:pdf="http://ns.adobe.com/pdf/1.3/"
      xmlns:xap="http://ns.adobe.com/xap/1.0/"
      xmlns:pdfaid="http://www.aiim.org/pdfa/ns/id/"
      dc:title="Attr Title"
      dc:creator="Attr Author"
      dc:description="Attr Description"
      dc:subject="Attr Subject"
      pdf:Producer="Attr Producer"
      pdf:Keywords="attr, keywords"
      xap:CreatorTool="Attr Tool"
      xap:CreateDate="D1"
      xap:ModifyDate="D2"
      pdfaid:part="1"
      pdfaid:conformance="A"/>
  </rdf:RDF>
</x:xmpmeta>`
	md := ParseXMP([]byte(raw))
	if len(md.Warnings) != 0 {
		t.Fatalf("warnings = %+v", md.Warnings)
	}
	if md.Title != "Attr Title" || md.Description != "Attr Description" {
		t.Errorf("title/description = %q / %q", md.Title, md.Description)
	}
	if want := []string{"Attr Author"}; !reflect.DeepEqual(md.Creator, want) {
		t.Errorf("Creator = %#v", md.Creator)
	}
	if want := []string{"Attr Subject"}; !reflect.DeepEqual(md.Subject, want) {
		t.Errorf("Subject = %#v", md.Subject)
	}
	if md.Producer != "Attr Producer" || md.Keywords != "attr, keywords" || md.CreatorTool != "Attr Tool" {
		t.Errorf("scalars = %q / %q / %q", md.Producer, md.Keywords, md.CreatorTool)
	}
	if md.CreateDate != "D1" || md.ModifyDate != "D2" || md.PDFAPart != "1" || md.PDFAConformance != "A" {
		t.Errorf("dates/PDFA = %q %q %q %q", md.CreateDate, md.ModifyDate, md.PDFAPart, md.PDFAConformance)
	}
}

func TestParseXMPWarningsAndLimits(t *testing.T) {
	t.Run("malformed preserves raw", func(t *testing.T) {
		raw := []byte(`<x:xmpmeta><rdf:RDF><dc:title>broken`)
		md := ParseXMP(raw)
		if !bytes.Equal(md.Raw, raw) {
			t.Fatal("raw XML was not preserved for malformed input")
		}
		if len(md.Warnings) == 0 || md.Warnings[0].Code != XMPWarningMalformed {
			t.Fatalf("warnings = %+v, want malformed", md.Warnings)
		}
	})
	t.Run("empty", func(t *testing.T) {
		md := ParseXMP([]byte(" \n\t"))
		if len(md.Warnings) == 0 || md.Warnings[0].Code != XMPWarningMalformed {
			t.Fatalf("warnings = %+v", md.Warnings)
		}
	})
	t.Run("oversized", func(t *testing.T) {
		raw := bytes.Repeat([]byte("a"), maxXMPBytes+17)
		md := ParseXMP(raw)
		if !md.Truncated {
			t.Fatal("expected Truncated")
		}
		if len(md.Raw) != maxXMPBytes {
			t.Fatalf("len(Raw) = %d, want %d", len(md.Raw), maxXMPBytes)
		}
		if len(md.Warnings) != 1 || md.Warnings[0].Code != XMPWarningTooLarge {
			t.Fatalf("warnings = %+v", md.Warnings)
		}
	})
	t.Run("nesting limit", func(t *testing.T) {
		raw := strings.Repeat("<a>", maxXMPDepth+5) + strings.Repeat("</a>", maxXMPDepth+5)
		md := ParseXMP([]byte(raw))
		found := false
		for _, warning := range md.Warnings {
			if warning.Code == XMPWarningLimit {
				found = true
			}
		}
		if !found {
			t.Fatalf("warnings = %+v, want limit", md.Warnings)
		}
	})
	t.Run("entity declaration not expanded", func(t *testing.T) {
		raw := []byte(`<!DOCTYPE x [<!ENTITY secret "EXPANDED_SECRET">]><x>&secret;</x>`)
		md := ParseXMP(raw)
		if md.Title != "" || md.Description != "" || md.Producer != "" {
			t.Fatalf("unexpected fields parsed: %+v", md)
		}
		found := false
		for _, warning := range md.Warnings {
			if warning.Code == XMPWarningMalformed {
				found = true
			}
		}
		if !found {
			t.Fatalf("warnings = %+v, want malformed", md.Warnings)
		}
	})
}

func TestDocumentXMPMetadata(t *testing.T) {
	doc := openTestDoc(t, 1)
	if err := doc.SetXMP([]byte(fullXMPPacket)); err != nil {
		t.Fatalf("SetXMP: %v", err)
	}
	md, err := doc.XMPMetadata()
	if err != nil {
		t.Fatalf("XMPMetadata: %v", err)
	}
	if md.Title != "Title & more" || md.PDFAPart != "2" || len(md.Warnings) != 0 {
		t.Fatalf("metadata = %+v", md)
	}
	if !bytes.Equal(md.Raw, []byte(fullXMPPacket)) {
		t.Fatal("raw XMP mismatch after reading stream")
	}
	data, err := doc.Bytes(SaveOptions{})
	if err != nil {
		t.Fatalf("bytes: %v", err)
	}
	reopened, err := Open(data, OpenOptions{})
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	raw, err := reopened.XMP()
	if err != nil || !bytes.Equal(raw, []byte(fullXMPPacket)) {
		t.Fatalf("raw XMP after reopen = %v, err=%v", raw, err)
	}
	if err := reopened.SetXMP([]byte("not xml")); err != nil {
		t.Fatalf("SetXMP malformed: %v", err)
	}
	md, err = reopened.XMPMetadata()
	if err != nil {
		t.Fatalf("malformed XMPMetadata: %v", err)
	}
	if string(md.Raw) != "not xml" || len(md.Warnings) == 0 || md.Warnings[0].Code != XMPWarningMalformed {
		t.Fatalf("malformed metadata = %+v", md)
	}
	oversized := bytes.Repeat([]byte("x"), maxXMPBytes+1024)
	if err := reopened.SetXMP(oversized); err != nil {
		t.Fatalf("SetXMP oversized: %v", err)
	}
	md, err = reopened.XMPMetadata()
	if err != nil {
		t.Fatalf("oversized XMPMetadata: %v", err)
	}
	if !md.Truncated || len(md.Warnings) == 0 || md.Warnings[0].Code != XMPWarningTooLarge {
		t.Fatalf("oversized metadata = truncated:%v warnings:%+v raw:%d", md.Truncated, md.Warnings, len(md.Raw))
	}
	reopened.Catalog()["Metadata"] = pdfcore.Int(7)
	md, err = reopened.XMPMetadata()
	if err != nil {
		t.Fatalf("non-stream XMPMetadata: %v", err)
	}
	if len(md.Warnings) == 0 || md.Warnings[0].Code != XMPWarningDecode {
		t.Fatalf("non-stream warnings = %+v", md.Warnings)
	}
}

func FuzzParseXMP(f *testing.F) {
	f.Add([]byte(fullXMPPacket))
	f.Add([]byte(`<x:xmpmeta/>`))
	f.Add([]byte(`<rdf:Description xmlns:dc="http://purl.org/dc/elements/1.1/" dc:title="t"/>`))
	f.Add([]byte(`<x><y>`))
	f.Add([]byte(`<!DOCTYPE x [<!ENTITY a "b">]><x>&a;</x>`))
	f.Add(bytes.Repeat([]byte("<a>"), maxXMPDepth+2))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		md := ParseXMP(data)
		if len(md.Raw) > maxXMPBytes {
			t.Fatalf("raw exceeds cap: %d", len(md.Raw))
		}
		if !md.Truncated && !bytes.Equal(md.Raw, data) {
			t.Fatal("raw XML mismatch for non-truncated packet")
		}
		for _, warning := range md.Warnings {
			switch warning.Code {
			case XMPWarningMalformed, XMPWarningTooLarge, XMPWarningLimit, XMPWarningDecode:
			default:
				t.Fatalf("unknown warning code %q", warning.Code)
			}
			if len(warning.Message) > maxWarningText {
				t.Fatalf("warning message too long: %d", len(warning.Message))
			}
		}
	})
}
