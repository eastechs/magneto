package vault_test

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"app/vault"
)

func TestResolveRejectsTraversal(t *testing.T) {
	v := vault.New(t.TempDir())

	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "foo/../../bar"} {
		if _, _, err := v.Resolve(bad); err == nil {
			t.Errorf("expected error for %q, got nil", bad)
		}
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

	archivePath := filepath.Join(root, "evil.zip")
	createZip(t, archivePath, map[string]string{
		"../../escape.txt": "nope",
	})

	if _, err := v.ExtractArchive(context.Background(), "evil.zip"); err == nil {
		t.Fatal("expected zip-slip archive to be rejected")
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
