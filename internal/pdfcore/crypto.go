package pdfcore

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
)

var (
	// ErrEncrypted reports an encrypted document when no password was supplied.
	ErrEncrypted = errors.New("pdfcore: document is encrypted")
	// ErrWrongPassword reports that neither the user nor owner password matched.
	ErrWrongPassword = errors.New("pdfcore: wrong password")
)

// Permissions mirrors the standard security handler permission bits.
type Permissions struct {
	Print            bool
	Modify           bool
	Copy             bool
	Annotate         bool
	FillForms        bool
	Accessibility    bool
	Assemble         bool
	HighQualityPrint bool
}

// DefaultPermissions allows every operation.
func DefaultPermissions() Permissions {
	return Permissions{
		Print: true, Modify: true, Copy: true, Annotate: true,
		FillForms: true, Accessibility: true, Assemble: true, HighQualityPrint: true,
	}
}

func permissionValue(p Permissions) int32 {
	value := int32(-4)
	if !p.Print {
		value &^= 4
	}
	if !p.Modify {
		value &^= 8
	}
	if !p.Copy {
		value &^= 16
	}
	if !p.Annotate {
		value &^= 32
	}
	if !p.FillForms {
		value &^= 256
	}
	if !p.Accessibility {
		value &^= 512
	}
	if !p.Assemble {
		value &^= 1024
	}
	if !p.HighQualityPrint {
		value &^= 2048
	}
	return value
}

// PermissionsFromValue decodes a /P value into permission flags.
func PermissionsFromValue(value int32) Permissions {
	return Permissions{
		Print:            value&4 != 0 || value&2048 != 0,
		Modify:           value&8 != 0,
		Copy:             value&16 != 0 || value&512 != 0,
		Annotate:         value&32 != 0,
		FillForms:        value&256 != 0,
		Accessibility:    value&512 != 0,
		Assemble:         value&1024 != 0,
		HighQualityPrint: value&2048 != 0,
	}
}

// EncryptAlgorithm selects the standard security handler cipher.
type EncryptAlgorithm int

const (
	EncryptRC4_40 EncryptAlgorithm = iota
	EncryptRC4_128
	EncryptAES128
	EncryptAES256
)

// EncryptOptions configures encryption when writing a document.
type EncryptOptions struct {
	UserPassword    string
	OwnerPassword   string
	Algorithm       EncryptAlgorithm
	Permissions     Permissions
	EncryptMetadata bool
	FileID          []byte
	Deterministic   bool
}

var passwordPadding = [32]byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41,
	0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80,
	0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

type cryptHandler struct {
	r               int
	v               int
	key             []byte
	aes             bool
	aes256          bool
	encryptMetadata bool
	encryptRef      *Ref
	deterministic   bool
	ivCounter       map[int]uint32
}

// newDecryptHandler reads an /Encrypt dictionary and returns a handler that
// decrypts strings and streams. It tries the supplied password as the user
// password first, then as the owner password.
func newDecryptHandler(dict Dict, fileID []byte, password string) (*cryptHandler, error) {
	v, _ := dict.IntValue("V")
	r, _ := dict.IntValue("R")
	if r == 0 {
		r = 2
	}
	encryptMetadata := true
	if value, ok := dict.BoolValue("EncryptMetadata"); ok {
		encryptMetadata = value
	}
	oRaw, ok := dict.StringValue("O")
	if !ok {
		return nil, errors.New("pdfcore: encrypt dictionary missing O")
	}
	uRaw, ok := dict.StringValue("U")
	if !ok {
		return nil, errors.New("pdfcore: encrypt dictionary missing U")
	}
	pValue, _ := dict.IntValue("P")
	p := int32(pValue)
	h := &cryptHandler{
		r:               int(r),
		v:               int(v),
		encryptMetadata: encryptMetadata,
	}

	if h.r >= 5 {
		h.aes = true
		h.aes256 = true
		uEntry := append([]byte(nil), uRaw...)
		oEntry := append([]byte(nil), oRaw...)
		ueRaw, _ := dict.StringValue("UE")
		oeRaw, _ := dict.StringValue("OE")
		if len(ueRaw) != 32 || len(oeRaw) != 32 {
			return nil, errors.New("pdfcore: invalid AES-256 key entries")
		}
		if key, ok := validateAES256User(uEntry, ueRaw, password, h.r); ok {
			h.key = key
			return h, nil
		}
		if password != "" {
			if key, ok := validateAES256Owner(oEntry, oeRaw, uEntry, password, h.r); ok {
				h.key = key
				return h, nil
			}
		}
		if password == "" {
			return nil, ErrEncrypted
		}
		return nil, ErrWrongPassword
	}

	lengthBits, _ := dict.IntValue("Length")
	if lengthBits == 0 {
		lengthBits = 40
	}
	keyLen := int(lengthBits / 8)
	if keyLen < 5 || keyLen > 16 {
		if h.r == 2 {
			keyLen = 5
		} else {
			keyLen = 16
		}
	}
	h.aes = isAESV2(dict, int(v))
	if key, ok := validateLegacyUser(oRaw, uRaw, p, fileID, keyLen, encryptMetadata, int(r), password); ok {
		h.key = key
		return h, nil
	}
	if password != "" {
		if key, ok := validateLegacyOwner(oRaw, uRaw, p, fileID, keyLen, encryptMetadata, int(r), password); ok {
			h.key = key
			return h, nil
		}
	}
	if password == "" {
		return nil, ErrEncrypted
	}
	return nil, ErrWrongPassword
}

func isAESV2(dict Dict, v int) bool {
	if v < 4 {
		return false
	}
	cf, ok := dict.DictValue("CF")
	if !ok {
		return false
	}
	stmF, _ := dict.NameValue("StmF")
	if stmF == "" {
		stmF = "StdCF"
	}
	entry, ok := cf.DictValue(stmF)
	if !ok {
		return false
	}
	cfm, _ := entry.NameValue("CFM")
	return cfm == "AESV2" || cfm == "AESV3"
}

func validateLegacyUser(oRaw, uRaw []byte, p int32, fileID []byte, keyLen int, encryptMetadata bool, r int, password string) ([]byte, bool) {
	key := legacyFileKey(passwordBytes(password), oRaw, p, fileID, keyLen, encryptMetadata, r)
	expected := legacyUserEntry(key, fileID, r)
	if r == 2 {
		return key, len(uRaw) >= 32 && bytes.Equal(expected[:32], uRaw[:32])
	}
	return key, len(uRaw) >= 16 && bytes.Equal(expected[:16], uRaw[:16])
}

func validateLegacyOwner(oRaw, uRaw []byte, p int32, fileID []byte, keyLen int, encryptMetadata bool, r int, password string) ([]byte, bool) {
	ownerKey := legacyOwnerKey(passwordBytes(password), keyLen, r)
	decrypted := legacyDecryptOwner(oRaw, ownerKey, r)
	key := legacyFileKeyPadded(decrypted, oRaw, p, fileID, keyLen, encryptMetadata, r)
	expected := legacyUserEntry(key, fileID, r)
	if r == 2 {
		return key, len(uRaw) >= 32 && bytes.Equal(expected[:32], uRaw[:32])
	}
	return key, len(uRaw) >= 16 && bytes.Equal(expected[:16], uRaw[:16])
}

func legacyFileKey(userPadded, oRaw []byte, p int32, fileID []byte, keyLen int, encryptMetadata bool, r int) []byte {
	return legacyFileKeyPadded(padPassword(userPadded), oRaw, p, fileID, keyLen, encryptMetadata, r)
}

func legacyFileKeyPadded(userPadded, oRaw []byte, p int32, fileID []byte, keyLen int, encryptMetadata bool, r int) []byte {
	digest := md5.New()
	digest.Write(userPadded)
	if len(oRaw) >= 32 {
		digest.Write(oRaw[:32])
	} else {
		digest.Write(oRaw)
	}
	var pb [4]byte
	binary.LittleEndian.PutUint32(pb[:], uint32(p))
	digest.Write(pb[:])
	if len(fileID) > 0 {
		digest.Write(fileID)
	}
	if !encryptMetadata {
		digest.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF})
	}
	sum := digest.Sum(nil)
	if r >= 3 {
		for i := 0; i < 50; i++ {
			next := md5.Sum(sum[:keyLen])
			sum = next[:]
		}
	}
	key := make([]byte, keyLen)
	copy(key, sum[:keyLen])
	return key
}

func legacyUserEntry(key, fileID []byte, r int) []byte {
	if r == 2 {
		return rc4Crypt(key, passwordPadding[:])
	}
	digest := md5.New()
	digest.Write(passwordPadding[:])
	digest.Write(fileID)
	data := digest.Sum(nil)
	encrypted := rc4Crypt(key, data)
	for i := 1; i <= 19; i++ {
		roundKey := xorKey(key, byte(i))
		encrypted = rc4Crypt(roundKey, encrypted)
	}
	return encrypted
}

func legacyOwnerKey(ownerPadded []byte, keyLen, r int) []byte {
	digest := md5.Sum(padPassword(ownerPadded))
	if r >= 3 {
		for i := 0; i < 50; i++ {
			digest = md5.Sum(digest[:])
		}
	}
	key := make([]byte, keyLen)
	copy(key, digest[:keyLen])
	return key
}

func legacyOwnerEntry(owner, user []byte, keyLen, r int) []byte {
	key := legacyOwnerKey(owner, keyLen, r)
	encrypted := rc4Crypt(key, padPassword(user))
	if r >= 3 {
		for i := 1; i <= 19; i++ {
			encrypted = rc4Crypt(xorKey(key, byte(i)), encrypted)
		}
	}
	return encrypted
}

func legacyDecryptOwner(oRaw, ownerKey []byte, r int) []byte {
	data := append([]byte(nil), oRaw...)
	if r == 2 {
		return rc4Crypt(ownerKey, data)
	}
	for i := 19; i >= 0; i-- {
		data = rc4Crypt(xorKey(ownerKey, byte(i)), data)
	}
	return data
}

func xorKey(key []byte, value byte) []byte {
	out := make([]byte, len(key))
	for i := range key {
		out[i] = key[i] ^ value
	}
	return out
}

func passwordBytes(password string) []byte {
	out := make([]byte, 0, len(password))
	for _, r := range password {
		if r >= 0 && r <= 0xFF {
			out = append(out, byte(r))
			continue
		}
		out = append(out, []byte(string(r))...)
	}
	return out
}

func padPassword(password []byte) []byte {
	out := make([]byte, 32)
	copy(out, password)
	if len(password) < 32 {
		copy(out[len(password):], passwordPadding[:])
	}
	return out
}

// validateAES256User validates a user password for R5/R6 and returns the file key.
func validateAES256User(uEntry, ue []byte, password string, r int) ([]byte, bool) {
	pw := prepareAES256Password(password)
	validationSalt := uEntry[32:40]
	keySalt := uEntry[40:48]
	hash := revisionHash(pw, validationSalt, nil, r)
	if len(uEntry) < 32 || !bytes.Equal(hash[:32], uEntry[:32]) {
		return nil, false
	}
	key := revisionHash(pw, keySalt, nil, r)
	return aes256NoPadDecrypt(key[:32], ue), true
}

func validateAES256Owner(oEntry, oe, uEntry []byte, password string, r int) ([]byte, bool) {
	pw := prepareAES256Password(password)
	u48 := uEntry
	if len(u48) > 48 {
		u48 = u48[:48]
	}
	validationSalt := oEntry[32:40]
	keySalt := oEntry[40:48]
	hash := revisionHash(pw, validationSalt, u48, r)
	if len(oEntry) < 32 || !bytes.Equal(hash[:32], oEntry[:32]) {
		return nil, false
	}
	key := revisionHash(pw, keySalt, u48, r)
	return aes256NoPadDecrypt(key[:32], oe), true
}

func prepareAES256Password(password string) []byte {
	raw := []byte(password)
	if len(raw) > 127 {
		raw = raw[:127]
	}
	return raw
}

func revisionHash(password, salt, u []byte, r int) []byte {
	input := make([]byte, 0, len(password)+len(salt)+len(u))
	input = append(input, password...)
	input = append(input, salt...)
	input = append(input, u...)
	if r == 5 {
		sum := sha256.Sum256(input)
		return sum[:]
	}
	return revision6Hash(password, input, u)
}

func revision6Hash(password, input, u []byte) []byte {
	sum := sha256.Sum256(input)
	k := append([]byte(nil), sum[:]...)
	var e []byte
	for j := 0; j < 64 || (len(e) > 0 && e[len(e)-1] > byte(j-32)); j++ {
		block := make([]byte, 0, (len(password)+len(k)+len(u))*64)
		for i := 0; i < 64; i++ {
			block = append(block, password...)
			block = append(block, k...)
			block = append(block, u...)
		}
		cipherBlock, err := aes.NewCipher(k[:16])
		if err != nil {
			return k[:32]
		}
		e = make([]byte, len(block))
		cipher.NewCBCEncrypter(cipherBlock, k[16:32]).CryptBlocks(e, block)
		num := new(big.Int).SetBytes(e[:16])
		switch new(big.Int).Mod(num, big.NewInt(3)).Int64() {
		case 0:
			s := sha256.Sum256(e)
			k = s[:]
		case 1:
			s := sha512.Sum384(e)
			k = s[:]
		default:
			s := sha512.Sum512(e)
			k = s[:]
		}
	}
	return k[:32]
}

func aes256NoPadDecrypt(key, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil || len(data)%aes.BlockSize != 0 {
		return nil
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, make([]byte, aes.BlockSize)).CryptBlocks(out, data)
	return out
}

func aes256NoPadEncrypt(key, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil || len(data)%aes.BlockSize != 0 {
		return nil
	}
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, make([]byte, aes.BlockSize)).CryptBlocks(out, data)
	return out
}

func (h *cryptHandler) objectKey(num, gen int) []byte {
	if h.aes256 {
		return h.key
	}
	digest := md5.New()
	digest.Write(h.key)
	tail := [5]byte{byte(num), byte(num >> 8), byte(num >> 16), byte(gen), byte(gen >> 8)}
	digest.Write(tail[:])
	if h.aes {
		digest.Write([]byte("sAlT"))
	}
	sum := digest.Sum(nil)
	length := len(h.key) + 5
	if length > 16 {
		length = 16
	}
	key := make([]byte, length)
	copy(key, sum[:length])
	return key
}

func (h *cryptHandler) decryptString(num, gen int, data []byte) []byte {
	if h == nil {
		return data
	}
	if h.aes {
		return h.aesDecrypt(num, gen, data)
	}
	return rc4Crypt(h.objectKey(num, gen), data)
}

func (h *cryptHandler) decryptStream(num, gen int, data []byte) []byte {
	if h == nil {
		return data
	}
	if h.aes {
		return h.aesDecrypt(num, gen, data)
	}
	return rc4Crypt(h.objectKey(num, gen), data)
}

func (h *cryptHandler) aesDecrypt(num, gen int, data []byte) []byte {
	if len(data) < aes.BlockSize {
		return data
	}
	key := h.objectKey(num, gen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return data
	}
	iv := data[:aes.BlockSize]
	ciphertext := data[aes.BlockSize:]
	if len(ciphertext)%aes.BlockSize != 0 {
		ciphertext = ciphertext[:len(ciphertext)-len(ciphertext)%aes.BlockSize]
	}
	if len(ciphertext) == 0 {
		return nil
	}
	out := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, ciphertext)
	return pkcs7Unpad(out)
}

func pkcs7Unpad(data []byte) []byte {
	if len(data) == 0 {
		return data
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > aes.BlockSize || pad > len(data) {
		return data
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return data
		}
	}
	return data[:len(data)-pad]
}

func pkcs7Pad(data []byte) []byte {
	pad := aes.BlockSize - len(data)%aes.BlockSize
	out := make([]byte, len(data)+pad)
	copy(out, data)
	for i := len(data); i < len(out); i++ {
		out[i] = byte(pad)
	}
	return out
}

func (h *cryptHandler) encryptString(num, gen int, data []byte) []byte {
	if h == nil {
		return data
	}
	if h.aes {
		return h.aesEncrypt(num, gen, data)
	}
	return rc4Crypt(h.objectKey(num, gen), data)
}

func (h *cryptHandler) encryptStream(num, gen int, data []byte) []byte {
	if h == nil {
		return data
	}
	if h.aes {
		return h.aesEncrypt(num, gen, data)
	}
	return rc4Crypt(h.objectKey(num, gen), data)
}

func (h *cryptHandler) aesEncrypt(num, gen int, data []byte) []byte {
	key := h.objectKey(num, gen)
	block, err := aes.NewCipher(key)
	if err != nil {
		return data
	}
	iv := h.nextIV(num)
	padded := pkcs7Pad(data)
	out := make([]byte, aes.BlockSize+len(padded))
	copy(out, iv)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[aes.BlockSize:], padded)
	return out
}

func (h *cryptHandler) nextIV(num int) []byte {
	if h.deterministic {
		if h.ivCounter == nil {
			h.ivCounter = make(map[int]uint32)
		}
		h.ivCounter[num]++
		digest := sha256.New()
		digest.Write([]byte("pdfcore-iv"))
		digest.Write(h.key)
		var counter [8]byte
		binary.LittleEndian.PutUint32(counter[0:4], uint32(num))
		binary.LittleEndian.PutUint32(counter[4:8], h.ivCounter[num])
		digest.Write(counter[:])
		return append([]byte(nil), digest.Sum(nil)[:aes.BlockSize]...)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		digest := sha256.New()
		digest.Write([]byte("pdfcore-iv-fallback"))
		digest.Write(h.key)
		var counter [8]byte
		binary.LittleEndian.PutUint32(counter[0:4], uint32(num))
		digest.Write(counter[:])
		return append([]byte(nil), digest.Sum(nil)[:aes.BlockSize]...)
	}
	return iv
}

// newEncryptHandler creates a handler and the /Encrypt dictionary for writing.
func newEncryptHandler(opts EncryptOptions, encryptRef Ref) (*cryptHandler, Dict, []byte, error) {
	user := passwordBytes(opts.UserPassword)
	owner := passwordBytes(opts.OwnerPassword)
	if len(owner) == 0 {
		owner = user
	}
	p := permissionValue(opts.Permissions)
	fileID := opts.FileID
	if len(fileID) != 16 {
		if opts.Deterministic {
			sum := sha256.Sum256(append(append([]byte("pdfcore-file-id"), user...), owner...))
			fileID = append([]byte(nil), sum[:16]...)
		} else {
			fileID = make([]byte, 16)
			if _, err := rand.Read(fileID); err != nil {
				return nil, nil, nil, err
			}
		}
	}
	h := &cryptHandler{
		encryptMetadata: opts.EncryptMetadata,
		encryptRef:      &encryptRef,
		deterministic:   opts.Deterministic,
		ivCounter:       make(map[int]uint32),
	}
	dict := make(Dict)
	dict["Filter"] = Name("Standard")
	dict["P"] = Int(p)
	dict["EncryptMetadata"] = Bool(opts.EncryptMetadata)

	switch opts.Algorithm {
	case EncryptRC4_40, EncryptRC4_128:
		keyLen := 5
		if opts.Algorithm == EncryptRC4_128 {
			keyLen = 16
		}
		r := 2
		v := 1
		if opts.Algorithm == EncryptRC4_128 {
			r = 3
			v = 2
		}
		h.r, h.v = r, v
		ownerEntry := legacyOwnerEntry(owner, user, keyLen, r)
		key := legacyFileKeyPadded(padPassword(user), ownerEntry, p, fileID, keyLen, opts.EncryptMetadata, r)
		userEntry := legacyUserEntry(key, fileID, r)
		h.key = key
		dict["V"] = Int(v)
		dict["R"] = Int(r)
		dict["Length"] = Int(keyLen * 8)
		dict["O"] = String{Value: ownerEntry, Hex: true}
		dict["U"] = String{Value: pad32(userEntry), Hex: true}
		return h, dict, fileID, nil

	case EncryptAES128:
		h.r, h.v, h.aes = 4, 4, true
		ownerEntry := legacyOwnerEntry(owner, user, 16, 4)
		key := legacyFileKeyPadded(padPassword(user), ownerEntry, p, fileID, 16, opts.EncryptMetadata, 4)
		userEntry := legacyUserEntry(key, fileID, 4)
		h.key = key
		dict["V"] = Int(4)
		dict["R"] = Int(4)
		dict["Length"] = Int(128)
		dict["O"] = String{Value: ownerEntry, Hex: true}
		dict["U"] = String{Value: pad32(userEntry), Hex: true}
		dict["CF"] = Dict{"StdCF": Dict{"CFM": Name("AESV2"), "AuthEvent": Name("DocOpen"), "Length": Int(16)}}
		dict["StmF"] = Name("StdCF")
		dict["StrF"] = Name("StdCF")
		return h, dict, fileID, nil

	case EncryptAES256:
		h.r, h.v, h.aes, h.aes256 = 6, 5, true, true
		key := make([]byte, 32)
		if opts.Deterministic {
			sum := sha256.Sum256(append(append([]byte("pdfcore-key"), user...), owner...))
			copy(key, sum[:])
		} else if _, err := rand.Read(key); err != nil {
			return nil, nil, nil, err
		}
		h.key = key
		userEntry, ue := aes256UserEntries(user, key, 6)
		ownerEntry, oe := aes256OwnerEntries(owner, key, userEntry, 6)
		perms := make([]byte, 16)
		binary.LittleEndian.PutUint32(perms[0:4], uint32(p))
		perms[4], perms[5], perms[6], perms[7] = 0xFF, 0xFF, 0xFF, 0xFF
		if opts.EncryptMetadata {
			perms[8] = 'T'
		} else {
			perms[8] = 'F'
		}
		perms[9], perms[10], perms[11] = 'a', 'd', 'b'
		if opts.Deterministic {
			copy(perms[12:16], fileID[:4])
		} else if _, err := rand.Read(perms[12:16]); err != nil {
			return nil, nil, nil, err
		}
		permsEncrypted := aes256ECBEncrypt(key, perms)
		dict["V"] = Int(5)
		dict["R"] = Int(6)
		dict["Length"] = Int(256)
		dict["O"] = String{Value: ownerEntry, Hex: true}
		dict["U"] = String{Value: userEntry, Hex: true}
		dict["OE"] = String{Value: oe, Hex: true}
		dict["UE"] = String{Value: ue, Hex: true}
		dict["Perms"] = String{Value: permsEncrypted, Hex: true}
		dict["CF"] = Dict{"StdCF": Dict{"CFM": Name("AESV3"), "AuthEvent": Name("DocOpen"), "Length": Int(32)}}
		dict["StmF"] = Name("StdCF")
		dict["StrF"] = Name("StdCF")
		return h, dict, fileID, nil

	default:
		return nil, nil, nil, fmt.Errorf("pdfcore: unsupported encryption algorithm %d", opts.Algorithm)
	}
}

func pad32(data []byte) []byte {
	out := make([]byte, 32)
	copy(out, data)
	return out
}

func aes256UserEntries(user, key []byte, r int) ([]byte, []byte) {
	validationSalt := make([]byte, 8)
	keySalt := make([]byte, 8)
	_, _ = rand.Read(validationSalt)
	_, _ = rand.Read(keySalt)
	hash := revisionHash(user, validationSalt, nil, r)
	entry := make([]byte, 0, 48)
	entry = append(entry, hash[:32]...)
	entry = append(entry, validationSalt...)
	entry = append(entry, keySalt...)
	keyHash := revisionHash(user, keySalt, nil, r)
	ue := aes256NoPadEncrypt(keyHash[:32], key)
	return entry, ue
}

func aes256OwnerEntries(owner, key, userEntry []byte, r int) ([]byte, []byte) {
	validationSalt := make([]byte, 8)
	keySalt := make([]byte, 8)
	_, _ = rand.Read(validationSalt)
	_, _ = rand.Read(keySalt)
	u48 := userEntry
	if len(u48) > 48 {
		u48 = u48[:48]
	}
	hash := revisionHash(owner, validationSalt, u48, r)
	entry := make([]byte, 0, 48)
	entry = append(entry, hash[:32]...)
	entry = append(entry, validationSalt...)
	entry = append(entry, keySalt...)
	keyHash := revisionHash(owner, keySalt, u48, r)
	oe := aes256NoPadEncrypt(keyHash[:32], key)
	return entry, oe
}

func aes256ECBEncrypt(key, data []byte) []byte {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil
	}
	out := make([]byte, len(data))
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Encrypt(out[i:i+aes.BlockSize], data[i:i+aes.BlockSize])
	}
	return out
}

func rc4Crypt(key, data []byte) []byte {
	if len(key) == 0 {
		return append([]byte(nil), data...)
	}
	var state [256]byte
	for i := 0; i < 256; i++ {
		state[i] = byte(i)
	}
	var j byte
	for i := 0; i < 256; i++ {
		j += state[i] + key[i%len(key)]
		state[i], state[j] = state[j], state[i]
	}
	out := make([]byte, len(data))
	var i, k byte
	for n, b := range data {
		i++
		k += state[i]
		state[i], state[k] = state[k], state[i]
		out[n] = b ^ state[state[i]+state[k]]
	}
	return out
}
