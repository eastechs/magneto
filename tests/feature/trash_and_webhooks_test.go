package feature_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/actions"
	"app/database/factories"
	"app/downloader"
	"app/models"
	"app/scanner"
	"app/services"
	"app/tests"
)

func TestTrashMoveRestoreEmptyAndPermanentToggle(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "movie.mkv"), []byte("video-data"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Default trash_enabled=true moves deleted file to trash instead of permanent delete...
	client.ActingAs(&user).
		Delete("/files?path=movie.mkv").
		AssertRedirect("/files")

	if _, err := os.Stat(filepath.Join(root, "movie.mkv")); !os.IsNotExist(err) {
		t.Fatalf("expected movie.mkv removed from vault root, err=%v", err)
	}

	trashed, err := model.Query[models.TrashItem]().WhereEq("user_id", user.ID).Get(client.Context())
	if err != nil || len(trashed) != 1 {
		t.Fatalf("expected 1 trash item, got %d (err=%v)", len(trashed), err)
	}
	if trashed[0].OriginalPath != "movie.mkv" || trashed[0].SizeBytes != 10 {
		t.Fatalf("unexpected trash item: %+v", trashed[0])
	}

	// Restore puts movie.mkv right back...
	client.ActingAs(&user).
		Post("/trash/"+itoa64(trashed[0].ID)+"/restore", nil).
		AssertRedirect("/trash")

	if data, err := os.ReadFile(filepath.Join(root, "movie.mkv")); err != nil || string(data) != "video-data" {
		t.Fatalf("expected restored movie.mkv with original content, got %q (err=%v)", string(data), err)
	}
	client.AssertDatabaseMissing("trash_items", db.Values{"id": trashed[0].ID})

	// Delete again and empty trash...
	client.ActingAs(&user).Delete("/files?path=movie.mkv").AssertRedirect("/files")
	client.ActingAs(&user).Post("/trash/empty", nil).AssertRedirect("/trash")
	remaining, _ := model.Query[models.TrashItem]().WhereEq("user_id", user.ID).Count(client.Context())
	if remaining != 0 {
		t.Fatalf("expected 0 trash items after empty, got %d", remaining)
	}

	// Disable trash in preferences -> deletes permanently immediately...
	client.ActingAs(&user).
		PutJSON("/settings/preferences", map[string]any{
			"trash_enabled":       false,
			"disk_display_format": "detailed",
			"disk_display_type":   "used",
			"notify_on_complete":  false,
		}).
		AssertRedirect("/settings")

	client.AssertDatabaseHas("users", db.Values{
		"id":                  user.ID,
		"trash_enabled":       false,
		"disk_display_format": "detailed",
		"disk_display_type":   "used",
		"notify_on_complete":  false,
	})

	// Reload user so ActingAs carries the updated TrashEnabled=false preference...
	user, err = model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "temp.txt"), []byte("bye"), 0o600); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Delete("/files?path=temp.txt").AssertRedirect("/files")
	if _, err := os.Stat(filepath.Join(root, "temp.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected permanent deletion when trash_enabled=false")
	}
	remaining, _ = model.Query[models.TrashItem]().WhereEq("user_id", user.ID).Count(client.Context())
	if remaining != 0 {
		t.Fatalf("expected 0 trash items when trash disabled, got %d", remaining)
	}
}

func TestCompletionWebhookSignsPayloadAndTestEndpointDelivers(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	var (
		mu       sync.Mutex
		requests []struct {
			event string
			sig   string
			body  []byte
		}
	)

	svc.WebhookHTTP = &http.Client{
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(req.Body)
			mu.Lock()
			requests = append(requests, struct {
				event string
				sig   string
				body  []byte
			}{
				event: req.Header.Get("X-Magneto-Event"),
				sig:   req.Header.Get("X-Magneto-Signature"),
				body:  raw,
			})
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"ok":true}`)),
			}, nil
		}),
	}

	secret := "super-secret-hmac-key"
	client.ActingAs(&user).
		Put("/settings/preferences", url.Values{
			"webhook_url":    {"https://hooks.example.com/magneto"},
			"webhook_secret": {secret},
		}).
		AssertRedirect("/settings")

	// Reload user so ActingAs reflects saved webhook_url & webhook_secret...
	user, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Test webhook button endpoint
	client.ActingAs(&user).
		Post("/settings/webhook/test", nil).
		AssertRedirect("/settings")

	// 2. Real transfer completion triggers signed completion webhook
	svc.Downloader = fakeDownloader{
		run: func(_ context.Context, _ downloader.Request) (downloader.Result, error) {
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				return downloader.Result{}, err
			}
			if err := os.WriteFile(filepath.Join(root, "done.txt"), []byte("ok"), 0o600); err != nil {
				return downloader.Result{}, err
			}
			return downloader.Result{
				Name:           "done.txt",
				DestinationRel: "done.txt",
				TotalBytes:     2,
			}, nil
		},
	}
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean, Engine: "clamav", Summary: "clean"}}

	tr := models.Transfer{
		UserID:     user.ID,
		Name:       "done.txt",
		SourceType: models.SourceURL,
		Source:     "https://example.com/done.txt",
		Status:     models.TransferQueued,
		ScanStatus: models.ScanPending,
	}
	if err := model.Create(client.Context(), &tr); err != nil {
		t.Fatal(err)
	}
	if err := actions.ProcessTransfer(client.Context(), tr.ID); err != nil {
		t.Fatalf("ProcessTransfer failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(requests) != 2 {
		t.Fatalf("expected 2 webhook calls (test + completed), got %d", len(requests))
	}
	if requests[0].event != "transfer.test" || requests[1].event != "transfer.completed" {
		t.Fatalf("unexpected webhook events: %q, %q", requests[0].event, requests[1].event)
	}

	// Verify HMAC-SHA256 signature on transfer.completed payload...
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(requests[1].body)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if requests[1].sig != wantSig {
		t.Fatalf("webhook signature mismatch: got %q, want %q", requests[1].sig, wantSig)
	}

	var decoded actions.WebhookPayload
	if err := json.Unmarshal(requests[1].body, &decoded); err != nil {
		t.Fatalf("decode webhook payload: %v", err)
	}
	if decoded.Transfer.ID != tr.ID || !strings.HasPrefix(decoded.Transfer.Name, "Transfer #") || strings.Contains(string(requests[1].body), "done.txt") {
		t.Fatalf("unexpected webhook payload: %+v", decoded)
	}

	// Verify /transfers/summary endpoint used by OS notification watcher...
	sumResp := client.ActingAs(&user).GetJSON("/transfers/summary").AssertOK()
	if !strings.Contains(sumResp.Body, "done.txt") {
		t.Fatalf("expected /transfers/summary to include completed transfer, got %s", sumResp.Body)
	}
}

func TestTrashDeletionPreservesRecordsOnStorageFailure(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	root, err := services.From(client.Context()).Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Delete("/files?path=note.txt").AssertRedirect("/files")
	item, err := model.Query[models.TrashItem]().First(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".magneto-trash")
	if err := os.Rename(dir, dir+"-backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&user).Delete("/trash/" + itoa64(item.ID)).AssertStatus(500)
	client.ActingAs(&user).Post("/trash/empty", nil).AssertStatus(500)
	client.AssertDatabaseHas("trash_items", db.Values{"id": item.ID})
}
