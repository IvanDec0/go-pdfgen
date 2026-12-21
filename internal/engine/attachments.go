package engine

import (
	"fmt"
	"sort"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/pdfobj"
)

// AddAttachment embeds a file at document level. The file name must be
// non-empty and unique among attachments; the data slice is copied.
func (d *Document) AddAttachment(att core.Attachment) error {
	if !d.ready("attachment") {
		return d.err
	}
	name := strings.TrimSpace(att.Name)
	if name == "" {
		return d.fail("attachment", "attachment name is required", core.ErrInvalidOption)
	}
	for _, existing := range d.attachments {
		if existing.Name == name {
			return d.fail("attachment", fmt.Sprintf("attachment %q already exists", name), core.ErrInvalidOption)
		}
	}
	att.Name = name
	att.Data = append([]byte(nil), att.Data...)
	d.attachments = append(d.attachments, att)
	return nil
}

// AttachFile embeds data under name with no description or MIME type.
func (d *Document) AttachFile(name string, data []byte) error {
	return d.AddAttachment(core.Attachment{Name: name, Data: data})
}

// writeAttachments serializes all embedded files and returns the root of the
// /EmbeddedFiles name tree, or zero when no attachments exist.
func (d *Document) writeAttachments(b *pdfobj.Builder) (pdfobj.Ref, error) {
	if len(d.attachments) == 0 {
		return 0, nil
	}
	type attachmentEntry struct {
		name string
		ref  pdfobj.Ref
	}
	entries := make([]attachmentEntry, 0, len(d.attachments))
	modDate := formatPDFDate(d.modDate)
	for _, att := range d.attachments {
		streamRef := b.Reserve()
		dict := fmt.Sprintf("/Type /EmbeddedFile /Params << /Size %d /ModDate %s >>",
			len(att.Data), pdfobj.TextString(modDate))
		if mime := strings.TrimSpace(att.MIMEType); mime != "" {
			dict += " /Subtype /" + pdfobj.EscapeName(mime)
		}
		b.SetStream(streamRef, dict, att.Data)

		fsRef := b.Reserve()
		var body strings.Builder
		fmt.Fprintf(&body, "<< /Type /Filespec /F %s /UF %s", pdfobj.TextString(att.Name), pdfobj.TextString(att.Name))
		if desc := strings.TrimSpace(att.Description); desc != "" {
			fmt.Fprintf(&body, " /Desc %s", pdfobj.TextString(desc))
		}
		fmt.Fprintf(&body, " /EF << /F %s >> >>", streamRef)
		b.SetObject(fsRef, body.String())
		entries = append(entries, attachmentEntry{name: att.Name, ref: fsRef})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	treeRef := b.Reserve()
	var tree strings.Builder
	tree.WriteString("<< /Names [")
	for i, e := range entries {
		if i > 0 {
			tree.WriteByte(' ')
		}
		fmt.Fprintf(&tree, "%s %s", pdfobj.TextString(e.name), e.ref)
	}
	tree.WriteString("] >>")
	b.SetObject(treeRef, tree.String())
	return treeRef, nil
}
