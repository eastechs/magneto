package downloader

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"

	"app/vault"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func sampleTorrentBytes(t *testing.T, name string) []byte {
	t.Helper()

	info := metainfo.Info{
		Name:        name,
		PieceLength: 16384,
		Length:      128,
		Pieces:      bytes.Repeat([]byte{0xab}, 20),
	}
	infoBytes, err := bencode.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	mi := metainfo.MetaInfo{
		InfoBytes: infoBytes,
	}
	var buf bytes.Buffer
	if err := mi.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDownloadHTTPRedirectToTorrentDelegatesToBitTorrent(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})

	torrentPayload := sampleTorrentBytes(t, "linux-distro.iso")
	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://tracker.example/dl?id=42":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"https://cdn.example/files/linux-distro.torrent"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case "https://cdn.example/files/linux-distro.torrent":
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(torrentPayload)),
				Header:        http.Header{"Content-Type": {"application/x-bittorrent"}},
				Body:          io.NopCloser(bytes.NewReader(torrentPayload)),
				Request:       r,
			}, nil
		default:
			t.Fatalf("unexpected request URL: %s", r.URL.String())
			return nil, nil
		}
	})

	var stagedPath string
	var gotReq Request
	engine.torrentRunner = func(_ context.Context, req Request, _ func(Progress)) (Result, error) {
		gotReq = req
		stagedPath = req.Source
		if _, err := os.Stat(stagedPath); err != nil {
			t.Fatalf("expected staged .torrent file to exist during download: %v", err)
		}
		return Result{
			Name:           "linux-distro.iso",
			InfoHash:       "deadbeef",
			DestinationRel: "linux-distro.iso",
			TotalBytes:     128,
		}, nil
	}

	res, err := engine.Download(context.Background(), Request{
		SourceType: SourceURL,
		Source:     "https://tracker.example/dl?id=42",
		TargetDir:  "ISOs",
	}, nil)
	if err != nil {
		t.Fatalf("Download returned error: %v", err)
	}
	if gotReq.SourceType != SourceTorrent {
		t.Fatalf("expected delegated SourceType %q, got %q", SourceTorrent, gotReq.SourceType)
	}
	if gotReq.TargetDir != "ISOs" {
		t.Fatalf("expected TargetDir ISOs, got %q", gotReq.TargetDir)
	}
	if res.Name != "linux-distro.iso" || res.InfoHash != "deadbeef" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("expected staged torrent %q to be cleaned up after download", stagedPath)
	}
	absISOs, _, err := v.Resolve("ISOs")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(absISOs)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no stray .torrent file in vault target dir, found %d entries", len(entries))
	}
}

func TestDownloadHTTPSniffsTorrentWithoutExtensionOrContentType(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})

	torrentPayload := sampleTorrentBytes(t, "opaque-release")
	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(torrentPayload)),
			Header:        http.Header{"Content-Type": {"application/octet-stream"}},
			Body:          io.NopCloser(bytes.NewReader(torrentPayload)),
			Request:       r,
		}, nil
	})

	delegated := false
	engine.torrentRunner = func(_ context.Context, req Request, _ func(Progress)) (Result, error) {
		delegated = req.SourceType == SourceTorrent
		return Result{Name: "opaque-release", DestinationRel: "opaque-release", TotalBytes: 128}, nil
	}

	if _, err := engine.Download(context.Background(), Request{
		SourceType: SourceURL,
		Source:     "https://tracker.example/get/999",
	}, nil); err != nil {
		t.Fatalf("Download returned error: %v", err)
	}
	if !delegated {
		t.Fatal("expected bencoded torrent payload to delegate to BitTorrent engine")
	}
}

func TestDownloadHTTPRedirectToMagnetDelegatesToBitTorrent(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})

	magnetURI := "magnet:?xt=urn:btih:FDC89A91D4CE8BB1F64A4A73346A6DD0F73D8865&dn=Sample"
	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusFound,
			Header:     http.Header{"Location": {magnetURI}},
			Body:       io.NopCloser(strings.NewReader("")),
			Request:    r,
		}, nil
	})

	var gotReq Request
	engine.torrentRunner = func(_ context.Context, req Request, _ func(Progress)) (Result, error) {
		gotReq = req
		return Result{Name: "Sample", InfoHash: "fdc89a91d4ce8bb1f64a4a73346a6dd0f73d8865", DestinationRel: "Sample"}, nil
	}

	_, err := engine.Download(context.Background(), Request{
		SourceType: SourceURL,
		Source:     "https://indexer.example/redirect/magnet",
	}, nil)
	if err != nil {
		t.Fatalf("Download returned error: %v", err)
	}
	if gotReq.SourceType != SourceMagnet || gotReq.Source != magnetURI {
		t.Fatalf("expected magnet delegation %q, got %+v", magnetURI, gotReq)
	}
}

func TestDownloadHTTPRedirectNormalFileUsesFinalURLFilename(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})

	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://files.example/dl?id=7":
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": {"https://cdn.example/releases/app-v2.zip"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		case "https://cdn.example/releases/app-v2.zip":
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/zip"}},
				Body:       io.NopCloser(strings.NewReader("zip-bytes")),
				Request:    r,
			}, nil
		default:
			t.Fatalf("unexpected request URL: %s", r.URL.String())
			return nil, nil
		}
	})

	res, err := engine.Download(context.Background(), Request{
		SourceType: SourceURL,
		Source:     "https://files.example/dl?id=7",
	}, nil)
	if err != nil {
		t.Fatalf("Download returned error: %v", err)
	}
	if res.Name != "app-v2.zip" || res.DestinationRel != "app-v2.zip" {
		t.Fatalf("expected final redirected filename app-v2.zip, got %+v", res)
	}
	abs, _, err := v.Resolve("app-v2.zip")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(abs) != "app-v2.zip" {
		t.Fatalf("unexpected resolved path: %s", abs)
	}
}

func TestDownloadHTTPTorrentURLReturningHTMLFailsClearly(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})

	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/html; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader("<html><body>Please sign in</body></html>")),
			Request:    r,
		}, nil
	})

	_, err := engine.Download(context.Background(), Request{
		SourceType: SourceURL,
		Source:     "https://private.example/files/secret.torrent",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "HTML page") {
		t.Fatalf("expected clear HTML login error for .torrent URL, got %v", err)
	}
}

func TestMoveStagedOutputAndRemovePartFiles(t *testing.T) {
	v := vault.New(t.TempDir())
	stageDir := filepath.Join(t.TempDir(), "stage")
	releaseDir := filepath.Join(stageDir, "SampleRelease")
	if err := os.MkdirAll(releaseDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "video.mp4"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(releaseDir, "unselected.mkv.part"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	removePartFiles(stageDir)
	if _, err := os.Stat(filepath.Join(releaseDir, "unselected.mkv.part")); !os.IsNotExist(err) {
		t.Fatal("expected .part file to be removed")
	}

	destDir, err := v.EnsureDir("Movies")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := moveStagedOutput(releaseDir, destDir)
	if err != nil {
		t.Fatalf("moveStagedOutput failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "video.mp4")); err != nil {
		t.Fatalf("expected finalized file in destination: %v", err)
	}
}

func TestConcurrentHTTPDownloadsKeepBothPayloads(t *testing.T) {
	v := vault.New(t.TempDir())
	engine := New(Config{Vault: v})
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	engine.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		started <- struct{}{}
		<-release
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(r.URL.Host)), Request: r}, nil
	})
	type outcome struct {
		res  Result
		err  error
		host string
	}
	done := make(chan outcome, 2)
	for _, host := range []string{"first.test", "second.test"} {
		go func() {
			res, err := engine.Download(t.Context(), Request{SourceType: SourceURL, Source: "https://" + host + "/same.txt"}, nil)
			done <- outcome{res, err, host}
		}()
	}
	<-started
	<-started
	close(release)
	for range 2 {
		out := <-done
		if out.err != nil {
			t.Fatal(out.err)
		}
		data, err := os.ReadFile(filepath.Join(v.Root(), out.res.DestinationRel))
		if err != nil || string(data) != out.host {
			t.Fatalf("incorrect contents for %s: %q, %v", out.res.Name, data, err)
		}
	}
}

func TestDownloadHTTPChecksSpaceBeforeReading(t *testing.T) {
	v := vault.New(t.TempDir())
	v.MinFreeBytes = 512 << 20
	engine := New(Config{Vault: v})
	body := strings.NewReader("unused")
	engine.httpClient.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 1 << 60, Body: io.NopCloser(body)}, nil
	})
	_, err := engine.Download(t.Context(), Request{SourceType: SourceURL, Source: "https://example.test/huge.iso"}, nil)
	if !errors.Is(err, vault.ErrLowDiskSpace) || body.Len() != 6 {
		t.Fatalf("space check: %v unread=%d", err, body.Len())
	}
}
