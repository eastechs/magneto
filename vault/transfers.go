package vault

import (
	"fmt"
	"os"
	"path/filepath"
)

func (v *Vault) TransferDir(id int64) (string, error) {
	root, err := v.InternalDir(".magneto-downloads")
	if err != nil {
		return "", err
	}
	if id <= 0 {
		return os.MkdirTemp(root, "anonymous-")
	}
	dir := filepath.Join(root, fmt.Sprintf("job-%d", id))
	return dir, os.MkdirAll(dir, 0700)
}

func (v *Vault) ForgetTransfer(id int64) error {
	if id <= 0 {
		return ErrInvalidPath
	}
	dir, err := v.TransferDir(id)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
