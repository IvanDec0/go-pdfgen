package pdfsign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	pdffont "github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/internal/pdfdoc"
)

const (
	signatureFilter    = "Adobe.PPKLite"
	signatureSubFilter = "ETSI.CAdES.detached"
	byteRangeWidth     = 12
	byteRangeMaxValue  = 999999999999
)

var contentsMagic = []byte("PDFSIGNPLACEHOLDER")

type preparedSignOptions struct {
	signer           crypto.Signer
	cert             *x509.Certificate
	chain            []*x509.Certificate
	certificateCount int
	digest           crypto.Hash
	digestSpec       digestSpec
	signingTime      time.Time
	fieldName        string
	name             string
	reason           string
	location         string
	contactInfo      string
	appearance       *Appearance
	fontSize         float64
	capacity         int
}

func prepareSignOptions(opts SignOptions) (preparedSignOptions, error) {
	var cfg preparedSignOptions
	if opts.Signer == nil {
		return cfg, fmt.Errorf("%w: Signer is required", ErrInvalidSigner)
	}
	if opts.Certificate == nil {
		return cfg, fmt.Errorf("%w: Certificate is required", ErrInvalidSigner)
	}
	cert := opts.Certificate
	if len(cert.Raw) == 0 || cert.PublicKey == nil || cert.SerialNumber == nil || len(cert.RawIssuer) == 0 {
		return cfg, fmt.Errorf("%w: Certificate is not a usable X.509 certificate", ErrInvalidSigner)
	}
	if cert.KeyUsage != 0 && cert.KeyUsage&(x509.KeyUsageDigitalSignature|x509.KeyUsageContentCommitment) == 0 {
		return cfg, fmt.Errorf("%w: certificate key usage does not allow digital signatures", ErrInvalidSigner)
	}
	signerPub := opts.Signer.Public()
	if signerPub == nil {
		return cfg, fmt.Errorf("%w: signer has no public key", ErrInvalidSigner)
	}
	certPubDER, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil {
		return cfg, fmt.Errorf("%w: unsupported certificate public key: %v", ErrInvalidSigner, err)
	}
	signerPubDER, err := x509.MarshalPKIXPublicKey(signerPub)
	if err != nil {
		return cfg, fmt.Errorf("%w: unsupported signer public key: %v", ErrInvalidSigner, err)
	}
	if !bytes.Equal(certPubDER, signerPubDER) {
		return cfg, fmt.Errorf("%w: signer public key does not match certificate", ErrInvalidSigner)
	}
	switch cert.PublicKey.(type) {
	case *rsa.PublicKey, *ecdsa.PublicKey:
	default:
		return cfg, fmt.Errorf("%w: unsupported public key type %T", ErrInvalidSigner, cert.PublicKey)
	}

	digest := opts.DigestAlgorithm
	if digest == 0 {
		digest = crypto.SHA256
	}
	digestSpec, ok := lookupDigestHash(digest)
	if !ok {
		return cfg, fmt.Errorf("%w: %v", ErrUnsupportedDigest, digest)
	}
	if _, err := newHasher(digest); err != nil {
		return cfg, err
	}

	signingTime := opts.SigningTime
	if signingTime.IsZero() {
		signingTime = time.Now().UTC()
	} else {
		signingTime = signingTime.UTC()
	}

	chain := make([]*x509.Certificate, 0, len(opts.Certificates))
	seenCerts := map[string]bool{string(cert.Raw): true}
	for _, extra := range opts.Certificates {
		if extra == nil || len(extra.Raw) == 0 {
			return cfg, fmt.Errorf("%w: certificate chain contains an invalid certificate", ErrInvalidOptions)
		}
		key := string(extra.Raw)
		if seenCerts[key] {
			continue
		}
		seenCerts[key] = true
		chain = append(chain, extra)
	}

	fieldName := opts.FieldName
	if fieldName != "" && (strings.TrimSpace(fieldName) == "" || strings.ContainsRune(fieldName, 0)) {
		return cfg, fmt.Errorf("%w: invalid field name", ErrInvalidOptions)
	}
	name := opts.Name
	if name == "" {
		name = cert.Subject.CommonName
		if name == "" {
			name = cert.Subject.String()
		}
	}

	fontSize := 9.0
	var appearance *Appearance
	if opts.Appearance != nil {
		copyApp := *opts.Appearance
		if len(opts.Appearance.Lines) > 0 {
			copyApp.Lines = append([]string(nil), opts.Appearance.Lines...)
		}
		appearance = &copyApp
		if appearance.FontSize != 0 {
			if math.IsNaN(appearance.FontSize) || math.IsInf(appearance.FontSize, 0) || appearance.FontSize <= 0 {
				return cfg, fmt.Errorf("%w: appearance font size must be positive", ErrInvalidOptions)
			}
			fontSize = appearance.FontSize
		}
	}

	sigBytes := 512
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		sigBytes = pub.Size()
	case *ecdsa.PublicKey:
		sigBytes = 144
	}
	totalCertBytes := len(cert.Raw)
	for _, c := range chain {
		totalCertBytes += len(c.Raw)
	}
	capacity := 2048 + totalCertBytes + 2*sigBytes
	if capacity < 4096 {
		capacity = 4096
	}

	cfg = preparedSignOptions{
		signer:           opts.Signer,
		cert:             cert,
		chain:            chain,
		certificateCount: len(seenCerts),
		digest:           digest,
		digestSpec:       digestSpec,
		signingTime:      signingTime,
		fieldName:        fieldName,
		name:             name,
		reason:           opts.Reason,
		location:         opts.Location,
		contactInfo:      opts.ContactInfo,
		appearance:       appearance,
		fontSize:         fontSize,
		capacity:         capacity,
	}
	return cfg, nil
}

// Sign signs input with a PAdES B-B detached CMS signature. The returned PDF
// is a full rewrite of input with a new signature field and ByteRange covering
// the whole output except the /Contents hex string.
func Sign(input []byte, opts SignOptions) ([]byte, *SignReport, error) {
	cfg, err := prepareSignOptions(opts)
	if err != nil {
		return nil, nil, err
	}
	capacity := cfg.capacity
	for attempt := 0; attempt < 4; attempt++ {
		out, report, err := buildSignedPDF(input, cfg, capacity)
		if errors.Is(err, ErrSignatureTooLarge) {
			capacity *= 2
			if capacity > 1<<20 {
				return nil, nil, err
			}
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		return out, &report, nil
	}
	return nil, nil, ErrSignatureTooLarge
}

func buildSignedPDF(input []byte, cfg preparedSignOptions, capacity int) ([]byte, SignReport, error) {
	var report SignReport
	doc, err := pdfdoc.Open(input, pdfdoc.OpenOptions{})
	if err != nil {
		if errors.Is(err, pdfcore.ErrEncrypted) || errors.Is(err, pdfcore.ErrWrongPassword) {
			return nil, report, fmt.Errorf("%w: %v", ErrEncrypted, err)
		}
		return nil, report, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
	}
	if doc.Encrypted() {
		return nil, report, ErrEncrypted
	}
	file := doc.File()
	catalog := doc.Catalog()
	if catalog == nil {
		return nil, report, fmt.Errorf("%w: missing catalog", ErrInvalidPDF)
	}

	existingNames, alreadySigned := scanExistingFields(file, catalog)
	if alreadySigned {
		return nil, report, ErrAlreadySigned
	}
	fieldName := cfg.fieldName
	if fieldName == "" {
		for i := 1; ; i++ {
			candidate := fmt.Sprintf("Signature%d", i)
			if !existingNames[candidate] {
				fieldName = candidate
				break
			}
		}
	} else if existingNames[fieldName] {
		return nil, report, fmt.Errorf("%w: field %q already exists", ErrInvalidOptions, fieldName)
	}

	var page *pdfdoc.Page
	visible := false
	hiddenWidget := false
	var appearanceLines []string
	if cfg.appearance == nil && doc.PageCount() > 0 {
		hiddenPage, pageErr := doc.Page(1)
		if pageErr == nil {
			page = hiddenPage
			hiddenWidget = true
		}
	}
	if cfg.appearance != nil {
		pageNumber := cfg.appearance.Page
		if pageNumber < 1 || pageNumber > doc.PageCount() {
			return nil, report, fmt.Errorf("%w: page %d out of range 1-%d", ErrInvalidPage, pageNumber, doc.PageCount())
		}
		page, err = doc.Page(pageNumber)
		if err != nil {
			return nil, report, fmt.Errorf("%w: %v", ErrInvalidPage, err)
		}
		if err := validateAppearanceRect(page, cfg.appearance.Rect); err != nil {
			return nil, report, err
		}
		visible = true
		appearanceLines = buildAppearanceLines(cfg)
	}

	placeholder := make([]byte, capacity)
	copy(placeholder, contentsMagic)
	sigDict := pdfcore.Dict{
		"Type":      pdfcore.Name("Sig"),
		"Filter":    pdfcore.Name(signatureFilter),
		"SubFilter": pdfcore.Name(signatureSubFilter),
		"ByteRange": pdfcore.Array{pdfcore.Int(0), pdfcore.Int(byteRangeMaxValue), pdfcore.Int(byteRangeMaxValue), pdfcore.Int(byteRangeMaxValue)},
		"Contents":  pdfcore.String{Value: placeholder, Hex: true},
		"M":         pdfcore.EncodeTextString(formatPDFSigningDate(cfg.signingTime)),
	}
	if cfg.name != "" {
		sigDict["Name"] = pdfcore.EncodeTextString(cfg.name)
	}
	if cfg.reason != "" {
		sigDict["Reason"] = pdfcore.EncodeTextString(cfg.reason)
	}
	if cfg.location != "" {
		sigDict["Location"] = pdfcore.EncodeTextString(cfg.location)
	}
	if cfg.contactInfo != "" {
		sigDict["ContactInfo"] = pdfcore.EncodeTextString(cfg.contactInfo)
	}
	sigRef := file.AddObject(sigDict)

	var appearanceRef pdfcore.Ref
	if visible {
		appearance := buildSignatureAppearance(cfg, cfg.appearance.Rect, appearanceLines)
		appearanceRef = file.AddObject(appearance)
	}

	fieldDict := pdfcore.Dict{
		"FT": pdfcore.Name("Sig"),
		"T":  pdfcore.EncodeTextString(fieldName),
		"V":  sigRef,
	}
	if visible {
		fieldDict["Type"] = pdfcore.Name("Annot")
		fieldDict["Subtype"] = pdfcore.Name("Widget")
		fieldDict["Rect"] = cfg.appearance.Rect.array()
		fieldDict["P"] = page.Ref
		fieldDict["F"] = pdfcore.Int(132) // Print + Locked
		fieldDict["AP"] = pdfcore.Dict{"N": appearanceRef}
	} else if hiddenWidget && page != nil {
		fieldDict["Type"] = pdfcore.Name("Annot")
		fieldDict["Subtype"] = pdfcore.Name("Widget")
		fieldDict["Rect"] = pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Int(1), pdfcore.Int(1)}
		fieldDict["P"] = page.Ref
		fieldDict["F"] = pdfcore.Int(2) // Hidden
	}
	fieldRef := file.AddObject(fieldDict)

	if err := attachSignatureField(file, catalog, fieldRef); err != nil {
		return nil, report, err
	}
	if (visible || (hiddenWidget && page != nil)) && page != nil {
		if err := appendPageAnnotation(file, page, fieldRef); err != nil {
			return nil, report, err
		}
	}

	out, err := doc.Bytes(pdfdoc.SaveOptions{})
	if err != nil {
		return nil, report, fmt.Errorf("%w: %v", ErrInvalidPDF, err)
	}

	marker := fmt.Sprintf("/ByteRange [0 %d %d %d]", byteRangeMaxValue, byteRangeMaxValue, byteRangeMaxValue)
	if bytes.Count(out, []byte(marker)) != 1 {
		return nil, report, errors.New("pdfsign: could not locate ByteRange placeholder in output")
	}
	markerIdx := bytes.Index(out, []byte(marker))
	var numberOffsets []int
	searchFrom := 0
	needle := fmt.Sprintf("%d", byteRangeMaxValue)
	for {
		rel := strings.Index(marker[searchFrom:], needle)
		if rel < 0 {
			break
		}
		numberOffsets = append(numberOffsets, markerIdx+searchFrom+rel)
		searchFrom += rel + len(needle)
	}
	if len(numberOffsets) != 3 {
		return nil, report, errors.New("pdfsign: invalid ByteRange placeholder layout")
	}

	magicHex := strings.ToUpper(hex.EncodeToString(contentsMagic))
	if bytes.Count(out, []byte(magicHex)) != 1 {
		return nil, report, errors.New("pdfsign: could not locate Contents placeholder in output")
	}
	magicIdx := bytes.Index(out, []byte(magicHex))
	contentsStart := magicIdx - 1
	contentsEnd := contentsStart + 1 + 2*capacity
	if contentsStart < 0 || contentsEnd >= len(out) || out[contentsStart] != '<' || out[contentsEnd] != '>' {
		return nil, report, errors.New("pdfsign: invalid Contents placeholder layout")
	}
	gapStart := contentsStart
	gapEnd := contentsEnd + 1

	byteRange := [4]int{0, gapStart, gapEnd, len(out) - gapEnd}
	for i := 0; i < 3; i++ {
		value := byteRange[i+1]
		if value < 0 || value > byteRangeMaxValue {
			return nil, report, fmt.Errorf("%w: ByteRange offset exceeds placeholder width", ErrInvalidOptions)
		}
		text := fmt.Sprintf("%*d", byteRangeWidth, value)
		if len(text) != byteRangeWidth {
			return nil, report, errors.New("pdfsign: ByteRange placeholder overflow")
		}
		copy(out[numberOffsets[i]:numberOffsets[i]+byteRangeWidth], text)
	}

	contentDigest, err := hashParts(cfg.digest, out[:gapStart], out[gapEnd:])
	if err != nil {
		return nil, report, err
	}
	cmsBytes, err := buildCMSSignedData(cmsSignOptions{
		DigestAlgorithm: cfg.digest,
		Certificate:     cfg.cert,
		Certificates:    cfg.chain,
		Signer:          cfg.signer,
		SigningTime:     cfg.signingTime,
		ContentDigest:   contentDigest,
	})
	if err != nil {
		return nil, report, err
	}
	if len(cmsBytes) > capacity {
		return nil, report, fmt.Errorf("%w: CMS is %d bytes, placeholder is %d bytes", ErrSignatureTooLarge, len(cmsBytes), capacity)
	}
	padded := make([]byte, capacity)
	copy(padded, cmsBytes)
	encoded := strings.ToUpper(hex.EncodeToString(padded))
	copy(out[contentsStart+1:contentsStart+1+2*capacity], encoded)

	serial := ""
	if cfg.cert.SerialNumber != nil {
		serial = strings.ToUpper(cfg.cert.SerialNumber.Text(16))
	}
	pageNumber := 0
	if page != nil {
		pageNumber = page.Index
	}
	report = SignReport{
		FieldName:        fieldName,
		Page:             pageNumber,
		Visible:          visible,
		Filter:           signatureFilter,
		SubFilter:        signatureSubFilter,
		DigestAlgorithm:  cfg.digestSpec.name,
		SigningTime:      cfg.signingTime,
		ByteRange:        []int{byteRange[0], byteRange[1], byteRange[2], byteRange[3]},
		ContentsCapacity: capacity,
		CMSSize:          len(cmsBytes),
		CertificateCount: cfg.certificateCount,
		SignerSubject:    cfg.cert.Subject.String(),
		SignerIssuer:     cfg.cert.Issuer.String(),
		SerialNumber:     serial,
	}
	return out, report, nil
}

func (r Rect) array() pdfcore.Array {
	return pdfcore.Array{pdfcore.Real(r.X1), pdfcore.Real(r.Y1), pdfcore.Real(r.X2), pdfcore.Real(r.Y2)}
}

func formatPDFSigningDate(t time.Time) string {
	return "D:" + t.UTC().Format("20060102150405") + "+00'00'"
}

func validateAppearanceRect(page *pdfdoc.Page, rect Rect) error {
	if math.IsNaN(rect.X1) || math.IsNaN(rect.Y1) || math.IsNaN(rect.X2) || math.IsNaN(rect.Y2) ||
		math.IsInf(rect.X1, 0) || math.IsInf(rect.Y1, 0) || math.IsInf(rect.X2, 0) || math.IsInf(rect.Y2, 0) {
		return fmt.Errorf("%w: rectangle coordinates must be finite", ErrInvalidRect)
	}
	if rect.X2 <= rect.X1 || rect.Y2 <= rect.Y1 {
		return fmt.Errorf("%w: rectangle must have positive width and height", ErrInvalidRect)
	}
	minX, maxX := page.MediaBox.X1, page.MediaBox.X2
	if minX > maxX {
		minX, maxX = maxX, minX
	}
	minY, maxY := page.MediaBox.Y1, page.MediaBox.Y2
	if minY > maxY {
		minY, maxY = maxY, minY
	}
	const eps = 1e-6
	if rect.X1 < minX-eps || rect.Y1 < minY-eps || rect.X2 > maxX+eps || rect.Y2 > maxY+eps {
		return fmt.Errorf("%w: rectangle is outside the page MediaBox", ErrInvalidRect)
	}
	return nil
}

func buildAppearanceLines(cfg preparedSignOptions) []string {
	if cfg.appearance != nil && len(cfg.appearance.Lines) > 0 {
		out := make([]string, 0, len(cfg.appearance.Lines))
		for _, line := range cfg.appearance.Lines {
			out = append(out, sanitizeLine(line))
		}
		return out
	}
	name := cfg.name
	if name == "" {
		name = cfg.cert.Subject.CommonName
	}
	lines := []string{"Signed by: " + strings.TrimSpace(name)}
	lines = append(lines, "Date: "+cfg.signingTime.UTC().Format("2006-01-02 15:04:05 UTC"))
	if cfg.reason != "" {
		lines = append(lines, "Reason: "+cfg.reason)
	}
	if cfg.location != "" {
		lines = append(lines, "Location: "+cfg.location)
	}
	return lines
}

func sanitizeLine(line string) string {
	replacer := strings.NewReplacer("\r", " ", "\n", " ", "\t", " ")
	return strings.TrimSpace(replacer.Replace(line))
}

func buildSignatureAppearance(cfg preparedSignOptions, rect Rect, lines []string) *pdfcore.Stream {
	width := rect.Width()
	height := rect.Height()
	pad := 3.0
	if width < 12 || height < 12 {
		pad = 1.0
	}
	innerW := width - 2*pad
	innerH := height - 2*pad
	if innerW < 1 {
		innerW = 1
	}
	if innerH < 1 {
		innerH = 1
	}
	n := len(lines)
	fontSize := cfg.fontSize
	if n > 0 {
		lineH := innerH / float64(n)
		if maxByHeight := lineH * 0.8; fontSize > maxByHeight {
			fontSize = maxByHeight
		}
		maxWidth := 0.0
		for _, line := range lines {
			if w := measureHelvetica(line, fontSize); w > maxWidth {
				maxWidth = w
			}
		}
		if maxWidth > innerW && maxWidth > 0 {
			fontSize *= innerW / maxWidth
		}
	}
	if fontSize < 1 {
		fontSize = 1
	}
	if fontSize > 72 {
		fontSize = 72
	}
	lineH := innerH / float64(maxInt(n, 1))

	var content strings.Builder
	content.WriteString(fmt.Sprintf("q 0.96 0.96 0.96 rg 0 0 %s %s re f 0.35 0.35 0.35 RG 0.8 w 0.4 0.4 %s %s re S Q\n",
		pdfcore.FormatReal(width), pdfcore.FormatReal(height),
		pdfcore.FormatReal(math.Max(width-0.8, 0)), pdfcore.FormatReal(math.Max(height-0.8, 0))))
	for i, line := range lines {
		y := height - pad - fontSize - float64(i)*lineH
		if y < 0 {
			y = 0
		}
		encoded := winAnsiLiteral(line)
		content.WriteString(fmt.Sprintf("BT /Helvetica %s Tf 0.1 0.1 0.1 rg 1 0 0 1 %s %s Tm %s Tj ET\n",
			pdfcore.FormatReal(fontSize), pdfcore.FormatReal(pad), pdfcore.FormatReal(y), encoded))
	}
	return &pdfcore.Stream{
		Dict: pdfcore.Dict{
			"Type":     pdfcore.Name("XObject"),
			"Subtype":  pdfcore.Name("Form"),
			"FormType": pdfcore.Int(1),
			"BBox":     pdfcore.Array{pdfcore.Int(0), pdfcore.Int(0), pdfcore.Real(width), pdfcore.Real(height)},
			"Resources": pdfcore.Dict{
				"Font": pdfcore.Dict{
					"Helvetica": pdfcore.Dict{
						"Type":     pdfcore.Name("Font"),
						"Subtype":  pdfcore.Name("Type1"),
						"BaseFont": pdfcore.Name("Helvetica"),
						"Encoding": pdfcore.Name("WinAnsiEncoding"),
					},
				},
			},
		},
		Data: []byte(content.String()),
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func measureHelvetica(text string, fontSize float64) float64 {
	if face, ok := pdffont.CoreFaceFor("Helvetica", ""); ok {
		return float64(face.Width(text)) / 1000 * fontSize
	}
	return float64(len(text)) * fontSize * 0.5
}

func winAnsiLiteral(text string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range text {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case r >= 0xa0 && r <= 0xff:
			b.WriteByte(byte(r))
		default:
			b.WriteByte('?')
		}
	}
	b.WriteByte(')')
	return b.String()
}

func scanExistingFields(file *pdfcore.File, catalog pdfcore.Dict) (map[string]bool, bool) {
	names := make(map[string]bool)
	signed := false
	if file == nil {
		return names, false
	}
	for _, num := range file.ObjectNumbers() {
		obj, err := file.GetObject(num)
		if err != nil {
			continue
		}
		dict, ok := obj.(pdfcore.Dict)
		if !ok {
			continue
		}
		if isSignatureObject(dict) {
			signed = true
		}
	}
	if acroObj, ok := catalog.Get("AcroForm"); ok {
		if resolved, err := file.Resolve(acroObj); err == nil {
			if acro, ok := resolved.(pdfcore.Dict); ok {
				if fieldsObj, ok := acro.Get("Fields"); ok {
					if fields, err := file.Resolve(fieldsObj); err == nil {
						if arr, ok := fields.(pdfcore.Array); ok {
							stack := make(map[int]bool)
							for _, field := range arr {
								scanFieldNode(file, field, "", "", names, &signed, stack, 0)
							}
						}
					}
				}
			}
		}
	}
	return names, signed
}

func isSignatureObject(dict pdfcore.Dict) bool {
	if typ, ok := dict.NameValue("Type"); ok && typ == "Sig" {
		return true
	}
	if _, ok := dict.Get("ByteRange"); ok {
		if _, ok := dict.Get("Contents"); ok {
			return true
		}
	}
	return false
}

func scanFieldNode(file *pdfcore.File, obj pdfcore.Object, parentName, inheritedFT string, names map[string]bool, signed *bool, stack map[int]bool, depth int) {
	if depth > 64 || obj == nil {
		return
	}
	if r, ok := obj.(pdfcore.Ref); ok {
		if stack[r.Num] {
			return
		}
		stack[r.Num] = true
		defer delete(stack, r.Num)
	}
	resolved, err := file.Resolve(obj)
	if err != nil {
		return
	}
	dict, ok := resolved.(pdfcore.Dict)
	if !ok {
		return
	}
	if isSignatureObject(dict) {
		*signed = true
	}
	name := parentName
	if partial, ok := dict.TextValue("T"); ok && partial != "" {
		if parentName == "" {
			name = partial
		} else {
			name = parentName + "." + partial
		}
	}
	ft := inheritedFT
	if value, ok := dict.NameValue("FT"); ok && value != "" {
		ft = value
	}
	if ft == "Sig" {
		if v, ok := dict.Get("V"); ok && !pdfcore.IsNull(v) {
			*signed = true
		}
	}
	if name != "" {
		names[name] = true
	}
	kidsObj, ok := dict.Get("Kids")
	if !ok {
		return
	}
	resolvedKids, err := file.Resolve(kidsObj)
	if err != nil {
		return
	}
	kids, ok := resolvedKids.(pdfcore.Array)
	if !ok {
		return
	}
	for _, kid := range kids {
		scanFieldNode(file, kid, name, ft, names, signed, stack, depth+1)
	}
}

func attachSignatureField(file *pdfcore.File, catalog pdfcore.Dict, fieldRef pdfcore.Ref) error {
	var acro pdfcore.Dict
	var acroRef *pdfcore.Ref
	if obj, ok := catalog.Get("AcroForm"); ok && !pdfcore.IsNull(obj) {
		if ref, isRef := obj.(pdfcore.Ref); isRef {
			refCopy := ref
			resolved, err := file.Resolve(ref)
			if err != nil {
				return fmt.Errorf("%w: AcroForm: %v", ErrInvalidPDF, err)
			}
			dict, ok := resolved.(pdfcore.Dict)
			if !ok {
				return fmt.Errorf("%w: AcroForm is not a dictionary", ErrInvalidPDF)
			}
			acro = dict
			acroRef = &refCopy
		} else if dict, ok := obj.(pdfcore.Dict); ok {
			acro = dict
		} else {
			return fmt.Errorf("%w: AcroForm is not a dictionary", ErrInvalidPDF)
		}
	} else {
		acro = make(pdfcore.Dict)
		ref := file.AddObject(acro)
		catalog["AcroForm"] = ref
		acroRef = &ref
	}
	if acro == nil {
		return fmt.Errorf("%w: AcroForm is nil", ErrInvalidPDF)
	}

	var fields pdfcore.Array
	var fieldsRef *pdfcore.Ref
	if fieldsObj, ok := acro.Get("Fields"); ok && !pdfcore.IsNull(fieldsObj) {
		if ref, isRef := fieldsObj.(pdfcore.Ref); isRef {
			resolved, err := file.Resolve(ref)
			if err != nil {
				return fmt.Errorf("%w: AcroForm Fields: %v", ErrInvalidPDF, err)
			}
			arr, ok := resolved.(pdfcore.Array)
			if !ok {
				return fmt.Errorf("%w: AcroForm Fields is not an array", ErrInvalidPDF)
			}
			refCopy := ref
			fields = arr
			fieldsRef = &refCopy
		} else if arr, ok := fieldsObj.(pdfcore.Array); ok {
			fields = arr
		} else {
			return fmt.Errorf("%w: AcroForm Fields is not an array", ErrInvalidPDF)
		}
	}
	newFields := make(pdfcore.Array, 0, len(fields)+1)
	newFields = append(newFields, fields...)
	newFields = append(newFields, fieldRef)
	if fieldsRef != nil {
		file.SetObject(fieldsRef.Num, newFields)
	} else {
		acro["Fields"] = newFields
	}
	acro["SigFlags"] = pdfcore.Int(3)
	if acroRef != nil {
		file.SetObject(acroRef.Num, acro)
	}
	if rootRef, ok := file.Trailer()["Root"].(pdfcore.Ref); ok {
		file.SetObject(rootRef.Num, catalog)
	}
	return nil
}

func appendPageAnnotation(file *pdfcore.File, page *pdfdoc.Page, annotRef pdfcore.Ref) error {
	var existing pdfcore.Array
	var annotsRef *pdfcore.Ref
	if obj, ok := page.Dict.Get("Annots"); ok && !pdfcore.IsNull(obj) {
		if ref, isRef := obj.(pdfcore.Ref); isRef {
			resolved, err := file.Resolve(ref)
			if err != nil {
				return fmt.Errorf("%w: page Annots: %v", ErrInvalidPDF, err)
			}
			arr, ok := resolved.(pdfcore.Array)
			if !ok {
				return fmt.Errorf("%w: page Annots is not an array", ErrInvalidPDF)
			}
			refCopy := ref
			existing = arr
			annotsRef = &refCopy
		} else if arr, ok := obj.(pdfcore.Array); ok {
			existing = arr
		} else {
			return fmt.Errorf("%w: page Annots is not an array", ErrInvalidPDF)
		}
	}
	updated := make(pdfcore.Array, 0, len(existing)+1)
	updated = append(updated, existing...)
	updated = append(updated, annotRef)
	if annotsRef != nil {
		file.SetObject(annotsRef.Num, updated)
	} else {
		page.Dict["Annots"] = updated
		file.SetObject(page.Ref.Num, page.Dict)
	}
	return nil
}
