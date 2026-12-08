package vault

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"encoding/hex"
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
	ErrAlreadyExists      = errors.New("vault: destination already exists")
	ErrUnsupportedArchive = errors.New("vault: unsupported archive format")
	ErrArchiveLimit       = errors.New("vault: archive exceeded extraction safety limits")
	ErrLowDiskSpace       = errors.New("vault: insufficient free disk space")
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
	TrashBytes  int64  `json:"trash_bytes"`
	FreeBytes   int64  `json:"free_bytes"`
	TotalBytes  int64  `json:"total_bytes"`
}

type TrashEntry struct {
	TrashKey     string
	OriginalPath string
	Name         string
	IsDir        bool
	SizeBytes    int64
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
	if realRoot, err := filepath.EvalSymlinks(absRoot); err == nil {
		return realRoot, nil
	}

	return absRoot, nil
}

func (v *Vault) InternalDir(name string) (string, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return "", err
	}
	safe := filepath.Base(strings.TrimSpace(name))
	if safe == "" || safe == "." || safe == ".." || !strings.HasPrefix(safe, ".magneto") {
		return "", ErrInvalidPath
	}

	dir := filepath.Join(absRoot, safe)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create internal directory: %w", err)
	}

	return dir, nil
}

func (v *Vault) Resolve(rel string) (string, string, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return "", "", err
	}

	if filepath.IsAbs(rel) {
		return "", "", ErrInvalidPath
	}

	norm := NormalizeRel(rel)
	if strings.HasPrefix(norm, "..") || hasReservedSegment(norm) {
		return "", "", ErrInvalidPath
	}

	target := absRoot
	if norm != "" {
		target = filepath.Join(absRoot, filepath.FromSlash(norm))
	}

	if !isWithinRoot(absRoot, target) {
		return "", "", ErrInvalidPath
	}

	// Ensure existing symlinks along the path cannot escape absRoot...
	if err := verifyNoSymlinkEscape(absRoot, target); err != nil {
		return "", "", err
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
	if realTarget, err := filepath.EvalSymlinks(absTarget); err == nil {
		absTarget = realTarget
	}

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrInvalidPath
	}
	if rel == "." {
		return "", nil
	}

	slashRel := filepath.ToSlash(rel)
	if hasReservedSegment(slashRel) {
		return "", ErrInvalidPath
	}

	return slashRel, nil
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
		if isHiddenInternal(name) {
			continue
		}
		if de.Type()&os.ModeSymlink != 0 {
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
			entry.ItemCount = countVisibleItems(filepath.Join(absDir, name))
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

func (v *Vault) Rename(relPath, newName string) (string, error) {
	absSrc, normSrc, err := v.Resolve(relPath)
	if err != nil {
		return "", err
	}
	if normSrc == "" {
		return "", ErrInvalidPath
	}
	if _, err := os.Lstat(absSrc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}

	safeName := SanitizeName(newName)
	parentRel := path.Dir(normSrc)
	if parentRel == "." {
		parentRel = ""
	}
	destRel := safeName
	if parentRel != "" {
		destRel = parentRel + "/" + safeName
	}
	if destRel == normSrc {
		return normSrc, nil
	}

	absDst, _, err := v.Resolve(destRel)
	if err != nil {
		return "", err
	}
	if _, err := os.Lstat(absDst); err == nil {
		return "", ErrAlreadyExists
	}
	if err := os.Rename(absSrc, absDst); err != nil {
		return "", fmt.Errorf("rename entry: %w", err)
	}

	return destRel, nil
}

func (v *Vault) Move(relPaths []string, destDirRel string) error {
	if len(relPaths) == 0 {
		return ErrInvalidPath
	}

	absDestDir, normDest, err := v.Resolve(destDirRel)
	if err != nil {
		return err
	}
	destInfo, err := os.Stat(absDestDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	if !destInfo.IsDir() {
		return ErrInvalidPath
	}

	for _, rel := range relPaths {
		absSrc, normSrc, err := v.Resolve(rel)
		if err != nil {
			return err
		}
		if normSrc == "" {
			return ErrInvalidPath
		}
		if normSrc == normDest || strings.HasPrefix(normDest, normSrc+"/") {
			return ErrInvalidPath
		}
		if _, err := os.Lstat(absSrc); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ErrNotFound
			}
			return err
		}

		base := path.Base(normSrc)
		targetRel := base
		if normDest != "" {
			targetRel = normDest + "/" + base
		}
		if targetRel == normSrc {
			continue
		}

		absTarget, _, err := v.Resolve(targetRel)
		if err != nil {
			return err
		}
		if _, err := os.Lstat(absTarget); err == nil {
			return ErrAlreadyExists
		}
		if err := os.Rename(absSrc, absTarget); err != nil {
			return fmt.Errorf("move %s: %w", normSrc, err)
		}
	}

	return nil
}

func (v *Vault) Search(query string) ([]Entry, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return nil, err
	}

	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return v.List("")
	}

	var matches []Entry
	err = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if p == absRoot {
			return nil
		}
		if isHiddenInternal(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if !strings.Contains(strings.ToLower(d.Name()), needle) {
			return nil
		}

		relPath, relErr := v.Relative(p)
		if relErr != nil {
			return nil
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return nil
		}

		entry := Entry{
			Name:    d.Name(),
			Path:    relPath,
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if entry.IsDir {
			entry.ItemCount = countVisibleItems(p)
			entry.Size = dirSize(p)
		} else {
			entry.Extension = strings.TrimPrefix(strings.ToLower(filepath.Ext(d.Name())), ".")
			entry.IsArchive = IsArchive(d.Name())
		}
		matches = append(matches, entry)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].IsDir != matches[j].IsDir {
			return matches[i].IsDir
		}
		return strings.ToLower(matches[i].Name) < strings.ToLower(matches[j].Name)
	})

	return matches, nil
}

func (v *Vault) ListFolders() ([]string, error) {
	absRoot, err := v.EnsureRoot()
	if err != nil {
		return nil, err
	}

	folders := []string{""}
	_ = filepath.WalkDir(absRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == absRoot || !d.IsDir() {
			return nil
		}
		if isHiddenInternal(d.Name()) || d.Type()&os.ModeSymlink != 0 {
			return filepath.SkipDir
		}
		if rel, err := v.Relative(p); err == nil && rel != "" {
			folders = append(folders, rel)
		}
		return nil
	})

	sort.Strings(folders)
	return folders, nil
}

func (v *Vault) CheckFreeSpace(minFreeBytes int64) error {
	if minFreeBytes <= 0 {
		return nil
	}
	stats, err := v.Stats()
	if err != nil {
		return err
	}
	if stats.TotalBytes > 0 && stats.FreeBytes < minFreeBytes {
		return fmt.Errorf("%w: %d MB free, need at least %d MB free", ErrLowDiskSpace, stats.FreeBytes>>20, minFreeBytes>>20)
	}
	return nil
}

func (v *Vault) PruneOldestUntilFree(relDir string, minFreeBytes int64) (int, error) {
	if minFreeBytes <= 0 {
		return 0, nil
	}
	if err := v.CheckFreeSpace(minFreeBytes); err == nil {
		return 0, nil
	}

	entries, err := v.List(relDir)
	if err != nil {
		return 0, err
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].ModTime.Before(entries[j].ModTime)
	})

	removed := 0
	for _, entry := range entries {
		if err := v.Delete(entry.Path); err != nil {
			continue
		}
		removed++
		if err := v.CheckFreeSpace(minFreeBytes); err == nil {
			break
		}
	}

	return removed, nil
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
		TrashBytes:  rawDirSize(filepath.Join(absRoot, ".magneto-trash")),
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

	info, err := os.Lstat(absPath)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, ErrInvalidPath
	}
	if !info.IsDir() {
		if !isHiddenInternal(info.Name()) && IsArchive(info.Name()) {
			return []string{norm}, nil
		}
		return nil, nil
	}

	var found []string
	err = filepath.WalkDir(absPath, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if isHiddenInternal(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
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

	info, err := os.Lstat(absArchive)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", ErrInvalidPath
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

			// Normalize Windows backslashes before cleaning so traversal is caught on Linux too...
			rawName := strings.ReplaceAll(f.NameInArchive, "\\", "/")
			if strings.HasPrefix(rawName, "/") {
				return fmt.Errorf("%w: %s", ErrInvalidPath, f.NameInArchive)
			}
			cleanSlash := path.Clean(rawName)
			if cleanSlash == "." || cleanSlash == "" {
				return nil
			}
			if cleanSlash == ".." || strings.HasPrefix(cleanSlash, "../") || hasReservedSegment(cleanSlash) {
				return fmt.Errorf("%w: %s", ErrInvalidPath, f.NameInArchive)
			}

			cleanName := filepath.FromSlash(cleanSlash)
			if filepath.IsAbs(cleanName) {
				return fmt.Errorf("%w: %s", ErrInvalidPath, f.NameInArchive)
			}

			// Skip symlinks and non-regular special device/FIFO nodes for safety...
			if f.Mode()&os.ModeSymlink != 0 || (!f.IsDir() && !f.Mode().IsRegular()) {
				return nil
			}

			targetPath := filepath.Join(absDest, cleanName)
			if !isWithinRoot(absDest, targetPath) {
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

		outName := SanitizeName(stripArchiveExt(info.Name()))
		dstPath := filepath.Join(absDest, outName)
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

type ZipEntry struct {
	AbsPath string
	ZipPath string
	Info    os.FileInfo
	Size    int64
}

type ZipPlan struct {
	Entries    []ZipEntry
	TotalBytes int64
}

func (v *Vault) PlanZip(ctx context.Context, relPaths []string) (ZipPlan, error) {
	if len(relPaths) == 0 {
		return ZipPlan{}, ErrInvalidPath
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
			return ZipPlan{}, err
		}
		info, err := os.Lstat(abs)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ZipPlan{}, ErrNotFound
			}
			return ZipPlan{}, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ZipPlan{}, ErrInvalidPath
		}
		items = append(items, resolvedItem{abs: abs, norm: norm, info: info})
	}

	singleDir := len(items) == 1 && items[0].info.IsDir()
	seen := make(map[string]int)

	uniqueZipName := func(candidate string) string {
		if count, exists := seen[candidate]; !exists {
			seen[candidate] = 1
			return candidate
		} else {
			seen[candidate] = count + 1
			ext := path.Ext(candidate)
			stem := strings.TrimSuffix(candidate, ext)
			return fmt.Sprintf("%s (%d)%s", stem, count+1, ext)
		}
	}

	var entries []ZipEntry
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return ZipPlan{}, err
		}

		if !item.info.IsDir() {
			if isHiddenInternal(filepath.Base(item.abs)) {
				continue
			}
			entries = append(entries, ZipEntry{
				AbsPath: item.abs,
				ZipPath: uniqueZipName(filepath.Base(item.abs)),
				Info:    item.info,
				Size:    item.info.Size(),
			})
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
			if isHiddenInternal(d.Name()) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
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

			entries = append(entries, ZipEntry{
				AbsPath: p,
				ZipPath: uniqueZipName(zipPath),
				Info:    info,
				Size:    info.Size(),
			})
			return nil
		})
		if err != nil {
			return ZipPlan{}, err
		}
	}

	return ZipPlan{
		Entries:    entries,
		TotalBytes: exactStoreZipSize(entries),
	}, nil
}

func (v *Vault) StreamZip(ctx context.Context, relPaths []string, w io.Writer) error {
	plan, err := v.PlanZip(ctx, relPaths)
	if err != nil {
		return err
	}
	return v.StreamZipPlan(ctx, plan, w)
}

func (v *Vault) StreamZipPlan(ctx context.Context, plan ZipPlan, w io.Writer) error {
	zw := zip.NewWriter(w)
	defer zw.Close()

	for _, entry := range plan.Entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := writeStoredZipFile(zw, entry); err != nil {
			return err
		}
	}

	return zw.Close()
}

func writeStoredZipFile(zw *zip.Writer, entry ZipEntry) error {
	header, err := zip.FileInfoHeader(entry.Info)
	if err != nil {
		return err
	}
	header.Name = entry.ZipPath
	header.Method = zip.Store

	dst, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}

	src, err := os.Open(entry.AbsPath)
	if err != nil {
		return err
	}
	defer src.Close()

	written, err := io.Copy(dst, io.LimitReader(src, entry.Size))
	if err != nil {
		return err
	}
	if written != entry.Size {
		return fmt.Errorf("file %q changed size while streaming zip", entry.ZipPath)
	}

	return nil
}

// exactStoreZipSize computes the exact byte count emitted by Go's archive/zip.Writer
// when streaming regular files via CreateHeader with Method == zip.Store.
func exactStoreZipSize(entries []ZipEntry) int64 {
	const (
		fileHeaderLen      = 30
		dataDescriptorLen  = 16
		dataDescriptor64   = 24
		directoryHeaderLen = 46
		directoryEndLen    = 22
		directory64EndLen  = 56
		directory64LocLen  = 20
		extTimeExtraLen    = 9
		uint16Max          = uint64(0xffff)
		uint32Max          = uint64(0xffffffff)
	)

	var offset uint64
	var cdSize uint64
	usedZip64 := false

	for _, entry := range entries {
		entryOffset := offset
		nameLen := uint64(len(entry.ZipPath))
		size := uint64(max(entry.Size, 0))

		var extraLen uint64
		if entry.Info != nil && !entry.Info.ModTime().IsZero() {
			extraLen = extTimeExtraLen
		}

		// Local file header + stored file bytes + data descriptor...
		offset += fileHeaderLen + nameLen + extraLen + size
		if size >= uint32Max {
			offset += dataDescriptor64
		} else {
			offset += dataDescriptorLen
		}

		// Central directory header (plus zip64 extra if size or offset reaches uint32Max)...
		var zip64Extra uint64
		if size >= uint32Max || entryOffset >= uint32Max {
			usedZip64 = true
			zip64Extra = 4
			if size >= uint32Max {
				zip64Extra += 16 // uncompressed + compressed uint64
			}
			if entryOffset >= uint32Max {
				zip64Extra += 8
			}
		}
		cdSize += directoryHeaderLen + nameLen + extraLen + zip64Extra
	}

	cdStart := offset
	total := cdStart + cdSize
	records := uint64(len(entries))

	if usedZip64 || records >= uint16Max || cdSize >= uint32Max || cdStart >= uint32Max {
		total += directory64EndLen + directory64LocLen
	}
	total += directoryEndLen

	return int64(total)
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
	if name == "" || strings.HasPrefix(name, ".magneto") {
		return "download"
	}
	if len(name) > 180 {
		name = name[:180]
	}

	return name
}

func isHiddenInternal(name string) bool {
	return strings.HasPrefix(name, ".magneto") || strings.HasSuffix(name, ".magneto.part")
}

func hasReservedSegment(slashPath string) bool {
	if slashPath == "" {
		return false
	}
	for _, seg := range strings.Split(slashPath, "/") {
		if isHiddenInternal(seg) {
			return true
		}
	}
	return false
}

func isWithinRoot(absRoot, target string) bool {
	rel, err := filepath.Rel(absRoot, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func verifyNoSymlinkEscape(absRoot, target string) error {
	curr := target
	for {
		if _, err := os.Lstat(curr); err == nil {
			realPath, err := filepath.EvalSymlinks(curr)
			if err != nil {
				return ErrInvalidPath
			}
			if !isWithinRoot(absRoot, realPath) {
				return ErrInvalidPath
			}
			return nil
		}
		parent := filepath.Dir(curr)
		if parent == curr || !isWithinRoot(absRoot, parent) {
			return nil
		}
		curr = parent
	}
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

func countVisibleItems(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !isHiddenInternal(entry.Name()) && entry.Type()&os.ModeSymlink == 0 {
			count++
		}
	}
	return count
}

func dirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if isHiddenInternal(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})

	return total
}

func rawDirSize(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}

func (v *Vault) MoveToTrash(rel string) (TrashEntry, error) {
	absPath, norm, err := v.Resolve(rel)
	if err != nil {
		return TrashEntry{}, err
	}
	if norm == "" {
		return TrashEntry{}, ErrInvalidPath
	}

	info, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return TrashEntry{}, ErrNotFound
		}
		return TrashEntry{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return TrashEntry{}, ErrInvalidPath
	}

	size := info.Size()
	if info.IsDir() {
		size = rawDirSize(absPath)
	}

	trashDir, err := v.InternalDir(".magneto-trash")
	if err != nil {
		return TrashEntry{}, err
	}

	var rnd [12]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return TrashEntry{}, err
	}
	key := hex.EncodeToString(rnd[:])
	dst := filepath.Join(trashDir, key)

	if err := os.Rename(absPath, dst); err != nil {
		return TrashEntry{}, fmt.Errorf("move to trash: %w", err)
	}

	return TrashEntry{
		TrashKey:     key,
		OriginalPath: norm,
		Name:         path.Base(norm),
		IsDir:        info.IsDir(),
		SizeBytes:    size,
	}, nil
}

func (v *Vault) RestoreFromTrash(trashKey, originalRel string) (string, error) {
	if !isSafeTrashKey(trashKey) {
		return "", ErrInvalidPath
	}

	trashDir, err := v.InternalDir(".magneto-trash")
	if err != nil {
		return "", err
	}
	src := filepath.Join(trashDir, trashKey)
	if _, err := os.Lstat(src); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}

	norm := NormalizeRel(originalRel)
	if norm == "" || strings.HasPrefix(norm, "..") {
		norm = "restored-" + trashKey[:8]
	}

	parent := path.Dir(norm)
	if parent == "." {
		parent = ""
	}
	if parent != "" {
		if _, err := v.EnsureDir(parent); err != nil {
			return "", err
		}
	}

	targetRel := v.uniqueRestorePath(norm)
	absTarget, _, err := v.Resolve(targetRel)
	if err != nil {
		return "", err
	}

	if err := os.Rename(src, absTarget); err != nil {
		return "", fmt.Errorf("restore from trash: %w", err)
	}

	return targetRel, nil
}

func (v *Vault) DeleteFromTrash(trashKey string) error {
	if !isSafeTrashKey(trashKey) {
		return ErrInvalidPath
	}
	trashDir, err := v.InternalDir(".magneto-trash")
	if err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(trashDir, trashKey))
}

func (v *Vault) EmptyTrash() error {
	trashDir, err := v.InternalDir(".magneto-trash")
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		_ = os.RemoveAll(filepath.Join(trashDir, entry.Name()))
	}
	return nil
}

func isSafeTrashKey(key string) bool {
	if len(key) < 8 || len(key) > 128 {
		return false
	}
	for _, ch := range key {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (v *Vault) uniqueRestorePath(rel string) string {
	abs, _, err := v.Resolve(rel)
	if err == nil {
		if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
			return rel
		}
	}
	dir := path.Dir(rel)
	base := path.Base(rel)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", stem, i, ext)
		if dir != "." && dir != "" {
			candidate = dir + "/" + candidate
		}
		abs, _, err := v.Resolve(candidate)
		if err == nil {
			if _, statErr := os.Stat(abs); errors.Is(statErr, os.ErrNotExist) {
				return candidate
			}
		}
	}
	return rel
}
