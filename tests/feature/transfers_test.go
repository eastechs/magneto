package feature_test

import (
	"archive/zip"
	"context"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/factory"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/downloader"
	"app/jobs"
	"app/models"
	"app/scanner"
	"app/services"
	"app/tests"
)

type fakeDownloader struct {
	run func(ctx context.Context, req downloader.Request) (downloader.Result, error)
}

func (f fakeDownloader) Download(ctx context.Context, req downloader.Request, onProgress func(downloader.Progress)) (downloader.Result, error) {
	return f.run(ctx, req)
}

type fakeScanner struct {
	result scanner.Result
}

func (f fakeScanner) Name() string { return f.result.Engine }

func (f fakeScanner) Scan(_ context.Context, _ string) (scanner.Result, error) {
	return f.result, nil
}

func TestMagnetLinkQueuesTransferWithInfoHash(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)

	magnetURI := "magnet:?xt=urn:btih:FDC89A91D4CE8BB1F64A4A73346A6DD0F73D8865"

	client.ActingAs(&user).
		Post("/transfers", url.Values{
			"source":       {magnetURI},
			"auto_extract": {"true"},
		}).
		AssertRedirect("/transfers")

	client.AssertDatabaseHas("transfers", db.Values{
		"user_id":     user.ID,
		"source_type": models.SourceMagnet,
		"info_hash":   "fdc89a91d4ce8bb1f64a4a73346a6dd0f73d8865",
		"status":      models.TransferQueued,
	})

	queued.AssertPushed(func(job queuetest.Job[jobs.ProcessTransfer]) bool {
		return job.Job.TransferID > 0
	})
}

func TestTransferValidationRejectsInvalidSource(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		Post("/transfers", url.Values{"source": {"file:///etc/passwd"}}).
		AssertInvalid("source")

	client.ActingAs(&user).
		Post("/transfers", url.Values{"source": {"magnet:?dn=NoHash"}}).
		AssertInvalid("source")
}

type pathAwareScanner struct {
	infectedSubstring string
}

func (s pathAwareScanner) Name() string { return "path-av" }

func (s pathAwareScanner) Scan(_ context.Context, absPath string) (scanner.Result, error) {
	if info, err := os.Stat(absPath); err == nil && info.IsDir() {
		return scanner.Result{
			Status:  scanner.StatusInfected,
			Engine:  "path-av",
			Summary: "Threat found inside extracted directory",
			Threats: []string{"Extracted.Malware"},
		}, nil
	}
	return scanner.Result{Status: scanner.StatusClean, Engine: "path-av", Summary: "clean"}, nil
}

func TestPostExtractionScanQuarantinesInfectedExtractedFiles(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	svc.Downloader = fakeDownloader{
		run: func(_ context.Context, _ downloader.Request) (downloader.Result, error) {
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				return downloader.Result{}, err
			}
			zipPath := filepath.Join(root, "hidden.zip")
			writeTestZip(t, zipPath, map[string]string{"nested.bin": "payload"})
			return downloader.Result{
				Name:           "hidden.zip",
				DestinationRel: "hidden.zip",
				TotalBytes:     128,
			}, nil
		},
	}
	svc.Scanner = pathAwareScanner{}

	transfer := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
		tr.UserID = user.ID
		tr.Status = models.TransferQueued
		tr.AutoExtract = true
	}))

	client.Attempt(jobs.ProcessTransfer{TransferID: transfer.ID}).AssertSucceeded()

	updated, err := model.Find[models.Transfer](client.Context(), transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.TransferQuarantined {
		t.Fatalf("expected quarantined after extracted dir scan, got %s", updated.Status)
	}
	if updated.ScanStatus != models.ScanInfected {
		t.Fatalf("expected infected scan status, got %s", updated.ScanStatus)
	}
}

func TestProcessTransferDownloadsScansAndAutoExtractsArchive(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	svc.Downloader = fakeDownloader{
		run: func(_ context.Context, _ downloader.Request) (downloader.Result, error) {
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				return downloader.Result{}, err
			}
			zipPath := filepath.Join(root, "sample.zip")
			writeTestZip(t, zipPath, map[string]string{
				"notes.txt": "extracted from magneto",
			})
			info, err := os.Stat(zipPath)
			if err != nil {
				return downloader.Result{}, err
			}
			return downloader.Result{
				Name:           "sample.zip",
				DestinationRel: "sample.zip",
				TotalBytes:     info.Size(),
			}, nil
		},
	}
	svc.Scanner = fakeScanner{
		result: scanner.Result{
			Status:  scanner.StatusClean,
			Engine:  "test-av",
			Summary: "0 threats found",
		},
	}

	transfer := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
		tr.UserID = user.ID
		tr.Status = models.TransferQueued
		tr.AutoExtract = true
	}))

	client.Attempt(jobs.ProcessTransfer{TransferID: transfer.ID}).AssertSucceeded()

	updated, err := model.Find[models.Transfer](client.Context(), transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.TransferCompleted {
		t.Fatalf("expected status completed, got %s", updated.Status)
	}
	if updated.ScanStatus != models.ScanClean {
		t.Fatalf("expected scan status clean, got %s", updated.ScanStatus)
	}
	if updated.ExtractedPath == nil || *updated.ExtractedPath != "sample" {
		t.Fatalf("expected extracted path 'sample', got %v", updated.ExtractedPath)
	}

	absExtracted, _, err := svc.Vault.Resolve("sample/notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(absExtracted)
	if err != nil {
		t.Fatalf("expected extracted file to exist: %v", err)
	}
	if string(content) != "extracted from magneto" {
		t.Fatalf("unexpected extracted content: %q", string(content))
	}
}

func TestInfectedScanQuarantinesTransferAndSkipsExtraction(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	svc := services.From(client.Context())

	svc.Downloader = fakeDownloader{
		run: func(_ context.Context, _ downloader.Request) (downloader.Result, error) {
			root, err := svc.Vault.EnsureRoot()
			if err != nil {
				return downloader.Result{}, err
			}
			zipPath := filepath.Join(root, "sketchy.zip")
			writeTestZip(t, zipPath, map[string]string{"payload.txt": "bad"})
			return downloader.Result{
				Name:           "sketchy.zip",
				DestinationRel: "sketchy.zip",
				TotalBytes:     128,
			}, nil
		},
	}
	svc.Scanner = fakeScanner{
		result: scanner.Result{
			Status:  scanner.StatusInfected,
			Engine:  "test-av",
			Summary: "EICAR-Test-Signature",
			Threats: []string{"EICAR-Test-Signature"},
		},
	}

	transfer := client.Create(factories.Transfer.State(func(_ *factory.Faker, tr *models.Transfer) {
		tr.UserID = user.ID
		tr.Status = models.TransferQueued
		tr.AutoExtract = true
	}))

	client.Attempt(jobs.ProcessTransfer{TransferID: transfer.ID}).AssertSucceeded()

	updated, err := model.Find[models.Transfer](client.Context(), transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != models.TransferQuarantined {
		t.Fatalf("expected quarantined status, got %s", updated.Status)
	}
	if updated.ExtractedPath != nil {
		t.Fatalf("expected infected archive not to be extracted, got %v", *updated.ExtractedPath)
	}
}

func writeTestZip(t *testing.T, dst string, entries map[string]string) {
	t.Helper()
	f, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	zw := zip.NewWriter(f)
	for name, body := range entries {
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
