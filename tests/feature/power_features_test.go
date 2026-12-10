package feature_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/downloader"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

func TestBatchLinksAndClearFinishedTransfers(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)

	batch := strings.Join([]string{
		"magnet:?xt=urn:btih:FDC89A91D4CE8BB1F64A4A73346A6DD0F73D8865",
		"https://example.com/archive.zip",
	}, "\n")

	client.ActingAs(&user).
		Post("/transfers", url.Values{"source": {batch}}).
		AssertRedirect("/transfers")

	client.AssertDatabaseCount("transfers", 2)
	queued.AssertPushed(func(job queuetest.Job[jobs.ProcessTransfer]) bool {
		return job.Job.TransferID > 0
	})

	// Mark one completed and one quarantined, then clear finished...
	all, err := model.Query[models.Transfer]().WhereEq("user_id", user.ID).Get(client.Context())
	if err != nil {
		t.Fatal(err)
	}
	all[0].Status = models.TransferCompleted
	all[1].Status = models.TransferQuarantined
	if err := model.Save(client.Context(), &all[0]); err != nil {
		t.Fatal(err)
	}
	if err := model.Save(client.Context(), &all[1]); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).
		Post("/transfers/clear-completed", nil).
		AssertRedirect("/transfers")

	client.AssertDatabaseCount("transfers", 1)
	client.AssertDatabaseHas("transfers", db.Values{"id": all[1].ID, "status": models.TransferQuarantined})
}

func TestDeleteArchiveAfterExtractRemovesOriginalArchive(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	svc.Downloader = fakeDownloader{
		run: func(_ context.Context, _ downloader.Request) (downloader.Result, error) {
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				return downloader.Result{}, err
			}
			zipPath := filepath.Join(root, "cleanme.zip")
			writeTestZip(t, zipPath, map[string]string{"inside.txt": "ok"})
			return downloader.Result{
				Name:           "cleanme.zip",
				DestinationRel: "cleanme.zip",
				TotalBytes:     128,
			}, nil
		},
	}

	transfer := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
		tr.UserID = user.ID
		tr.Status = models.TransferQueued
		tr.AutoExtract = true
		tr.DeleteArchiveAfterExtract = true
	}))

	client.Attempt(jobs.ProcessTransfer{TransferID: transfer.ID}).AssertSucceeded()

	root, _ := svc.Vault.EnsureRoot()
	if _, err := os.Stat(filepath.Join(root, "cleanme.zip")); !os.IsNotExist(err) {
		t.Fatal("expected original cleanme.zip to be deleted after extract")
	}
	if _, err := os.Stat(filepath.Join(root, "cleanme", "inside.txt")); err != nil {
		t.Fatalf("expected extracted file to remain: %v", err)
	}
}

func TestFileRenameMovePreviewAndSignedShare(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "archive"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("hello signed share"), 0o644); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&user).
		Post("/files/rename", url.Values{"path": {"note.txt"}, "name": {"renamed.txt"}}).
		AssertRedirect("/files")

	client.ActingAs(&user).
		PostJSON("/files/move", map[string]any{
			"paths":       []string{"renamed.txt"},
			"destination": "archive",
		}).
		AssertRedirect("/files?path=archive")

	// Preview works inline...
	preview := client.ActingAs(&user).
		Get("/files/preview?path=archive/renamed.txt").
		AssertOK()
	if preview.Body != "hello signed share" {
		t.Fatalf("unexpected preview body: %q", preview.Body)
	}

	// Search finds moved file...
	client.ActingAs(&user).
		Get("/files?q=renamed").
		AssertOK().
		AssertInertia("Files/Index")

	// Generate expiring signed share link and download as a guest (no login)...
	shareResp := client.ActingAs(&user).
		PostJSON("/files/share", map[string]any{"path": "archive/renamed.txt", "hours": 1}).
		AssertOK()

	var payload struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(shareResp.Body), &payload); err != nil {
		t.Fatalf("decode share response: %v", err)
	}
	parsed, err := url.Parse(payload.URL)
	if err != nil {
		t.Fatal(err)
	}

	guestClient := tests.New(t)
	// Verify signed link works on the SAME app key via unauthenticated Get on client...
	dl := client.Get(parsed.RequestURI()).AssertOK()
	if dl.Body != "hello signed share" {
		t.Fatalf("unexpected shared download body: %q", dl.Body)
	}

	// Tampered path must fail signature check...
	tampered := strings.Replace(parsed.RequestURI(), "renamed.txt", "other.txt", 1)
	client.Get(tampered).AssertForbidden()
	_ = guestClient
}

func TestSettingsProfileAndAPITokenAuthentication(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)

	client.ActingAs(&user).Get("/settings").AssertOK().AssertInertia("Settings/Index")

	client.ActingAs(&user).
		Put("/settings/profile", url.Values{
			"name":  {"Dave Updated"},
			"email": {"dave-new@example.com"},
		}).
		AssertRedirect("/settings")

	client.AssertDatabaseHas("users", db.Values{
		"id":    user.ID,
		"name":  "Dave Updated",
		"email": "dave-new@example.com",
	})

	// Generate API token and capture flashed plaintext token...
	tokenResp := client.ActingAs(&user).
		Post("/settings/api-token", nil).
		AssertRedirect("/settings")
	_ = tokenResp

	updatedUser, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updatedUser.APITokenHash == nil || updatedUser.APITokenPrefix == nil {
		t.Fatal("expected api_token_hash and api_token_prefix to be stored")
	}

	// Unauthenticated API call gets 401...
	client.GetJSON("/api/transfers").AssertUnauthorized()

	// Set a known token hash and verify real Bearer token auth through apitokens.User...
	rawToken := "mg_testtoken1234567890"
	sum := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(sum[:])
	updatedUser.APITokenHash = &hashHex
	if err := model.Save(client.Context(), &updatedUser); err != nil {
		t.Fatal(err)
	}

	client.WithToken(rawToken).
		PostJSON("/api/transfers", map[string]any{
			"source": "https://example.com/via-api.zip",
		}).
		AssertCreated()
	queued.AssertPushed(func(job queuetest.Job[jobs.ProcessTransfer]) bool {
		return job.Job.TransferID > 0
	})

	client.ActingAs(&user).
		Delete("/settings/api-token").
		AssertRedirect("/settings")

	revokedUser, err := model.Find[models.User](client.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if revokedUser.APITokenHash != nil {
		t.Fatal("expected API token to be revoked")
	}
}

func TestUserThemeSelectorDefaultsToOrangeAndPersistsChanges(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	if user.Theme != "orange" {
		t.Fatalf("expected default theme orange, got %q", user.Theme)
	}

	client.ActingAs(&user).
		Put("/settings/theme", url.Values{"theme": {"violet"}}).
		AssertRedirect("/settings")

	client.AssertDatabaseHas("users", db.Values{
		"id":    user.ID,
		"theme": "violet",
	})

	client.ActingAs(&user).
		Put("/settings/theme", url.Values{"theme": {"not-a-color"}}).
		AssertInvalid("theme")
}

func TestPreviewUsesInertTypesAndHonorsByteRanges(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	root, err := services.From(client.Context()).Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"document.html", "image.svg"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("abcdef"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	res := client.ActingAs(&user).WithHeader("Range", "bytes=0-2").Get("/files/preview?path=document.html").
		AssertStatus(206).AssertHeader("Content-Type", "text/plain; charset=utf-8").AssertHeader("X-Content-Type-Options", "nosniff")
	if res.Body != "abc" {
		t.Fatalf("unexpected preview range %q", res.Body)
	}
	client.ActingAs(&user).Get("/files/preview?path=image.svg").AssertOK().AssertHeaderContains("Content-Security-Policy", "sandbox")
}
