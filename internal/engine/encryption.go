package engine

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/security"
)

func normalizeEncryptionOptions(opts *core.EncryptionOptions) (*core.EncryptionOptions, error) {
	if opts == nil {
		return nil, nil
	}
	algorithm, ok := security.NormalizeAlgorithm(opts.Algorithm)
	if !ok {
		return nil, core.NewError("encryption", fmt.Sprintf("unsupported encryption algorithm %q", opts.Algorithm), core.ErrInvalidOption)
	}
	resolved := *opts
	resolved.Algorithm = algorithm
	if resolved.Permissions != nil {
		permissions := *resolved.Permissions
		resolved.Permissions = &permissions
	}
	return &resolved, nil
}

// SetEncryption configures standard PDF encryption. It must be called before
// finalization; invalid algorithms record a typed sticky error.
func (d *Document) SetEncryption(opts core.EncryptionOptions) error {
	if !d.ready("set encryption") {
		return d.err
	}
	resolved, err := normalizeEncryptionOptions(&opts)
	if err != nil {
		return d.failErr("set encryption", err)
	}
	d.encryption = resolved
	return nil
}

func (d *Document) encryptionHandler() (*security.Handler, error) {
	if d.encryption == nil {
		return nil, nil
	}
	permissions := core.DefaultPermissions()
	if d.encryption.Permissions != nil {
		permissions = *d.encryption.Permissions
	}
	handler, err := security.NewHandler(
		d.encryption.UserPassword,
		d.encryption.OwnerPassword,
		d.encryption.Algorithm,
		permissions,
		d.deterministic,
	)
	if err != nil {
		return nil, d.failErr("encryption", err)
	}
	return handler, nil
}
