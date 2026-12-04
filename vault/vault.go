package vault

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/mholt/archives"
)

var (
	ErrInvalidPath        = errors.New("vault: invalid path")
	ErrNotFound           = errors.New("vault: path not found")
	ErrUnsupportedArchive = errors.New("vault: unsupported archive format")
	ErrArchiveLimit       = errors.New("vault: archive exceeded extraction safety limits")
)

const (
	maxExtractBytes int64 = 50 << 30 // 50 GiB safety cap...
	maxExtractFiles int   = 100_000
)

type Entry struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	IsDir     bool      `json:"is_dir"`
	Size      int64     `json:"size"`
	ModTime   time.Time `json:"mod_time"`
	Extension string    `json:"extension"`
	IsArchive bool      `json:"is_archive"`
	ItemCount int       `json:"item_count,omitempty"`
}

type DiskStats struct {
	StoragePath string `json:"storage_path"`
	UsedBytes   int64  `json:"used_bytes"`
	FreeBytes   int64  `json:"free_bytes"`
	TotalBytes  int64  `json:"total_bytes"`
}

type Vault struct {
	root string
}

func New(root string) *Vault {
	cleaned := filepath.Clean(root)
	if cleaned == "" || cleaned == "." {
		cleaned = "storage/magneto"
	}

	return &Vault{root: cleaned}
}

func (v *Vault) Root() string {
	return v.root
}

func (v *Vault) EnsureRoot() (string, error) {
	absRoot, err := filepath.Abs(v.root)
	if err != nil {
		return "", fmt.Errorf("resolve vault root: %w", err)
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return "", fmt.Errorf("create vault root: %w", err)
	}

	return absRoot, nil
}

func (v *Vault) Resolve(rel string) (string, string, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return "", "", err
	}

	norm := NormalizeRel(rel)
	if strings.HasPrefix(norm, "..") || filepath.IsAbs(rel) {
		return "", "", ErrInvalidPath
	}

	target := absRoot
	if norm != "" {
		target = filepath.Join(absRoot, filepath.FromSlash(norm))
	}

	relCheck, err := filepath.Rel(absRoot, target)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", ErrInvalidPath
	}

	return target, norm, nil
}

func (v *Vault) Relative(absPath string) (string, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return "", err
	}

	absTarget, err := filepath.Abs(absPath)
	if err != nil {
		return "", err
	}

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	if rel == "." {
		return "", nil
	}

	return filepath.ToSlash(rel), nil
}

func (v *Vault) List(rel string) ([]Entry, error) {
	absDir, normDir, err := v.Resolve(rel)
	if err != nil {
		return nil, err
	}

	dirEntries, err := os.ReadDir(absDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read directory: %w", err)
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if strings.HasPrefix(name, ".magneto") {
			continue
		}

		info, err := de.Info()
		if err != nil {
			continue
		}

		entryRel := name
		if normDir != "" {
			entryRel = normDir + "/" + name
		}

		entry := Entry{
			Name:    name,
			Path:    entryRel,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}

		if entry.IsDir {
			if sub, err := os.ReadDir(filepath.Join(absDir, name)); err == nil {
				entry.ItemCount = len(sub)
			}
			entry.Size = dirSize(filepath.Join(absDir, name))
		} else {
			entry.Extension = strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
			entry.IsArchive = IsArchive(name)
		}

		entries = append(entries, entry)
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})

	return entries, nil
}

func (v *Vault) MakeDir(rel string) (string, error) {
	absPath, norm, err := v.Resolve(rel)
	if err != nil {
		return "", err
	}
	if norm == "" {
		return "", ErrInvalidPath
	}
	if err := os.MkdirAll(absPath, 0o755); err != nil {
		return "", fmt.Errorf("create directory: %w", err)
	}

	return norm, nil
}

func (v *Vault) Delete(rel string) error {
	absPath, norm, err := v.Resolve(rel)
	if err != nil {
		return err
	}
	if norm == "" {
		return ErrInvalidPath
	}
	if _, err := os.Lstat(absPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}

	return os.RemoveAll(absPath)
}

func (v *Vault) EnsureDir(rel string) (string, error) {
	absPath, _, err := v.Resolve(rel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absPath, 0o755); err != nil {
		return "", fmt.Errorf("ensure directory: %w", err)
	}

	return absPath, nil
}

func (v *Vault) Stats() (DiskStats, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return DiskStats{}, err
	}

	stats := DiskStats{
		StoragePath: absRoot,
		UsedBytes:   dirSize(absRoot),
	}

	var fsStat syscall.Statfs_t
	if err := syscall.Statfs(absRoot, &fsStat); err == nil {
		blockSize := uint64(fsStat.Bsize)
		stats.TotalBytes = int64(fsStat.Blocks * blockSize)
		stats.FreeBytes = int64(fsStat.Bavail * blockSize)
	}

	return stats, nil
}

func (v *Vault) FindArchives(rel string) ([]string, error) {
	absPath, norm, err := v.Resolve(rel)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		if IsArchive(info.Name()) {
			return []string{norm}, nil
		}
		return nil, nil
	}

	var found []string
	err = filepath.WalkDir(absPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".magneto") {
				return filepath.SkipDir
			}
			return nil
		}
		if IsArchive(d.Name()) {
			relPath, err := v.Relative(p)
			if err == nil {
				found = append(found, relPath)
			}
		}
		return nil
	})

	return found, err
}

func (v *Vault) ExtractArchive(ctx context.Context, relArchive string) (string, error) {
	absArchive, normArchive, err := v.Resolve(relArchive)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(absArchive)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	if info.IsDir() || !IsArchive(info.Name()) {
		return "", ErrUnsupportedArchive
	}

	file, err := os.Open(absArchive)
	if err != nil {
		return "", fmt.Errorf("open archive: %w", err)
	}
	defer file.Close()

	format, input, err := archives.Identify(ctx, info.Name(), file)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsupportedArchive, err)
	}

	destBaseName := stripArchiveExt(info.Name())
	parentRel := path.Dir(normArchive)
	if parentRel == "." {
		parentRel = ""
	}

	destRel := uniqueDirRel(v, parentRel, destBaseName)
	absDest, _, err := v.Resolve(destRel)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return "", fmt.Errorf("create extract directory: %w", err)
	}

	switch extractor := format.(type) {
	case archives.Extractor:
		var totalBytes int64
		var fileCount int

		err = extractor.Extract(ctx, input, func(ctx context.Context, f archives.FileInfo) error {
			if err := ctx.Err(); err != nil {
				return err
			}

			fileCount++
			if fileCount > maxExtractFiles {
				return ErrArchiveLimit
			}

			cleanName := filepath.Clean(filepath.FromSlash(f.NameInArchive))
			if cleanName == "." || cleanName == "" {
				return nil
			}
			if filepath.IsAbs(cleanName) || cleanName == ".." || strings.HasPrefix(cleanName, ".."+string(filepath.Separator)) {
				return fmt.Errorf("%w: %s", ErrInvalidPath, f.NameInArchive)
			}

			// Skip symlinks and special device nodes for safety...
			if f.Mode()&os.ModeSymlink != 0 {
				return nil
			}

			targetPath := filepath.Join(absDest, cleanName)
			relCheck, relErr := filepath.Rel(absDest, targetPath)
			if relErr != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
				return fmt.Errorf("%w: %s", ErrInvalidPath, f.NameInArchive)
			}

			if f.IsDir() {
				return os.MkdirAll(targetPath, 0o755)
			}

			if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
				return err
			}

			src, err := f.Open()
			if err != nil {
				return err
			}
			defer src.Close()

			dst, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			defer dst.Close()

			remaining := maxExtractBytes - totalBytes
			if remaining < 0 {
				return ErrArchiveLimit
			}
			written, err := io.Copy(dst, io.LimitReader(src, remaining+1))
			if err != nil {
				return err
			}
			totalBytes += written
			if totalBytes > maxExtractBytes {
				return ErrArchiveLimit
			}

			return nil
		})
		if err != nil {
			_ = os.RemoveAll(absDest)
			return "", fmt.Errorf("extract archive: %w", err)
		}

		return destRel, nil

	case archives.Decompressor:
		rc, err := extractor.OpenReader(input)
		if err != nil {
			_ = os.RemoveAll(absDest)
			return "", fmt.Errorf("open compressed stream: %w", err)
		}
		defer rc.Close()

		outName := stripArchiveExt(info.Name())
		if outName == "" {
			outName = "extracted"
		}
		dstPath := filepath.Join(absDest, filepath.Base(outName))
		dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			_ = os.RemoveAll(absDest)
			return "", err
		}
		defer dst.Close()

		written, err := io.Copy(dst, io.LimitReader(rc, maxExtractBytes+1))
		if err != nil {
			_ = os.RemoveAll(absDest)
			return "", fmt.Errorf("decompress file: %w", err)
		}
		if written > maxExtractBytes {
			_ = os.RemoveAll(absDest)
			return "", ErrArchiveLimit
		}

		return destRel, nil

	default:
		_ = os.RemoveAll(absDest)
		return "", ErrUnsupportedArchive
	}
}

func (v *Vault) StreamZip(ctx context.Context, relPaths []string, w io.Writer) error {
	if len(relPaths) == 0 {
		return ErrInvalidPath
	}

	type resolvedItem struct {
		abs  string
		norm string
		info os.FileInfo
	}

	items := make([]resolvedItem, 0, len(relPaths))
	for _, rel := range relPaths {
		abs, norm, err := v.Resolve(rel)
		if err != nil {
			return err
		}
		info, err := os.Stat(abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrNotFound
			}
			return err
		}
		items = append(items, resolvedItem{abs: abs, norm: norm, info: info})
	}

	zw := zip.NewWriter(w)
	defer zw.Close()

	singleDir := len(items) == 1 && items[0].info.IsDir()

	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !item.info.IsDir() {
			if err := writeZipFile(zw, item.abs, filepath.Base(item.abs), item.info); err != nil {
				return err
			}
			continue
		}

		basePrefix := filepath.Base(item.abs)
		if item.norm == "" || singleDir {
			basePrefix = ""
		}

		err := filepath.WalkDir(item.abs, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if strings.HasPrefix(d.Name(), ".magneto") {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}

			relToItem, err := filepath.Rel(item.abs, p)
			if err != nil {
				return err
			}
			zipPath := filepath.ToSlash(relToItem)
			if basePrefix != "" {
				zipPath = path.Join(basePrefix, zipPath)
			}

			info, err := d.Info()
			if err != nil {
				return err
			}

			return writeZipFile(zw, p, zipPath, info)
		})
		if err != nil {
			return err
		}
	}

	return zw.Close()
}

func writeZipFile(zw *zip.Writer, absPath, zipPath string, info os.FileInfo) error {
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name = zipPath
	// Store already-compressed media/archives uncompressed for fast streaming...
	if isPreCompressed(zipPath) {
		header.Method = zip.Store
	} else {
		header.Method = zip.Deflate
	}

	dst, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}

	src, err := os.Open(absPath)
	if err != nil {
		return err
	}
	defer src.Close()

	_, err = io.Copy(dst, src)

	return err
}

func IsArchive(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{
		".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tar.lz4",
		".tgz", ".tbz2", ".txz", ".tzst",
		".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".zst",
	} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}

	return false
}

func NormalizeRel(rel string) string {
	trimmed := strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	trimmed = strings.TrimLeft(trimmed, "/")
	if trimmed == "" || trimmed == "." {
		return ""
	}

	cleaned := path.Clean(trimmed)
	if cleaned == "." {
		return ""
	}

	return cleaned
}

func SanitizeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "\x00", "")
	name = strings.Trim(name, ". ")
	if name == "" {
		return "download"
	}
	if len(name) > 180 {
		name = name[:180]
	}

	return name
}

func stripArchiveExt(name string) string {
	lower := strings.ToLower(name)
	for _, suffix := range []string{
		".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst", ".tar.lz4",
		".tgz", ".tbz2", ".txz", ".tzst",
		".zip", ".rar", ".7z", ".tar", ".gz", ".bz2", ".xz", ".zst",
	} {
		if strings.HasSuffix(lower, suffix) {
			return strings.TrimSuffix(name, name[len(name)-len(suffix):])
		}
	}

	return name
}

func uniqueDirRel(v *Vault, parentRel, baseName string) string {
	baseName = SanitizeName(baseName)
	candidate := baseName
	if parentRel != "" {
		candidate = parentRel + "/" + baseName
	}

	abs, _, err := v.Resolve(candidate)
	if err == nil {
		if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
			return candidate
		}
	}

	for i := 2; i < 1000; i++ {
		next := fmt.Sprintf("%s (%d)", baseName, i)
		if parentRel != "" {
			next = parentRel + "/" + next
		}
		abs, _, err := v.Resolve(next)
		if err == nil {
			if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
				return next
			}
		}
	}

	return candidate
}

func isPreCompressed(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".zip", ".gz", ".bz2", ".xz", ".zst", ".7z", ".rar",
		".mp4", ".mkv", ".mov", ".avi", ".webm", ".mp3", ".flac", ".aac", ".ogg",
		".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif", ".pdf", ".dmg", ".iso":
		return true
	default:
		return false
	}
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})

	return total
}
