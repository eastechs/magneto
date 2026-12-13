package feature_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/urls"

	"app/actions"
	"app/database/factories"
	"app/models"
	"app/scanner"
	"app/services"
	"app/tests"
)

func TestQuarantineRevokesDirectorySharesEvenAfterReleaseOrDeletion(t *testing.T) {
	for _, release := range []bool{true, false} {
		name := "delete"
		if release {
			name = "release"
		}
		t.Run(name, func(t *testing.T) {
			client := tests.New(t)
			user := client.Create(factories.User)
			owner := client.ActingAs(&user)
			guest := client.NewBrowser()
			svc := services.From(client.Context())
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				t.Fatal(err)
			}
			dir := "bundle"
			child := "bundle/note.txt"
			write := func(rel, body string) {
				t.Helper()
				p := filepath.Join(root, rel)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write(child, "isolated fixture")
			write("bundle-other.txt", "unrelated")
			tr := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
				tr.UserID = user.ID
				tr.DestinationPath = &dir
			}))
			id := itoa64(tr.ID)
			share := func(rel string) string {
				t.Helper()
				response := owner.PostJSON("/files/share", map[string]any{"path": rel, "hours": 1}).AssertOK()
				var result struct {
					URL string `json:"url"`
				}
				if err := json.Unmarshal([]byte(response.Body), &result); err != nil {
					t.Fatal(err)
				}
				u, err := url.Parse(result.URL)
				if err != nil {
					t.Fatal(err)
				}
				return u.RequestURI()
			}
			old := share(child)
			other := share("bundle-other.txt")
			raw, err := urls.TemporarySignedURL(client.Context(), "/shared/download", time.Hour, url.Values{"path": {child}})
			if err != nil {
				t.Fatal(err)
			}
			legacy, err := url.Parse(raw)
			if err != nil {
				t.Fatal(err)
			}
			guest.Get(legacy.String()).AssertNotFound()
			guest.Get(old).AssertOK()

			svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusInfected, Engine: "fixture"}}
			owner.Post("/transfers/"+id+"/scan", nil).AssertRedirect("/transfers")
			client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferQuarantined})
			guest.Get(old).AssertNotFound()
			guest.Get(legacy.String()).AssertNotFound()
			guest.Get(other).AssertOK()
			for _, route := range []string{"/files/download", "/files/preview", "/files/zip"} {
				owner.Get(route + "?path=" + child).AssertNotFound()
			}
			archive := owner.Get("/files/zip").AssertOK()
			data := []byte(archive.Body)
			z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range z.File {
				if strings.Contains(f.Name, ".magneto") || strings.Contains(f.Name, "note.txt") {
					t.Fatalf("root ZIP included %s", f.Name)
				}
			}
			owner.Post("/transfers/"+id+"/retry", nil).AssertInvalid("transfer")
			owner.Delete("/transfers/" + id).AssertInvalid("transfer")

			write(child, "replacement")
			guest.Get(old).AssertNotFound()
			if release {
				svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean, Engine: "fixture"}}
				owner.Post("/transfers/"+id+"/scan", nil).AssertInvalid("transfer")
				if data, err := os.ReadFile(filepath.Join(root, child)); err != nil || string(data) != "replacement" {
					t.Fatal("release overwrote a replacement")
				}
				if err := os.Rename(filepath.Join(root, dir), filepath.Join(root, "replacement")); err != nil {
					t.Fatal(err)
				}
				owner.Post("/transfers/"+id+"/scan", nil).AssertRedirect("/transfers")
				client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted})
				if data, err := os.ReadFile(filepath.Join(root, child)); err != nil || string(data) != "isolated fixture" {
					t.Fatal("clean payload was not restored")
				}
			} else {
				owner.Delete("/transfers/" + id + "?delete_files=1").AssertRedirect("/transfers")
				client.AssertDatabaseMissing("transfers", db.Values{"id": tr.ID})
				if data, err := os.ReadFile(filepath.Join(root, child)); err != nil || string(data) != "replacement" {
					t.Fatal("deletion removed the replacement")
				}
			}
			guest.Get(old).AssertNotFound()
			guest.Get(legacy.String()).AssertNotFound()
			svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean, Engine: "fixture"}}
			guest.Get(share(child)).AssertOK()
			guest.Get(other).AssertOK()
		})
	}
}

func TestPendingIsolationBlocksServingUntilMoveCanBeRetried(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	owner := client.ActingAs(&user)
	ctx := client.Context()
	v := services.From(ctx).Vault
	root, err := v.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	rel := "fixture.txt"
	for _, name := range []string{rel, "other.txt", ".magneto-quarantine"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("test fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old, err := urls.TemporarySignedURL(ctx, "/shared/download", time.Hour, url.Values{"path": {rel}})
	if err != nil {
		t.Fatal(err)
	}
	tr := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
		tr.UserID, tr.DestinationPath, tr.ScanStatus = user.ID, &rel, models.ScanInfected
	}))
	if err := actions.QuarantineTransfer(ctx, &tr); err == nil {
		t.Fatal("expected storage error")
	}
	client.AssertDatabaseHas("quarantine_entries", db.Values{"transfer_id": tr.ID, "state": "pending"})
	client.NewBrowser().Get(old).AssertNotFound()
	for _, route := range []string{"/files/download?path=" + rel, "/files/preview?path=" + rel, "/files/zip"} {
		owner.Get(route).AssertNotFound()
	}
	owner.PostJSON("/files/rename", map[string]any{"path": rel, "name": "renamed.txt"}).AssertNotFound()
	owner.Get("/files/download?path=other.txt").AssertOK()
	if err := os.Remove(filepath.Join(root, ".magneto-quarantine")); err != nil {
		t.Fatal(err)
	}
	if err := actions.QuarantineTransfer(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("quarantine_entries", db.Values{"transfer_id": tr.ID, "state": "held"})
	owner.Get("/files/zip").AssertOK()
	client.NewBrowser().Get(old).AssertNotFound()
}
