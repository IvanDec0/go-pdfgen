package pdfdoc

import (
	"errors"
	"fmt"
	"strings"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// EncryptionOptions configures document encryption on save.
type EncryptionOptions struct {
	UserPassword  string
	OwnerPassword string
	// Algorithm is one of "aes-128", "aes-256" or "rc4-128".
	Algorithm string
	// Permissions defaults to allowing everything when nil.
	Permissions *pdfcore.Permissions
	// PlainMetadata leaves the XMP metadata stream unencrypted.
	PlainMetadata bool
}

func parseAlgorithm(value string) (pdfcore.EncryptAlgorithm, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "aes", "aes-128", "aes128":
		return pdfcore.EncryptAES128, nil
	case "aes-256", "aes256":
		return pdfcore.EncryptAES256, nil
	case "rc4", "rc4-128", "rc4_128":
		return pdfcore.EncryptRC4_128, nil
	case "rc4-40":
		return pdfcore.EncryptRC4_40, nil
	default:
		return 0, fmt.Errorf("pdfdoc: unsupported encryption algorithm %q", value)
	}
}

// Encrypt schedules the document to be saved with standard encryption.
func (d *Document) Encrypt(opts EncryptionOptions) error {
	algorithm, err := parseAlgorithm(opts.Algorithm)
	if err != nil {
		return err
	}
	permissions := pdfcore.DefaultPermissions()
	if opts.Permissions != nil {
		permissions = *opts.Permissions
	}
	owner := opts.OwnerPassword
	if owner == "" {
		owner = opts.UserPassword
	}
	d.encryptOnSave = &pdfcore.EncryptOptions{
		UserPassword:    opts.UserPassword,
		OwnerPassword:   owner,
		Algorithm:       algorithm,
		Permissions:     permissions,
		EncryptMetadata: !opts.PlainMetadata,
	}
	d.decryptOnSave = false
	d.dirty = true
	return nil
}

// Decrypt schedules the document to be saved without encryption. It fails if
// the document is not encrypted.
func (d *Document) Decrypt() error {
	if !d.file.Encrypted() {
		return errors.New("pdfdoc: document is not encrypted")
	}
	d.encryptOnSave = nil
	d.decryptOnSave = true
	d.dirty = true
	return nil
}

// SetPermissions re-encrypts an encrypted document with new permission flags.
// It requires the document passwords because the encryption key depends on
// them; use Encrypt directly when you have them.
func (d *Document) SetPermissions(permissions pdfcore.Permissions, userPassword, ownerPassword string) error {
	if !d.file.Encrypted() {
		return errors.New("pdfdoc: document is not encrypted")
	}
	return d.Encrypt(EncryptionOptions{
		UserPassword:  userPassword,
		OwnerPassword: ownerPassword,
		Algorithm:     d.EncryptionAlgorithm(),
		Permissions:   &permissions,
	})
}

// EncryptionAlgorithm reports the algorithm of an encrypted document.
func (d *Document) EncryptionAlgorithm() string {
	dict := d.file.EncryptDict()
	if dict == nil {
		return ""
	}
	v, _ := dict.IntValue("V")
	if v == 5 {
		return "aes-256"
	}
	if v == 4 {
		if cf, ok := dict.DictValue("CF"); ok {
			if std, ok := cf.DictValue("StdCF"); ok {
				if cfm, _ := std.NameValue("CFM"); cfm == "AESV2" {
					return "aes-128"
				}
			}
		}
		return "rc4-128"
	}
	return "rc4-128"
}
