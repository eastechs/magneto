//go:build !darwin && !linux

package vault

import "os"

func renameExclusive(src, dst string) error {
	if err := os.Link(src, dst); err != nil {
		return err
	}
	return os.Remove(src)
}
