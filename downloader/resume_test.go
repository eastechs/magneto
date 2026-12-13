package downloader

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"app/vault"
)

func TestResumeAfterNewEngine(t *testing.T) {
	for _, mode := range []string{"append", "ignored", "changed", "wrong-offset", "unsatisfiable", "no-validator"} {
		t.Run(mode, func(t *testing.T) {
			v := vault.New(t.TempDir())
			req := Request{TransferID: 43, SourceType: SourceURL, Source: "https://example.com/item.iso"}
			calls := 0
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				h := http.Header{}
				h.Set("ETag", `"original"`)
				body, code, size := "newbytes", 200, int64(8)
				if calls == 1 {
					body = "old"
					if mode == "no-validator" {
						h.Del("ETag")
					}
				} else if calls == 2 && mode != "no-validator" {
					if r.Header.Get("Range") != "bytes=3-" || r.Header.Get("If-Range") != `"original"` {
						t.Fatal("missing resume headers")
					}
					if mode != "ignored" {
						body, code, size = "bytes", 206, 5
						h.Set("Content-Range", "bytes 3-7/8")
						switch mode {
						case "wrong-offset":
							h.Set("Content-Range", "bytes 2-6/8")
						case "changed":
							h.Set("ETag", `"new"`)
						case "unsatisfiable":
							code = 416
						}
					}
				} else if r.Header.Get("Range") != "" || calls > 3 {
					t.Fatal("expected fresh request")
				}
				return &http.Response{Request: r, StatusCode: code, ContentLength: size, Header: h, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			run := func() (Result, error) {
				e := New(Config{Vault: v})
				e.httpClient.Transport = transport
				return e.Download(t.Context(), req, nil)
			}
			if _, err := run(); err == nil {
				t.Fatal("truncated download succeeded")
			}
			res, err := run()
			if err != nil {
				t.Fatal(err)
			}
			abs, _, err := v.Resolve(res.DestinationRel)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(abs)
			want := "newbytes"
			if mode == "append" {
				want = "oldbytes"
			}
			if err != nil || string(data) != want || res.TotalBytes != 8 {
				t.Fatalf("got %q %v", data, err)
			}
			if _, err = os.Stat(filepath.Join(filepath.Dir(abs), ".magneto-downloads", "job-43")); !os.IsNotExist(err) {
				t.Fatal("workspace left behind")
			}
		})
	}
}

func TestIdleTransferStops(t *testing.T) {
	e := New(Config{Vault: vault.New(t.TempDir()), IdleTimeout: 25 * time.Millisecond})
	e.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	ctx, done := context.WithTimeout(t.Context(), 3*time.Second)
	defer done()
	_, err := e.Download(ctx, Request{SourceType: SourceURL, Source: "https://example.com/a"}, nil)
	if err == nil || !strings.Contains(err.Error(), "stalled") {
		t.Fatalf("unexpected idle result %v", err)
	}
}
