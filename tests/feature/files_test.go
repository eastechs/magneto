package feature_test

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"app/database/factories"
	"app/services"
	"app/tests"
)

func TestFileBrowserDownloadExtractAndZipBundle(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	// Create a folder via HTTP...
	client.ActingAs(&user).
		Post("/folders", url.Values{"parent": {""}, "name": {"docs"}}).
		AssertRedirect("/files")

	filePath := filepath.Join(root, "docs", "hello.txt")
	if err := os.WriteFile(filePath, []byte("magneto file body"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Browse /files?path=docs...
	client.ActingAs(&user).
		Get("/files?path=docs").
		AssertOK().
		AssertInertia("Files/Index")

	// Browsing a regular file path redirects cleanly to its parent directory...
	client.ActingAs(&user).
		Get("/files?path=docs/hello.txt").
		AssertRedirect("/files?path=docs")

	// Download single file...
	resp := client.ActingAs(&user).
		Get("/files/download?path=docs/hello.txt").
		AssertOK()
	if resp.Body != "magneto file body" {
		t.Fatalf("unexpected download body: %q", resp.Body)
	}

	// Bundle folder as streaming ZIP...
	zipResp := client.ActingAs(&user).
		Get("/files/zip?path=docs").
		AssertOK()
	zipBytes := []byte(zipResp.Body)
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatalf("expected valid zip stream, got error: %v", err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "hello.txt" {
		t.Fatalf("unexpected zip entries: %+v", zr.File)
	}

	// Create a zip archive and manually extract it via POST /files/extract...
	archivePath := filepath.Join(root, "docs", "pack.zip")
	writeTestZip(t, archivePath, map[string]string{"inner.txt": "unpacked"})

	client.ActingAs(&user).
		Post("/files/extract", url.Values{"path": {"docs/pack.zip"}}).
		AssertRedirect("/files?path=docs%2Fpack")

	unpacked, err := os.ReadFile(filepath.Join(root, "docs", "pack", "inner.txt"))
	if err != nil {
		t.Fatalf("expected unpacked file: %v", err)
	}
	if string(unpacked) != "unpacked" {
		t.Fatalf("unexpected unpacked content: %q", string(unpacked))
	}

	// Delete file...
	client.ActingAs(&user).
		Delete("/files?path=docs/hello.txt").
		AssertRedirect("/files?path=docs")

	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Fatalf("expected docs/hello.txt to be deleted")
	}
}
