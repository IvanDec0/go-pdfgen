// Package security implements the PDF Standard Security Handler (revisions 3
// and 4) with RC4-128 and AES-128 encryption for the pdfgen document engine.
package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/core"
)

var passwordPadding = [32]byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41,
	0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80,
	0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

// NormalizeAlgorithm validates and canonicalizes an encryption algorithm name.
func NormalizeAlgorithm(algorithm core.EncryptionAlgorithm) (core.EncryptionAlgorithm, bool) {
	switch strings.ToLower(strings.TrimSpace(string(algorithm))) {
	case "", "aes", "aes-128", "aes128":
		return core.EncryptionAES128, true
	case "rc4", "rc4-128", "rc4_128":
		return core.EncryptionRC4_128, true
	default:
		return "", false
	}
}

// Handler holds the derived keys and encrypted dictionary values for one
// encrypted document. It implements pdfobj.Encrypter.
type Handler struct {
	algorithm     core.EncryptionAlgorithm
	fileKey       []byte
	ownerEntry    [32]byte
	userEntry     [32]byte
	permissions   int32
	fileID        [16]byte
	deterministic bool
	ivCounter     map[int]uint32
}

// NewHandler derives the standard security handler values for the given
// passwords, algorithm and permissions. When deterministic is true, the file
// ID and AES IVs are derived deterministically from the inputs and object
// numbers so repeated generation produces identical bytes.
func NewHandler(userPassword, ownerPassword string, algorithm core.EncryptionAlgorithm, permissions core.Permissions, deterministic bool) (*Handler, error) {
	alg, ok := NormalizeAlgorithm(algorithm)
	if !ok {
		return nil, fmt.Errorf("unsupported encryption algorithm %q", algorithm)
	}
	handler := &Handler{
		algorithm:     alg,
		permissions:   permissionValue(permissions),
		deterministic: deterministic,
		ivCounter:     make(map[int]uint32),
	}
	user := passwordBytes(userPassword)
	owner := passwordBytes(ownerPassword)
	if len(owner) == 0 {
		owner = user
	}
	id, err := makeFileID(deterministic, user, owner, handler.permissions, alg)
	if err != nil {
		return nil, err
	}
	handler.fileID = id
	handler.ownerEntry = computeOwnerEntry(owner, user, 16)
	handler.fileKey = computeFileKey(user, handler.ownerEntry, handler.permissions, id, 16, true)
	handler.userEntry = computeUserEntry(handler.fileKey, id)
	return handler, nil
}

// FileID returns the 16-byte file identifier written to the trailer /ID.
func (h *Handler) FileID() []byte {
	id := make([]byte, len(h.fileID))
	copy(id, h.fileID[:])
	return id
}

// EncryptDictionary returns the body of the /Encrypt dictionary.
func (h *Handler) EncryptDictionary() string {
	o := "<" + strings.ToUpper(hex.EncodeToString(h.ownerEntry[:])) + ">"
	u := "<" + strings.ToUpper(hex.EncodeToString(h.userEntry[:])) + ">"
	if h.algorithm == core.EncryptionAES128 {
		return fmt.Sprintf(
			"<< /Filter /Standard /V 4 /R 4 /Length 128 /O %s /U %s /P %d /EncryptMetadata true /CF << /StdCF << /CFM /AESV2 /AuthEvent /DocOpen /Length 16 >> >> /StmF /StdCF /StrF /StdCF >>",
			o, u, h.permissions)
	}
	return fmt.Sprintf("<< /Filter /Standard /V 2 /R 3 /Length 128 /O %s /U %s /P %d >>", o, u, h.permissions)
}

// EncryptString encrypts a string value belonging to object objNum.
func (h *Handler) EncryptString(objNum int, plain []byte) []byte {
	if h.algorithm == core.EncryptionRC4_128 {
		return rc4Crypt(h.objectKey(objNum), plain)
	}
	return h.aesEncrypt(objNum, plain)
}

// EncryptStream encrypts stream data belonging to object objNum.
func (h *Handler) EncryptStream(objNum int, plain []byte) []byte {
	if h.algorithm == core.EncryptionRC4_128 {
		return rc4Crypt(h.objectKey(objNum), plain)
	}
	return h.aesEncrypt(objNum, plain)
}

func (h *Handler) objectKey(objNum int) []byte {
	digest := md5.New()
	digest.Write(h.fileKey)
	var tail [5]byte
	tail[0] = byte(objNum)
	tail[1] = byte(objNum >> 8)
	tail[2] = byte(objNum >> 16)
	digest.Write(tail[:])
	if h.algorithm == core.EncryptionAES128 {
		digest.Write([]byte("sAlT"))
	}
	sum := digest.Sum(nil)
	length := len(h.fileKey) + 5
	if length > 16 {
		length = 16
	}
	key := make([]byte, length)
	copy(key, sum[:length])
	return key
}

func (h *Handler) aesEncrypt(objNum int, plain []byte) []byte {
	iv := h.nextIV(objNum)
	block, err := aes.NewCipher(h.objectKey(objNum))
	if err != nil {
		return append([]byte(nil), plain...)
	}
	padLength := aes.BlockSize - len(plain)%aes.BlockSize
	padded := make([]byte, len(plain)+padLength)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(padLength)
	}
	out := make([]byte, aes.BlockSize+len(padded))
	copy(out, iv)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out[aes.BlockSize:], padded)
	return out
}

func (h *Handler) nextIV(objNum int) []byte {
	if h.deterministic {
		h.ivCounter[objNum]++
		digest := sha256.New()
		digest.Write([]byte("pdfgen-iv"))
		digest.Write(h.fileKey)
		var counter [8]byte
		binary.LittleEndian.PutUint32(counter[0:4], uint32(objNum))
		binary.LittleEndian.PutUint32(counter[4:8], h.ivCounter[objNum])
		digest.Write(counter[:])
		sum := digest.Sum(nil)
		return append([]byte(nil), sum[:aes.BlockSize]...)
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		h.ivCounter[objNum]++
		digest := sha256.New()
		digest.Write([]byte("pdfgen-iv-fallback"))
		digest.Write(h.fileKey)
		var counter [8]byte
		binary.LittleEndian.PutUint32(counter[0:4], uint32(objNum))
		binary.LittleEndian.PutUint32(counter[4:8], h.ivCounter[objNum])
		digest.Write(counter[:])
		sum := digest.Sum(nil)
		return append([]byte(nil), sum[:aes.BlockSize]...)
	}
	return iv
}

func makeFileID(deterministic bool, user, owner []byte, permissions int32, algorithm core.EncryptionAlgorithm) ([16]byte, error) {
	var id [16]byte
	if deterministic {
		digest := sha256.New()
		digest.Write([]byte("pdfgen-file-id"))
		digest.Write(user)
		digest.Write([]byte{0})
		digest.Write(owner)
		digest.Write([]byte{0})
		var p [4]byte
		binary.LittleEndian.PutUint32(p[:], uint32(permissions))
		digest.Write(p[:])
		digest.Write([]byte(algorithm))
		sum := digest.Sum(nil)
		copy(id[:], sum[:16])
		return id, nil
	}
	if _, err := rand.Read(id[:]); err != nil {
		return id, fmt.Errorf("generate file id: %w", err)
	}
	return id, nil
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

func permissionValue(p core.Permissions) int32 {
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

func computeOwnerEntry(owner, user []byte, keyLength int) [32]byte {
	digest := md5.Sum(padPassword(owner))
	for i := 0; i < 50; i++ {
		digest = md5.Sum(digest[:])
	}
	key := make([]byte, keyLength)
	copy(key, digest[:keyLength])
	encrypted := rc4Crypt(key, padPassword(user))
	for i := 1; i <= 19; i++ {
		roundKey := make([]byte, keyLength)
		for j := range roundKey {
			roundKey[j] = key[j] ^ byte(i)
		}
		encrypted = rc4Crypt(roundKey, encrypted)
	}
	var out [32]byte
	copy(out[:], encrypted)
	return out
}

func computeFileKey(user []byte, ownerEntry [32]byte, permissions int32, fileID [16]byte, keyLength int, encryptMetadata bool) []byte {
	digest := md5.New()
	digest.Write(padPassword(user))
	digest.Write(ownerEntry[:])
	var p [4]byte
	binary.LittleEndian.PutUint32(p[:], uint32(permissions))
	digest.Write(p[:])
	digest.Write(fileID[:])
	if !encryptMetadata {
		digest.Write([]byte{0xFF, 0xFF, 0xFF, 0xFF})
	}
	sum := digest.Sum(nil)
	for i := 0; i < 50; i++ {
		next := md5.Sum(sum[:keyLength])
		sum = next[:]
	}
	key := make([]byte, keyLength)
	copy(key, sum[:keyLength])
	return key
}

func computeUserEntry(fileKey []byte, fileID [16]byte) [32]byte {
	digest := md5.New()
	digest.Write(passwordPadding[:])
	digest.Write(fileID[:])
	sum := digest.Sum(nil)
	encrypted := append([]byte(nil), sum...)
	for i := 0; i < 20; i++ {
		roundKey := make([]byte, len(fileKey))
		for j := range roundKey {
			roundKey[j] = fileKey[j] ^ byte(i)
		}
		encrypted = rc4Crypt(roundKey, encrypted)
	}
	var out [32]byte
	copy(out[:], encrypted)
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
