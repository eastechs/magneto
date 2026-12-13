package feature_test

import (
	"archive/zip"
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func TestZipBundleRespectsSelectedPathsAndSetsExactContentLength(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "keep-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep-dir", "inside.txt"), []byte("selected folder file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "keep-file.txt"), []byte("selected root file"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "ignore-me.mp4"), []byte("must not be included"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Multi-selection query (?paths=...&paths=...) must include ONLY selected items + exact Content-Length...
	multiResp := client.ActingAs(&user).
		Get("/files/zip?paths=keep-dir&paths=keep-file.txt").
		AssertOK()

	if gotCL := multiResp.Header.Get("Content-Length"); gotCL != strconv.Itoa(len(multiResp.Body)) {
		t.Fatalf("expected exact Content-Length %d, got %q", len(multiResp.Body), gotCL)
	}
	if cd := multiResp.Header.Get("Content-Disposition"); !strings.Contains(cd, "magneto-bundle.zip") {
		t.Fatalf("expected magneto-bundle.zip disposition, got %q", cd)
	}

	selection := client.NewBrowser().ActingAs(&user).WithoutRedirects().Post("/files/zip", url.Values{"paths[]": {"keep-dir", "keep-file.txt"}, "resumable": {"1"}}).AssertStatus(303)
	location := selection.Header.Get("Location")
	if !strings.Contains(location, "selection=") {
		t.Fatalf("missing bundle redirect %q", location)
	}
	browser := client.NewBrowser().ActingAs(&user)
	if browser.WithHeader("Range", "bytes=-10").Get(location).AssertStatus(206).Body != multiResp.Body[len(multiResp.Body)-10:] {
		t.Fatal("wrong bundle suffix")
	}
	bundle := "/files/zip?paths=keep-dir&paths=keep-file.txt"
	tag := multiResp.Header.Get("ETag")
	if tag == "" {
		t.Fatal("missing ZIP validator")
	}
	resumed := client.NewBrowser().ActingAs(&user).WithHeader("Range", "bytes=7-").WithHeader("If-Range", tag).Get(bundle).AssertStatus(206)
	if resumed.Body != multiResp.Body[7:] {
		t.Fatal("incorrect ZIP resume bytes")
	}
	client.NewBrowser().ActingAs(&user).WithHeader("Range", "bytes=99999-").Get(bundle).AssertStatus(416)
	client.NewBrowser().ActingAs(&user).WithHeader("Range", "bytes=1-2").WithHeader("If-Range", "stale").Get(bundle).AssertOK()
	zr, err := zip.NewReader(bytes.NewReader([]byte(multiResp.Body)), int64(len(multiResp.Body)))
	if err != nil {
		t.Fatalf("invalid multi-selection zip: %v", err)
	}
	names := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if len(names) != 2 || !names["keep-dir/inside.txt"] || !names["keep-file.txt"] || names["ignore-me.mp4"] {
		t.Fatalf("expected only selected files in zip, got %v", names)
	}

	// Single selected folder via ?paths=keep-dir must name archive keep-dir.zip (never magneto-files.zip)...
	singleResp := client.ActingAs(&user).
		Get("/files/zip?paths=keep-dir").
		AssertOK()
	if cd := singleResp.Header.Get("Content-Disposition"); !strings.Contains(cd, "keep-dir.zip") {
		t.Fatalf("expected keep-dir.zip disposition, got %q", cd)
	}
	if gotCL := singleResp.Header.Get("Content-Length"); gotCL != strconv.Itoa(len(singleResp.Body)) {
		t.Fatalf("expected exact Content-Length %d, got %q", len(singleResp.Body), gotCL)
	}

	// Native form POST /files/zip with multiple paths[] fields must bundle ONLY selected items + exact Content-Length...
	postResp := client.ActingAs(&user).
		Post("/files/zip", url.Values{
			"paths[]": {"keep-dir", "keep-file.txt"},
		}).
		AssertOK()
	if gotCL := postResp.Header.Get("Content-Length"); gotCL != strconv.Itoa(len(postResp.Body)) {
		t.Fatalf("expected exact POST Content-Length %d, got %q", len(postResp.Body), gotCL)
	}
	if cd := postResp.Header.Get("Content-Disposition"); !strings.Contains(cd, "magneto-bundle.zip") {
		t.Fatalf("expected magneto-bundle.zip disposition from POST, got %q", cd)
	}
	postZR, err := zip.NewReader(bytes.NewReader([]byte(postResp.Body)), int64(len(postResp.Body)))
	if err != nil {
		t.Fatalf("invalid POST zip: %v", err)
	}
	postNames := make(map[string]bool, len(postZR.File))
	for _, f := range postZR.File {
		postNames[f.Name] = true
	}
	if len(postNames) != 2 || !postNames["keep-dir/inside.txt"] || !postNames["keep-file.txt"] || postNames["ignore-me.mp4"] {
		t.Fatalf("expected only selected files in POST zip, got %v", postNames)
	}
}
