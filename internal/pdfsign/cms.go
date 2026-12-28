package pdfsign

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"time"
)

var (
	oidData                    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 1}
	oidSignedData              = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 7, 2}
	oidContentType             = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 3}
	oidMessageDigest           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 4}
	oidSigningTime             = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 5}
	oidSigningCertificateV2    = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 9, 16, 2, 47}
	oidSHA256                  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}
	oidSHA384                  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 2}
	oidSHA512                  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 3}
	oidRSAEncryption           = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 1}
	oidSHA256WithRSAEncryption = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 11}
	oidSHA384WithRSAEncryption = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 12}
	oidSHA512WithRSAEncryption = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 1, 13}
	oidECDSAWithSHA256         = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 2}
	oidECDSAWithSHA384         = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 3}
	oidECDSAWithSHA512         = asn1.ObjectIdentifier{1, 2, 840, 10045, 4, 3, 4}
)

type digestSpec struct {
	hash crypto.Hash
	oid  asn1.ObjectIdentifier
	name string
}

var digestSpecs = []digestSpec{
	{crypto.SHA256, oidSHA256, "SHA-256"},
	{crypto.SHA384, oidSHA384, "SHA-384"},
	{crypto.SHA512, oidSHA512, "SHA-512"},
}

func lookupDigestHash(h crypto.Hash) (digestSpec, bool) {
	for _, spec := range digestSpecs {
		if spec.hash == h {
			return spec, true
		}
	}
	return digestSpec{}, false
}

func lookupDigestOID(oid asn1.ObjectIdentifier) (digestSpec, bool) {
	for _, spec := range digestSpecs {
		if oid.Equal(spec.oid) {
			return spec, true
		}
	}
	return digestSpec{}, false
}

func digestSpecByHash(h crypto.Hash) (digestSpec, error) {
	spec, ok := lookupDigestHash(h)
	if !ok {
		return digestSpec{}, fmt.Errorf("%w: %v", ErrUnsupportedDigest, h)
	}
	return spec, nil
}

func newHasher(h crypto.Hash) (hash.Hash, error) {
	switch h {
	case crypto.SHA256:
		return sha256.New(), nil
	case crypto.SHA384:
		return sha512.New384(), nil
	case crypto.SHA512:
		return sha512.New(), nil
	default:
		return nil, fmt.Errorf("%w: %v", ErrUnsupportedDigest, h)
	}
}

func hashParts(h crypto.Hash, parts ...[]byte) ([]byte, error) {
	hasher, err := newHasher(h)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		_, _ = hasher.Write(part)
	}
	return hasher.Sum(nil), nil
}

func encodeAlgID(oid asn1.ObjectIdentifier, nullParameters bool) []byte {
	if nullParameters {
		return derSequence(derOID(oid), derNull())
	}
	return derSequence(derOID(oid))
}

func buildCMSAttribute(oid asn1.ObjectIdentifier, value []byte) []byte {
	return derSequence(derOID(oid), derSet(value))
}

type cmsSignOptions struct {
	DigestAlgorithm crypto.Hash
	Certificate     *x509.Certificate
	Certificates    []*x509.Certificate
	Signer          crypto.Signer
	SigningTime     time.Time
	ContentDigest   []byte
}

func signatureAlgorithmFor(cert *x509.Certificate, digest crypto.Hash) (asn1.ObjectIdentifier, bool, error) {
	switch cert.PublicKey.(type) {
	case *rsa.PublicKey:
		return oidRSAEncryption, true, nil
	case *ecdsa.PublicKey:
		switch digest {
		case crypto.SHA256:
			return oidECDSAWithSHA256, false, nil
		case crypto.SHA384:
			return oidECDSAWithSHA384, false, nil
		case crypto.SHA512:
			return oidECDSAWithSHA512, false, nil
		default:
			return nil, false, fmt.Errorf("%w: %v", ErrUnsupportedDigest, digest)
		}
	default:
		return nil, false, fmt.Errorf("%w: unsupported public key type %T", ErrInvalidSigner, cert.PublicKey)
	}
}

func verifyRawSignature(cert *x509.Certificate, digest crypto.Hash, digestBytes, sig []byte) error {
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		return rsa.VerifyPKCS1v15(pub, digest, digestBytes, sig)
	case *ecdsa.PublicKey:
		if !ecdsa.VerifyASN1(pub, digestBytes, sig) {
			return errors.New("ECDSA signature verification failed")
		}
		return nil
	default:
		return fmt.Errorf("unsupported public key type %T", cert.PublicKey)
	}
}

func buildCMSSignedData(opts cmsSignOptions) ([]byte, error) {
	digestSpec, err := digestSpecByHash(opts.DigestAlgorithm)
	if err != nil {
		return nil, err
	}
	if opts.Certificate == nil || len(opts.Certificate.Raw) == 0 {
		return nil, fmt.Errorf("%w: missing certificate", ErrInvalidSigner)
	}
	if opts.Signer == nil {
		return nil, fmt.Errorf("%w: missing signer", ErrInvalidSigner)
	}
	if len(opts.ContentDigest) != digestSpec.hash.Size() {
		return nil, fmt.Errorf("%w: content digest length mismatch", ErrInvalidOptions)
	}
	sigOID, rsaParams, err := signatureAlgorithmFor(opts.Certificate, opts.DigestAlgorithm)
	if err != nil {
		return nil, err
	}

	certHash, err := hashParts(opts.DigestAlgorithm, opts.Certificate.Raw)
	if err != nil {
		return nil, err
	}
	var essElems [][]byte
	if opts.DigestAlgorithm != crypto.SHA256 {
		essElems = append(essElems, encodeAlgID(digestSpec.oid, false))
	}
	essElems = append(essElems, derOctetString(certHash))
	essCertIDv2 := derSequence(essElems...)
	certsSeq := derSequence(essCertIDv2)
	signingCertV2 := derSequence(certsSeq)

	attrs := [][]byte{
		buildCMSAttribute(oidContentType, derOID(oidData)),
		buildCMSAttribute(oidMessageDigest, derOctetString(opts.ContentDigest)),
		buildCMSAttribute(oidSigningCertificateV2, signingCertV2),
		buildCMSAttribute(oidSigningTime, derTime(opts.SigningTime)),
	}
	sortedAttrs := make([][]byte, len(attrs))
	copy(sortedAttrs, attrs)
	sortDERSlice(sortedAttrs)
	attrsContent := derConcat(sortedAttrs...)
	attrsSet := derWrap(0x31, attrsContent)
	attrsImplicit := derWrap(0xA0, attrsContent)

	attrsDigest, err := hashParts(opts.DigestAlgorithm, attrsSet)
	if err != nil {
		return nil, err
	}
	sig, err := opts.Signer.Sign(rand.Reader, attrsDigest, opts.DigestAlgorithm)
	if err != nil {
		return nil, fmt.Errorf("%w: signing failed: %v", ErrInvalidSigner, err)
	}
	if len(sig) == 0 {
		return nil, fmt.Errorf("%w: signer returned an empty signature", ErrInvalidSigner)
	}
	if err := verifyRawSignature(opts.Certificate, opts.DigestAlgorithm, attrsDigest, sig); err != nil {
		return nil, fmt.Errorf("%w: signer signature does not verify with certificate: %v", ErrInvalidSigner, err)
	}

	sid := derSequence(opts.Certificate.RawIssuer, derInteger(opts.Certificate.SerialNumber))
	signerInfo := derSequence(
		derInt64(1),
		sid,
		encodeAlgID(digestSpec.oid, false),
		attrsImplicit,
		encodeAlgID(sigOID, rsaParams),
		derOctetString(sig),
	)

	certSet := make([][]byte, 0, len(opts.Certificates)+1)
	seen := make(map[string]bool)
	addCert := func(cert *x509.Certificate) {
		if cert == nil || len(cert.Raw) == 0 {
			return
		}
		key := string(cert.Raw)
		if seen[key] {
			return
		}
		seen[key] = true
		certSet = append(certSet, append([]byte(nil), cert.Raw...))
	}
	addCert(opts.Certificate)
	for _, cert := range opts.Certificates {
		addCert(cert)
	}
	sortDERSlice(certSet)

	signedData := derSequence(
		derInt64(1),
		derSet(encodeAlgID(digestSpec.oid, false)),
		derSequence(derOID(oidData)),
		derConstructed(0xA0, certSet...),
		derSet(signerInfo),
	)
	return derSequence(derOID(oidSignedData), derConstructed(0xA0, signedData)), nil
}

func sortDERSlice(items [][]byte) {
	// Insertion sort keeps this dependency-free and deterministic for the
	// small attribute and certificate sets used by CMS.
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && bytes.Compare(items[j], items[j-1]) < 0; j-- {
			items[j], items[j-1] = items[j-1], items[j]
		}
	}
}

// Parsed CMS structures.

type parsedSignedAttrs struct {
	hasSignedAttrs     bool
	signedAttrsSetDER  []byte
	contentType        asn1.ObjectIdentifier
	hasContentType     bool
	messageDigest      []byte
	hasMessageDigest   bool
	signingTime        time.Time
	hasSigningTime     bool
	signingCertHash    []byte
	signingCertHashAlg crypto.Hash
	signingCertHashOI  asn1.ObjectIdentifier
	hasSigningCertV2   bool
	duplicateRequired  bool
}

type parsedSignerInfo struct {
	version         int
	issuerRaw       []byte
	serial          *big.Int
	subjectKeyID    []byte
	digestHash      crypto.Hash
	digestSpec      digestSpec
	signatureAlgOID asn1.ObjectIdentifier
	signature       []byte
	attrs           parsedSignedAttrs
}

type parsedCMS struct {
	digestAlgorithms []asn1.ObjectIdentifier
	signerInfo       *parsedSignerInfo
	extraSignerInfos int
	certificates     []*x509.Certificate
	skippedCerts     int
	encapsulated     bool
	derSize          int
}

func parseCMS(data []byte) (*parsedCMS, error) {
	if len(data) == 0 {
		return nil, errors.New("empty CMS Contents")
	}
	outer, rest, err := readDER(data)
	if err != nil {
		return nil, fmt.Errorf("CMS ContentInfo: %w", err)
	}
	for _, b := range rest {
		if b != 0 {
			return nil, errors.New("non-zero padding after CMS ContentInfo")
		}
	}
	if outer.tag != 0x30 {
		return nil, fmt.Errorf("CMS ContentInfo is not a SEQUENCE (tag 0x%02x)", outer.tag)
	}
	outerChildren, err := readDERChildren(outer.content, 8)
	if err != nil {
		return nil, fmt.Errorf("CMS ContentInfo: %w", err)
	}
	if len(outerChildren) != 2 {
		return nil, errors.New("CMS ContentInfo must contain contentType and content")
	}
	contentType, err := parseOIDElement(outerChildren[0])
	if err != nil {
		return nil, fmt.Errorf("CMS contentType: %w", err)
	}
	if !contentType.Equal(oidSignedData) {
		return nil, fmt.Errorf("unsupported CMS contentType %v", contentType)
	}
	if outerChildren[1].tag != 0xA0 {
		return nil, fmt.Errorf("CMS content wrapper has tag 0x%02x, want [0]", outerChildren[1].tag)
	}
	signedSeq, rest, err := readDER(outerChildren[1].content)
	if err != nil {
		return nil, fmt.Errorf("CMS SignedData: %w", err)
	}
	if len(rest) != 0 {
		return nil, errors.New("trailing data in CMS SignedData wrapper")
	}
	if signedSeq.tag != 0x30 {
		return nil, errors.New("CMS SignedData is not a SEQUENCE")
	}
	children, err := readDERChildren(signedSeq.content, 64)
	if err != nil {
		return nil, fmt.Errorf("CMS SignedData: %w", err)
	}
	if len(children) < 4 {
		return nil, errors.New("CMS SignedData is too short")
	}
	parsed := &parsedCMS{derSize: len(outer.full)}

	// version
	if _, err := parseSmallIntElement(children[0]); err != nil {
		return nil, fmt.Errorf("CMS SignedData version: %w", err)
	}
	// digestAlgorithms
	if children[1].tag != 0x31 {
		return nil, errors.New("CMS digestAlgorithms is not a SET")
	}
	digestAlgs, err := readDERChildren(children[1].content, 32)
	if err != nil {
		return nil, fmt.Errorf("CMS digestAlgorithms: %w", err)
	}
	if len(digestAlgs) == 0 {
		return nil, errors.New("CMS digestAlgorithms is empty")
	}
	for _, algEl := range digestAlgs {
		oid, err := parseAlgIDElement(algEl)
		if err != nil {
			return nil, fmt.Errorf("CMS digestAlgorithm: %w", err)
		}
		parsed.digestAlgorithms = append(parsed.digestAlgorithms, oid)
	}
	// encapContentInfo
	if children[2].tag != 0x30 {
		return nil, errors.New("CMS encapContentInfo is not a SEQUENCE")
	}
	encapChildren, err := readDERChildren(children[2].content, 4)
	if err != nil {
		return nil, fmt.Errorf("CMS encapContentInfo: %w", err)
	}
	if len(encapChildren) < 1 {
		return nil, errors.New("CMS encapContentInfo is empty")
	}
	encapType, err := parseOIDElement(encapChildren[0])
	if err != nil {
		return nil, fmt.Errorf("CMS eContentType: %w", err)
	}
	if !encapType.Equal(oidData) {
		return nil, fmt.Errorf("unsupported CMS eContentType %v", encapType)
	}
	for _, extra := range encapChildren[1:] {
		if extra.tag == 0xA0 {
			parsed.encapsulated = true
			continue
		}
		return nil, fmt.Errorf("unexpected CMS encapContentInfo field tag 0x%02x", extra.tag)
	}

	idx := 3
	if idx < len(children) && children[idx].tag == 0xA0 {
		certEls, err := readDERChildren(children[idx].content, 128)
		if err != nil {
			return nil, fmt.Errorf("CMS certificates: %w", err)
		}
		for _, certEl := range certEls {
			if certEl.tag != 0x30 {
				parsed.skippedCerts++
				continue
			}
			cert, err := x509.ParseCertificate(certEl.full)
			if err != nil {
				parsed.skippedCerts++
				continue
			}
			parsed.certificates = append(parsed.certificates, cert)
		}
		idx++
	}
	if idx < len(children) && children[idx].tag == 0xA1 {
		// CRLs are ignored; revocation is reported as not checked.
		idx++
	}
	if idx >= len(children) {
		return nil, errors.New("CMS SignedData has no signerInfos")
	}
	if children[idx].tag != 0x31 {
		return nil, fmt.Errorf("CMS signerInfos is not a SET (tag 0x%02x)", children[idx].tag)
	}
	signerEls, err := readDERChildren(children[idx].content, 32)
	if err != nil {
		return nil, fmt.Errorf("CMS signerInfos: %w", err)
	}
	if len(signerEls) == 0 {
		return nil, errors.New("CMS signerInfos is empty")
	}
	if idx+1 != len(children) {
		return nil, errors.New("unexpected trailing fields in CMS SignedData")
	}
	signer, err := parseSignerInfo(signerEls[0])
	if err != nil {
		return nil, fmt.Errorf("CMS SignerInfo: %w", err)
	}
	parsed.signerInfo = signer
	parsed.extraSignerInfos = len(signerEls) - 1
	return parsed, nil
}

func parseSignerInfo(el derElement) (*parsedSignerInfo, error) {
	if el.tag != 0x30 {
		return nil, errors.New("SignerInfo is not a SEQUENCE")
	}
	children, err := readDERChildren(el.content, 32)
	if err != nil {
		return nil, err
	}
	if len(children) < 5 {
		return nil, errors.New("SignerInfo is too short")
	}
	info := &parsedSignerInfo{}
	version, err := parseSmallIntElement(children[0])
	if err != nil {
		return nil, fmt.Errorf("version: %w", err)
	}
	info.version = version

	// sid
	sid := children[1]
	switch sid.tag {
	case 0x30:
		sidChildren, err := readDERChildren(sid.content, 4)
		if err != nil {
			return nil, fmt.Errorf("sid: %w", err)
		}
		if len(sidChildren) != 2 || sidChildren[0].tag != 0x30 {
			return nil, errors.New("invalid IssuerAndSerialNumber")
		}
		info.issuerRaw = append([]byte(nil), sidChildren[0].full...)
		serial, err := parseIntegerElement(sidChildren[1])
		if err != nil {
			return nil, fmt.Errorf("serialNumber: %w", err)
		}
		info.serial = serial
	case 0x80:
		info.subjectKeyID = append([]byte(nil), sid.content...)
	default:
		return nil, fmt.Errorf("unsupported SignerIdentifier tag 0x%02x", sid.tag)
	}

	digestOID, err := parseAlgIDElement(children[2])
	if err != nil {
		return nil, fmt.Errorf("digestAlgorithm: %w", err)
	}
	digestSpec, ok := lookupDigestOID(digestOID)
	if !ok {
		return nil, fmt.Errorf("unsupported digest algorithm %v", digestOID)
	}
	info.digestHash = digestSpec.hash
	info.digestSpec = digestSpec

	pos := 3
	if pos < len(children) && children[pos].tag == 0xA0 {
		attrs, err := parseSignedAttrs(children[pos])
		if err != nil {
			return nil, fmt.Errorf("signedAttrs: %w", err)
		}
		info.attrs = attrs
		pos++
	}
	if pos+2 > len(children) {
		return nil, errors.New("SignerInfo is missing signatureAlgorithm or signature")
	}
	sigAlgOID, err := parseAlgIDElement(children[pos])
	if err != nil {
		return nil, fmt.Errorf("signatureAlgorithm: %w", err)
	}
	info.signatureAlgOID = sigAlgOID
	sigEl := children[pos+1]
	if sigEl.tag != 0x04 {
		return nil, fmt.Errorf("signature is not an OCTET STRING (tag 0x%02x)", sigEl.tag)
	}
	info.signature = append([]byte(nil), sigEl.content...)
	pos += 2
	if pos < len(children) {
		if children[pos].tag != 0xA1 {
			return nil, fmt.Errorf("unexpected SignerInfo field tag 0x%02x", children[pos].tag)
		}
		if pos+1 != len(children) {
			return nil, errors.New("trailing fields in SignerInfo")
		}
	}
	return info, nil
}

func parseSignedAttrs(el derElement) (parsedSignedAttrs, error) {
	var attrs parsedSignedAttrs
	attrs.hasSignedAttrs = true
	attrs.signedAttrsSetDER = derWrap(0x31, el.content)
	attrEls, err := readDERChildren(el.content, 128)
	if err != nil {
		return attrs, err
	}
	seenRequired := make(map[string]bool)
	for _, attrEl := range attrEls {
		if attrEl.tag != 0x30 {
			return attrs, fmt.Errorf("attribute is not a SEQUENCE (tag 0x%02x)", attrEl.tag)
		}
		children, err := readDERChildren(attrEl.content, 8)
		if err != nil {
			return attrs, err
		}
		if len(children) != 2 {
			return attrs, errors.New("attribute must contain OID and values SET")
		}
		attrOID, err := parseOIDElement(children[0])
		if err != nil {
			return attrs, fmt.Errorf("attribute OID: %w", err)
		}
		if children[1].tag != 0x31 {
			return attrs, errors.New("attribute values are not a SET")
		}
		values, err := readDERChildren(children[1].content, 16)
		if err != nil {
			return attrs, err
		}
		if len(values) == 0 {
			return attrs, errors.New("attribute values are empty")
		}
		key := attrOID.String()
		switch {
		case attrOID.Equal(oidContentType):
			if seenRequired[key] {
				attrs.duplicateRequired = true
				continue
			}
			seenRequired[key] = true
			if len(values) != 1 {
				return attrs, errors.New("contentType attribute must have one value")
			}
			oid, err := parseOIDElement(values[0])
			if err != nil {
				return attrs, err
			}
			attrs.contentType = oid
			attrs.hasContentType = true
		case attrOID.Equal(oidMessageDigest):
			if seenRequired[key] {
				attrs.duplicateRequired = true
				continue
			}
			seenRequired[key] = true
			if len(values) != 1 || values[0].tag != 0x04 {
				return attrs, errors.New("messageDigest attribute must have one OCTET STRING")
			}
			attrs.messageDigest = append([]byte(nil), values[0].content...)
			attrs.hasMessageDigest = true
		case attrOID.Equal(oidSigningTime):
			if len(values) != 1 {
				return attrs, errors.New("signingTime attribute must have one value")
			}
			t, err := parseDERTime(values[0])
			if err != nil {
				return attrs, err
			}
			if !attrs.hasSigningTime {
				attrs.signingTime = t
				attrs.hasSigningTime = true
			}
		case attrOID.Equal(oidSigningCertificateV2):
			if seenRequired[key] {
				attrs.duplicateRequired = true
				continue
			}
			seenRequired[key] = true
			hashAlg, oid, certHash, err := parseSigningCertificateV2(values)
			if err != nil {
				return attrs, err
			}
			attrs.signingCertHash = certHash
			attrs.signingCertHashAlg = hashAlg
			attrs.signingCertHashOI = oid
			attrs.hasSigningCertV2 = true
		}
	}
	return attrs, nil
}

func parseSigningCertificateV2(values []derElement) (crypto.Hash, asn1.ObjectIdentifier, []byte, error) {
	if len(values) == 0 || values[0].tag != 0x30 {
		return 0, nil, nil, errors.New("signingCertificateV2 value is not a SEQUENCE")
	}
	top, err := readDERChildren(values[0].content, 4)
	if err != nil || len(top) < 1 || top[0].tag != 0x30 {
		return 0, nil, nil, errors.New("signingCertificateV2 has no certs SEQUENCE")
	}
	certs, err := readDERChildren(top[0].content, 4)
	if err != nil || len(certs) < 1 || certs[0].tag != 0x30 {
		return 0, nil, nil, errors.New("signingCertificateV2 has no ESSCertIDv2")
	}
	ess, err := readDERChildren(certs[0].content, 4)
	if err != nil || len(ess) < 1 {
		return 0, nil, nil, errors.New("empty ESSCertIDv2")
	}
	hashAlg := crypto.SHA256
	hashOID := oidSHA256
	idx := 0
	if ess[0].tag == 0x30 {
		oid, err := parseAlgIDElement(ess[0])
		if err != nil {
			return 0, nil, nil, fmt.Errorf("ESSCertIDv2 hashAlgorithm: %w", err)
		}
		spec, ok := lookupDigestOID(oid)
		if !ok {
			hashOID = oid
			hashAlg = 0
		} else {
			hashOID = spec.oid
			hashAlg = spec.hash
		}
		idx = 1
	}
	if idx >= len(ess) || ess[idx].tag != 0x04 {
		return 0, nil, nil, errors.New("ESSCertIDv2 is missing certHash")
	}
	return hashAlg, hashOID, append([]byte(nil), ess[idx].content...), nil
}

type cmsVerification struct {
	parsedCMS        *parsedCMS
	signerInfo       *parsedSignerInfo
	digestHash       crypto.Hash
	digestName       string
	digestValid      bool
	signedAttrsValid bool
	cryptoValid      bool
	signingCert      *x509.Certificate
	signingTime      time.Time
	hasSigningTime   bool
	encapsulated     bool
	cmsSize          int
	warnings         []Warning
	parseError       string
}

func verifyCMS(contents []byte, parts [][]byte) cmsVerification {
	var result cmsVerification
	parsed, err := parseCMS(contents)
	if err != nil {
		result.parseError = err.Error()
		addWarning(&result.warnings, WarningMalformedCMS, err.Error())
		return result
	}
	result.parsedCMS = parsed
	result.cmsSize = parsed.derSize
	result.encapsulated = parsed.encapsulated
	if parsed.extraSignerInfos > 0 {
		addWarning(&result.warnings, WarningMultipleSigners,
			fmt.Sprintf("CMS contains %d signerInfos; verifying the first", parsed.extraSignerInfos+1))
	}
	if parsed.skippedCerts > 0 {
		addWarning(&result.warnings, WarningMalformedCMS,
			fmt.Sprintf("%d malformed certificate(s) were skipped", parsed.skippedCerts))
	}
	info := parsed.signerInfo
	result.signerInfo = info
	if info == nil {
		result.parseError = "CMS has no signerInfo"
		addWarning(&result.warnings, WarningMalformedCMS, result.parseError)
		return result
	}
	result.digestHash = info.digestHash
	result.digestName = info.digestSpec.name
	if parsed.encapsulated {
		result.parseError = "CMS encapsulates content; a detached signature is required"
		addWarning(&result.warnings, WarningMalformedCMS, result.parseError)
		return result
	}

	// Verify the message digest before certificate lookup so the digest
	// result is available even if the signer certificate is missing.
	if info.attrs.hasMessageDigest {
		computed, err := hashParts(info.digestHash, parts...)
		if err == nil && bytes.Equal(computed, info.attrs.messageDigest) {
			result.digestValid = true
		} else {
			addWarning(&result.warnings, WarningDigestMismatch,
				"messageDigest signed attribute does not match the ByteRange bytes")
		}
	} else {
		addWarning(&result.warnings, WarningMissingSignedAttribute,
			"messageDigest signed attribute is missing")
	}

	cert := findSignerCertificate(parsed.certificates, info)
	if cert == nil {
		result.parseError = "signer certificate was not found in the CMS certificate set"
		addWarning(&result.warnings, WarningSignerCertNotFound, result.parseError)
		return result
	}
	result.signingCert = cert

	if info.attrs.hasSigningTime {
		result.signingTime = info.attrs.signingTime
		result.hasSigningTime = true
	}

	// Required signed attributes.
	attrsValid := info.attrs.hasSignedAttrs && !info.attrs.duplicateRequired
	if info.attrs.duplicateRequired {
		addWarning(&result.warnings, WarningDuplicateAttribute,
			"a required signed attribute occurs more than once")
	}
	if !info.attrs.hasSignedAttrs {
		addWarning(&result.warnings, WarningMissingSignedAttribute,
			"signed attributes are missing")
	}
	if !info.attrs.hasContentType {
		attrsValid = false
		addWarning(&result.warnings, WarningMissingSignedAttribute,
			"contentType signed attribute is missing")
	} else if !info.attrs.contentType.Equal(oidData) {
		attrsValid = false
		addWarning(&result.warnings, WarningMalformedCMS,
			fmt.Sprintf("contentType signed attribute is %v, want id-data", info.attrs.contentType))
	}
	if !info.attrs.hasMessageDigest || !result.digestValid {
		attrsValid = false
	}
	if !info.attrs.hasSigningCertV2 {
		attrsValid = false
		addWarning(&result.warnings, WarningMissingSignedAttribute,
			"signingCertificateV2 signed attribute is missing")
	} else if info.attrs.signingCertHashAlg == 0 {
		attrsValid = false
		addWarning(&result.warnings, WarningUnsupportedAlgorithm,
			fmt.Sprintf("signingCertificateV2 hash algorithm %v is not supported", info.attrs.signingCertHashOI))
	} else if info.attrs.signingCertHashAlg != 0 {
		computed, err := hashParts(info.attrs.signingCertHashAlg, cert.Raw)
		if err != nil || !bytes.Equal(computed, info.attrs.signingCertHash) {
			attrsValid = false
			addWarning(&result.warnings, WarningSigningCertificateMismatch,
				"signingCertificateV2 certHash does not match the signer certificate")
		}
	}
	result.signedAttrsValid = attrsValid

	// Cryptographic signature over the DER SET OF signed attributes.
	if !info.attrs.hasSignedAttrs {
		addWarning(&result.warnings, WarningInvalidSignature,
			"cannot verify signature without signed attributes")
		return result
	}
	attrsDigest, err := hashParts(info.digestHash, info.attrs.signedAttrsSetDER)
	if err != nil {
		addWarning(&result.warnings, WarningUnsupportedAlgorithm, err.Error())
		return result
	}
	if len(info.signature) == 0 {
		addWarning(&result.warnings, WarningInvalidSignature, "signature value is empty")
		return result
	}
	ok, code, msg := verifyCMSSignature(cert, info, attrsDigest)
	if !ok {
		addWarning(&result.warnings, code, msg)
		return result
	}
	result.cryptoValid = true
	return result
}

func findSignerCertificate(certs []*x509.Certificate, info *parsedSignerInfo) *x509.Certificate {
	if info == nil {
		return nil
	}
	if len(info.subjectKeyID) > 0 && info.issuerRaw == nil {
		for _, cert := range certs {
			if len(cert.SubjectKeyId) > 0 && bytes.Equal(cert.SubjectKeyId, info.subjectKeyID) {
				return cert
			}
		}
		return nil
	}
	for _, cert := range certs {
		if bytes.Equal(cert.RawIssuer, info.issuerRaw) && cert.SerialNumber != nil &&
			info.serial != nil && cert.SerialNumber.Cmp(info.serial) == 0 {
			return cert
		}
	}
	return nil
}

func verifyCMSSignature(cert *x509.Certificate, info *parsedSignerInfo, digest []byte) (bool, WarningCode, string) {
	switch pub := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		if !info.signatureAlgOID.Equal(oidRSAEncryption) &&
			!rsaDigestSignatureOIDMatches(info.signatureAlgOID, info.digestHash) {
			return false, WarningUnsupportedAlgorithm,
				fmt.Sprintf("signature algorithm %v is not supported for RSA", info.signatureAlgOID)
		}
		if err := rsa.VerifyPKCS1v15(pub, info.digestHash, digest, info.signature); err != nil {
			return false, WarningInvalidSignature, "RSA PKCS#1 v1.5 signature does not verify"
		}
		return true, "", ""
	case *ecdsa.PublicKey:
		expected, ok := ecdsaDigestSignatureOID(info.digestHash)
		if !ok || !info.signatureAlgOID.Equal(expected) {
			return false, WarningUnsupportedAlgorithm,
				fmt.Sprintf("signature algorithm %v does not match ECDSA digest %v", info.signatureAlgOID, info.digestHash)
		}
		if !ecdsa.VerifyASN1(pub, digest, info.signature) {
			return false, WarningInvalidSignature, "ECDSA signature does not verify"
		}
		return true, "", ""
	default:
		return false, WarningUnsupportedAlgorithm,
			fmt.Sprintf("unsupported signer public key type %T", cert.PublicKey)
	}
}

func rsaDigestSignatureOIDMatches(oid asn1.ObjectIdentifier, digest crypto.Hash) bool {
	switch digest {
	case crypto.SHA256:
		return oid.Equal(oidSHA256WithRSAEncryption)
	case crypto.SHA384:
		return oid.Equal(oidSHA384WithRSAEncryption)
	case crypto.SHA512:
		return oid.Equal(oidSHA512WithRSAEncryption)
	}
	return false
}

func ecdsaDigestSignatureOID(digest crypto.Hash) (asn1.ObjectIdentifier, bool) {
	switch digest {
	case crypto.SHA256:
		return oidECDSAWithSHA256, true
	case crypto.SHA384:
		return oidECDSAWithSHA384, true
	case crypto.SHA512:
		return oidECDSAWithSHA512, true
	}
	return nil, false
}
