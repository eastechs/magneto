package vault_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"app/vault"
)

func TestResolveRejectsTraversal(t *testing.T) {
	v := vault.New(t.TempDir())

	for _, bad := range []string{
		"../etc/passwd",
		"/etc/passwd",
		"foo/../../bar",
		".magneto-torrents",
		".magneto-torrents/upload.torrent",
		"docs/.magneto-secret.part",
	} {
		if _, _, err := v.Resolve(bad); err == nil {
			t.Errorf("expected error for %q, got nil", bad)
		}
	}
}

func TestResolveRejectsSymlinkEscape(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	outside := t.TempDir()
	secretFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretFile, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := v.Resolve("escape.txt"); err == nil {
		t.Fatal("expected symlink escaping vault root to be rejected")
	}
}

func TestExtractArchiveAndStreamZip(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	// Build a sample zip archive inside the vault...
	archivePath := filepath.Join(root, "bundle.zip")
	createZip(t, archivePath, map[string]string{
		"hello.txt":        "hello magneto",
		"nested/readme.md": "# Magneto\n",
	})

	extractedRel, err := v.ExtractArchive(context.Background(), "bundle.zip")
	if err != nil {
		t.Fatalf("ExtractArchive failed: %v", err)
	}
	if extractedRel != "bundle" {
		t.Fatalf("expected extracted folder 'bundle', got %q", extractedRel)
	}

	got, err := os.ReadFile(filepath.Join(root, "bundle", "nested", "readme.md"))
	if err != nil {
		t.Fatalf("read extracted file: %v", err)
	}
	if string(got) != "# Magneto\n" {
		t.Fatalf("unexpected extracted content: %q", string(got))
	}

	// Stream the extracted directory back out as a ZIP...
	var buf bytes.Buffer
	if err := v.StreamZip(context.Background(), []string{"bundle"}, &buf); err != nil {
		t.Fatalf("StreamZip failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("invalid streamed zip: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("expected 2 files in streamed zip, got %d", len(zr.File))
	}
}

func TestExtractArchiveBlocksZipSlip(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	for name, entry := range map[string]string{
		"unix-slip.zip":    "../../escape.txt",
		"windows-slip.zip": `..\..\escape.txt`,
		"reserved.zip":     ".magneto-torrents/bad.txt",
	} {
		archivePath := filepath.Join(root, name)
		createZip(t, archivePath, map[string]string{entry: "nope"})
		if _, err := v.ExtractArchive(context.Background(), name); err == nil {
			t.Fatalf("expected %s (%q) to be rejected", name, entry)
		}
	}
}

func TestStreamZipDeduplicatesNamesAndSkipsPartFiles(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "same.txt"), []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b", "same.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", ".magneto-temp.part"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	plan, err := v.PlanZip(context.Background(), []string{"a/same.txt", "b/same.txt"})
	if err != nil {
		t.Fatalf("PlanZip failed: %v", err)
	}
	if err := v.StreamZipPlan(context.Background(), plan, &buf); err != nil {
		t.Fatalf("StreamZipPlan failed: %v", err)
	}
	if plan.TotalBytes != int64(buf.Len()) {
		t.Fatalf("expected PlanZip TotalBytes %d to match streamed bytes %d", plan.TotalBytes, buf.Len())
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("invalid zip: %v", err)
	}
	if len(zr.File) != 2 || zr.File[0].Name == zr.File[1].Name {
		t.Fatalf("expected 2 distinct zip entry names, got %+v", zr.File)
	}

	entries, err := v.List("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "same.txt" {
		t.Fatalf("expected .magneto-temp.part to be hidden from List, got %+v", entries)
	}
}

func TestRenameMoveAndSearch(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := v.MakeDir("movies"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "clip.mp4"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}

	renamed, err := v.Rename("clip.mp4", "trailer.mp4")
	if err != nil || renamed != "trailer.mp4" {
		t.Fatalf("Rename failed: %q, %v", renamed, err)
	}

	if err := v.Move([]string{"trailer.mp4"}, "movies"); err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	if err := v.Move([]string{"movies"}, "movies"); err == nil {
		t.Fatal("expected moving folder into itself to fail")
	}

	results, err := v.Search("TRAIL")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Path != "movies/trailer.mp4" {
		t.Fatalf("expected movies/trailer.mp4 in search results, got %+v", results)
	}
}

func createZip(t *testing.T, dstPath string, files map[string]string) {
	t.Helper()
	f, err := os.Create(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentExtractionsKeepIndependentDirectories(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	createZip(t, filepath.Join(root, "bundle.zip"), map[string]string{"note.txt": "ok"})

	results := make(chan string, 6)
	for range cap(results) {
		go func() {
			dir, err := v.ExtractArchive(t.Context(), "bundle.zip")
			if err != nil {
				t.Error(err)
			}
			results <- dir
		}()
	}
	seen := make(map[string]bool)
	for range cap(results) {
		dir := <-results
		if seen[dir] {
			t.Fatalf("reused output directory %q", dir)
		}
		seen[dir] = true
		body, err := os.ReadFile(filepath.Join(root, dir, "note.txt"))
		if err != nil || string(body) != "ok" {
			t.Fatalf("incomplete extraction %q: %v", dir, err)
		}
	}
}

func TestInternalStorageIsNotReachableViaAliases(t *testing.T) {
	v := vault.New(t.TempDir())
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	internal, err := v.InternalDir(".magneto-trash")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(internal, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := v.Resolve("alias/new.txt"); err == nil {
		t.Fatal("accepted alias into internal storage")
	}
	if _, _, err := v.Resolve(".MAGNETO-TRASH"); err == nil {
		t.Fatal("accepted case variant of internal storage")
	}
}

func TestGuardedWriterProtectsDiskReserve(t *testing.T) {
	v := vault.New(t.TempDir())
	v.MinFreeBytes = 1 << 60
	dst, err := os.CreateTemp(v.Root(), "budget")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if n, err := v.Writer(dst).Write([]byte("data")); !errors.Is(err, vault.ErrLowDiskSpace) || n != 0 {
		t.Fatalf("unexpected write %d %v", n, err)
	}
}

func TestConfiguredExtractionBudget(t *testing.T) {
	for _, limit := range []string{"bytes", "entries"} {
		root := t.TempDir()
		v := vault.New(root)
		createZip(t, filepath.Join(root, "test.zip"), map[string]string{"a": "abc", "b": "def"})
		if limit == "bytes" {
			v.MaxExtractBytes = 5
		} else {
			v.MaxExtractFiles = 1
		}
		if _, err := v.ExtractArchive(t.Context(), "test.zip"); !errors.Is(err, vault.ErrArchiveLimit) {
			t.Fatalf("%s: %v", limit, err)
		}
		if _, err := os.Stat(filepath.Join(root, "test")); !os.IsNotExist(err) {
			t.Fatal("partial extraction left behind")
		}
	}
}
