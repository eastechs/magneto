package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Claim the name as part of the filesystem operation so web and worker processes
// competing for the same destination cannot overwrite one another.
func claimPath(dir, name, ext string, claim func(string) error) (string, error) {
	if isHiddenInternal(name) || filepath.Base(name) != name || name == "." || name == ".." || name == "" {
		return "", ErrInvalidPath
	}
	stem := strings.TrimSuffix(name, ext)
	for n := 1; ; n++ {
		base := name
		if n > 1 {
			base = fmt.Sprintf("%s (%d)%s", stem, n, ext)
		}
		dst := filepath.Join(dir, base)
		err := claim(dst)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		return dst, nil
	}
}

// MoveUnique publishes a staged file or directory under the first available name.
func MoveUnique(src, dir, name string) (string, error) {
	return claimPath(dir, name, filepath.Ext(name), func(dst string) error {
		return renameExclusive(src, dst)
	})
}
