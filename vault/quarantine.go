package vault

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Match equivalent spellings on case-insensitive and Unicode-normalizing volumes.
func SharePathKey(rel string) string {
	key := norm.NFC.String(cases.Fold().String(norm.NFC.String(rel)))
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

func (v *Vault) ShareAncestors(rel string) ([]string, error) {
	abs, original, err := v.Resolve(rel)
	if err != nil {
		return nil, err
	}
	canonical, err := v.Relative(abs)
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, name := range []string{original, canonical} {
		for name != "." && name != "" {
			keys = append(keys, name)
			name = path.Dir(name)
		}
		if canonical == original {
			break
		}
	}
	return keys, nil
}

// The folded key narrows database lookups. On case-sensitive filesystems two
// names sharing that key can still identify different files.
func (v *Vault) SameSharePath(a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	if SharePathKey(a) != SharePathKey(b) {
		return false, nil
	}
	root, err := v.EnsureRoot()
	if err != nil {
		return false, err
	}
	stat := func(rel string) (os.FileInfo, error) {
		return os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
	}
	first, err := stat(a)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	second, err := stat(b)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return os.SameFile(first, second), nil
}

func (v *Vault) QuarantineLock(id int64) (func(), error) {
	return v.lock(fmt.Sprintf("transfer-%d.lock", id))
}
func (v *Vault) WorkLock(id int64) (func(), error) {
	return v.lock(fmt.Sprintf("worker-%d.lock", id))
}
func (v *Vault) lock(name string) (func(), error) {
	dir, err := v.InternalDir(".magneto-locks")
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("transfer operation already in progress or unavailable: %w", err)
	}
	return sync.OnceFunc(func() { _ = f.Close() }), nil
}

func (v *Vault) HeldPath(id int64) (string, error) {
	if id <= 0 {
		return "", ErrInvalidPath
	}
	dir, err := v.InternalDir(".magneto-quarantine")
	if err != nil {
		return "", err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, strconv.FormatInt(id, 10)), nil
}

func (v *Vault) Hold(id int64, rel string) error {
	dst, err := v.HeldPath(id)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	src, norm, err := v.Resolve(rel)
	if err != nil {
		return err
	}
	if norm == "" || strings.TrimSpace(rel) == "" {
		return ErrInvalidPath
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return ErrInvalidPath
	}
	return renameExclusive(src, dst)
}

func (v *Vault) ReleaseHeld(id int64, rel string) error {
	src, err := v.HeldPath(id)
	if err != nil {
		return err
	}
	dst, norm, err := v.Resolve(rel)
	if err != nil {
		return err
	}
	if norm == "" {
		return ErrInvalidPath
	}
	if _, err := v.EnsureDir(path.Dir(norm)); err != nil {
		return err
	}
	return renameExclusive(src, dst)
}
