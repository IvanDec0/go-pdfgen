package pdfdoc

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

const (
	maxXMPBytes     = 1 << 20
	maxXMPNodes     = 50_000
	maxXMPDepth     = 64
	maxXMPListItems = 1024
	maxWarningText  = 240
)

const (
	rdfNamespace    = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	dcNamespace     = "http://purl.org/dc/elements/1.1/"
	pdfNamespace    = "http://ns.adobe.com/pdf/1.3/"
	xmpNamespace    = "http://ns.adobe.com/xap/1.0/"
	pdfaidNamespace = "http://www.aiim.org/pdfa/ns/id/"
)

// XMPWarningCode identifies the kind of warning produced while reading XMP
// metadata.
type XMPWarningCode string

const (
	// XMPWarningMalformed reports that the XMP packet is not well-formed XML
	// or is empty.
	XMPWarningMalformed XMPWarningCode = "malformed-xml"
	// XMPWarningTooLarge reports that the XMP packet exceeds the inspection
	// size limit.
	XMPWarningTooLarge XMPWarningCode = "too-large"
	// XMPWarningLimit reports that parsing stopped at the structural limit
	// (element count or nesting depth).
	XMPWarningLimit XMPWarningCode = "limit-exceeded"
	// XMPWarningDecode reports that the catalog metadata object could not be
	// resolved or decoded as a stream.
	XMPWarningDecode XMPWarningCode = "decode-error"
)

// XMPWarning is a structured warning produced while reading XMP metadata.
type XMPWarning struct {
	Code    XMPWarningCode
	Message string
}

// XMPMetadata is the parsed subset of an XMP metadata packet together with
// the original XML bytes and structured warnings. Text fields are trimmed;
// lists contain non-empty values in document order without duplicates.
type XMPMetadata struct {
	// Raw is the original XMP XML packet. For a packet larger than the parser
	// limit it contains at most the limit prefix and Truncated is true. For a
	// compressed stream that exceeds the decode limit Raw is nil.
	Raw []byte
	// Title is dc:title, preferring the xml:lang="x-default" alternative.
	Title string
	// Creator is dc:creator in document order.
	Creator []string
	// Description is dc:description, preferring xml:lang="x-default".
	Description string
	// Subject is dc:subject in document order.
	Subject []string
	// Producer is pdf:Producer.
	Producer string
	// Keywords is pdf:Keywords.
	Keywords string
	// CreatorTool is xmp:CreatorTool.
	CreatorTool string
	// CreateDate is xmp:CreateDate.
	CreateDate string
	// ModifyDate is xmp:ModifyDate.
	ModifyDate string
	// PDFAPart is pdfaid:part when the packet claims PDF/A conformance.
	PDFAPart string
	// PDFAConformance is pdfaid:conformance (for example "B", "U" or "A").
	PDFAConformance string
	// Truncated reports that the XMP packet exceeded the parser size limit.
	Truncated bool
	// Warnings lists malformed input, size limits and decoding problems.
	Warnings []XMPWarning
}

// ParseXMP parses an XMP metadata packet into its common fields and PDF/A
// claim while preserving the raw XML. Parsing is bounded to 1 MiB, 50,000
// elements and a nesting depth of 64. Malformed or oversized packets do not
// fail: the returned value carries Raw when available and structured Warnings.
func ParseXMP(raw []byte) XMPMetadata {
	return parseXMPPacket(raw)
}

func parseXMPPacket(raw []byte) XMPMetadata {
	meta := XMPMetadata{}
	if len(raw) > maxXMPBytes {
		meta.Raw = append([]byte(nil), raw[:maxXMPBytes]...)
		meta.Truncated = true
		meta.Warnings = append(meta.Warnings, XMPWarning{
			Code:    XMPWarningTooLarge,
			Message: fmt.Sprintf("XMP packet exceeds %d bytes", maxXMPBytes),
		})
		return meta
	}
	meta.Raw = append([]byte(nil), raw...)
	if len(bytes.TrimSpace(raw)) == 0 {
		meta.Warnings = append(meta.Warnings, XMPWarning{
			Code:    XMPWarningMalformed,
			Message: "empty XMP packet",
		})
		return meta
	}
	root, warnings := parseXMPTree(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	meta.Warnings = append(meta.Warnings, warnings...)
	if root != nil {
		budget := maxXMPListItems
		extractXMP(root, &meta, &budget)
	}
	return meta
}

// XMPMetadata reads and parses the catalog XMP metadata packet. Missing
// metadata returns a zero value without error. Malformed XML, oversized
// packets and stream decoding failures are reported in Warnings instead of
// failing the call. Only a nil document returns an error.
func (d *Document) XMPMetadata() (XMPMetadata, error) {
	if d == nil || d.file == nil {
		return XMPMetadata{}, fmt.Errorf("%w: nil document", ErrInvalidDocument)
	}
	obj, ok := d.catalog.Get("Metadata")
	if !ok {
		return XMPMetadata{}, nil
	}
	resolved, err := d.file.Resolve(obj)
	if err != nil {
		return XMPMetadata{Warnings: []XMPWarning{{
			Code:    XMPWarningDecode,
			Message: truncateWarningText("resolve metadata: " + err.Error()),
		}}}, nil
	}
	stream, ok := resolved.(*pdfcore.Stream)
	if !ok || stream == nil {
		return XMPMetadata{Warnings: []XMPWarning{{
			Code:    XMPWarningDecode,
			Message: "catalog Metadata is not a stream",
		}}}, nil
	}
	data, err := d.file.DecodeStreamLimit(stream, maxXMPBytes)
	if err != nil {
		if errors.Is(err, pdfcore.ErrStreamLimit) {
			return XMPMetadata{
				Truncated: true,
				Warnings: []XMPWarning{{
					Code:    XMPWarningTooLarge,
					Message: fmt.Sprintf("XMP packet exceeds %d bytes", maxXMPBytes),
				}},
			}, nil
		}
		return XMPMetadata{Warnings: []XMPWarning{{
			Code:    XMPWarningDecode,
			Message: truncateWarningText(err.Error()),
		}}}, nil
	}
	return parseXMPPacket(data), nil
}

type xmpNode struct {
	name     xml.Name
	attrs    []xml.Attr
	text     strings.Builder
	children []*xmpNode
}

func parseXMPTree(raw []byte) (*xmpNode, []XMPWarning) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = true
	// Never configure custom entity expansion: only the five predefined XML
	// entities are accepted and DTD entity declarations are ignored.
	dec.Entity = nil
	var warnings []XMPWarning
	var root *xmpNode
	var stack []*xmpNode
	nodes := 0
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			warnings = append(warnings, XMPWarning{
				Code:    XMPWarningMalformed,
				Message: truncateWarningText(err.Error()),
			})
			break
		}
		switch t := token.(type) {
		case xml.StartElement:
			if len(stack) >= maxXMPDepth {
				warnings = append(warnings, XMPWarning{
					Code:    XMPWarningLimit,
					Message: fmt.Sprintf("XMP nesting exceeds %d elements", maxXMPDepth),
				})
				return root, warnings
			}
			if nodes >= maxXMPNodes {
				warnings = append(warnings, XMPWarning{
					Code:    XMPWarningLimit,
					Message: fmt.Sprintf("XMP packet exceeds %d elements", maxXMPNodes),
				})
				return root, warnings
			}
			node := &xmpNode{name: t.Name, attrs: append([]xml.Attr(nil), t.Attr...)}
			if len(stack) == 0 {
				if root == nil {
					root = node
				} else {
					root.children = append(root.children, node)
				}
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, node)
			}
			stack = append(stack, node)
			nodes++
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(t)
			}
		case xml.Directive:
			// DTD declarations are intentionally ignored. encoding/xml never
			// resolves external entities and custom entity references fail.
		}
	}
	if root == nil && len(warnings) == 0 {
		warnings = append(warnings, XMPWarning{
			Code:    XMPWarningMalformed,
			Message: "XMP packet has no XML root element",
		})
	}
	return root, warnings
}

func canonicalXMPNamespace(space string) string {
	switch space {
	case dcNamespace, "dc":
		return "dc"
	case pdfNamespace, "pdf":
		return "pdf"
	case xmpNamespace, "xmp", "xap":
		return "xmp"
	case pdfaidNamespace, "pdfaid":
		return "pdfaid"
	default:
		return ""
	}
}

type xmpFieldKind int

const (
	xmpFieldScalar xmpFieldKind = iota
	xmpFieldAlt
	xmpFieldList
)

func xmpFieldInfo(ns, local string) (xmpFieldKind, bool) {
	switch ns + ":" + local {
	case "dc:title", "dc:description":
		return xmpFieldAlt, true
	case "dc:creator", "dc:subject":
		return xmpFieldList, true
	case "pdf:Producer", "pdf:Keywords",
		"xmp:CreatorTool", "xmp:CreateDate", "xmp:ModifyDate",
		"pdfaid:part", "pdfaid:conformance":
		return xmpFieldScalar, true
	default:
		return xmpFieldScalar, false
	}
}

func extractXMP(root *xmpNode, meta *XMPMetadata, budget *int) {
	var walk func(node *xmpNode, depth int)
	walk = func(node *xmpNode, depth int) {
		if node == nil || depth > maxXMPDepth || *budget <= 0 {
			return
		}
		for _, attr := range node.attrs {
			ns := canonicalXMPNamespace(attr.Name.Space)
			if ns == "" {
				continue
			}
			kind, ok := xmpFieldInfo(ns, attr.Name.Local)
			if !ok {
				continue
			}
			value := strings.TrimSpace(attr.Value)
			if value == "" {
				continue
			}
			switch kind {
			case xmpFieldList:
				applyXMPList(meta, ns, attr.Name.Local, []string{value})
			default:
				applyXMPScalar(meta, ns, attr.Name.Local, value)
			}
		}
		ns := canonicalXMPNamespace(node.name.Space)
		if kind, ok := xmpFieldInfo(ns, node.name.Local); ok {
			switch kind {
			case xmpFieldAlt:
				applyXMPScalar(meta, ns, node.name.Local, xmpAltText(node, budget))
			case xmpFieldList:
				applyXMPList(meta, ns, node.name.Local, xmpListTexts(node, budget))
			default:
				applyXMPScalar(meta, ns, node.name.Local, xmpScalarText(node, budget))
			}
			return
		}
		for _, child := range node.children {
			walk(child, depth+1)
		}
	}
	walk(root, 0)
}

func applyXMPScalar(meta *XMPMetadata, ns, local, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	set := func(dst *string) {
		if *dst == "" {
			*dst = value
		}
	}
	switch ns + ":" + local {
	case "dc:title":
		set(&meta.Title)
	case "dc:description":
		set(&meta.Description)
	case "pdf:Producer":
		set(&meta.Producer)
	case "pdf:Keywords":
		set(&meta.Keywords)
	case "xmp:CreatorTool":
		set(&meta.CreatorTool)
	case "xmp:CreateDate":
		set(&meta.CreateDate)
	case "xmp:ModifyDate":
		set(&meta.ModifyDate)
	case "pdfaid:part":
		set(&meta.PDFAPart)
	case "pdfaid:conformance":
		set(&meta.PDFAConformance)
	}
}

func applyXMPList(meta *XMPMetadata, ns, local string, values []string) {
	var dst *[]string
	switch ns + ":" + local {
	case "dc:creator":
		dst = &meta.Creator
	case "dc:subject":
		dst = &meta.Subject
	default:
		return
	}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || containsString(*dst, value) {
			continue
		}
		*dst = append(*dst, value)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

type xmpListItem struct {
	lang string
	text string
}

func isXMPRDFNamespace(space string) bool {
	return space == rdfNamespace || space == "rdf" || space == ""
}

func xmpItems(node *xmpNode, budget *int) []xmpListItem {
	var items []xmpListItem
	var walk func(current *xmpNode, depth int)
	walk = func(current *xmpNode, depth int) {
		if current == nil || depth > maxXMPDepth || len(items) >= maxXMPListItems || *budget <= 0 {
			return
		}
		for _, child := range current.children {
			if len(items) >= maxXMPListItems || *budget <= 0 {
				return
			}
			if child.name.Local == "li" && isXMPRDFNamespace(child.name.Space) {
				lang := ""
				for _, attr := range child.attrs {
					if attr.Name.Local == "lang" {
						lang = attr.Value
						break
					}
				}
				items = append(items, xmpListItem{
					lang: lang,
					text: strings.TrimSpace(xmpNodeText(child, 0)),
				})
				*budget = *budget - 1
				continue
			}
			if isXMPRDFNamespace(child.name.Space) {
				walk(child, depth+1)
			}
		}
	}
	walk(node, 0)
	return items
}

func xmpAltText(node *xmpNode, budget *int) string {
	items := xmpItems(node, budget)
	for _, item := range items {
		if strings.EqualFold(item.lang, "x-default") && item.text != "" {
			return item.text
		}
	}
	for _, item := range items {
		if item.text != "" {
			return item.text
		}
	}
	return strings.TrimSpace(node.text.String())
}

func xmpListTexts(node *xmpNode, budget *int) []string {
	items := xmpItems(node, budget)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.text != "" {
			out = append(out, item.text)
		}
	}
	if len(out) == 0 {
		if text := strings.TrimSpace(node.text.String()); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func xmpScalarText(node *xmpNode, budget *int) string {
	if text := strings.TrimSpace(node.text.String()); text != "" {
		return text
	}
	items := xmpItems(node, budget)
	for _, item := range items {
		if item.text != "" {
			return item.text
		}
	}
	return ""
}

func xmpNodeText(node *xmpNode, depth int) string {
	if node == nil || depth > maxXMPDepth {
		return ""
	}
	var b strings.Builder
	b.WriteString(node.text.String())
	for _, child := range node.children {
		b.WriteString(xmpNodeText(child, depth+1))
	}
	return b.String()
}

func truncateWarningText(message string) string {
	if len(message) <= maxWarningText {
		return message
	}
	return message[:maxWarningText]
}
