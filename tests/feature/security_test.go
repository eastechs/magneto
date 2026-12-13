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
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"
	"go.laravel.com/webtest"

	"app/actions"
	"app/database/factories"
	"app/downloader"
	"app/jobs"
	"app/models"
	"app/scanner"
	"app/services"
	"app/tests"
)

func TestShareRevocationReplacementAndExpiry(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	owner := client.ActingAs(&user)
	guest := client.NewBrowser()
	svc := services.From(client.Context())
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean}}
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	name := "private.txt"
	file := filepath.Join(root, name)
	write := func(s string) {
		if err := os.WriteFile(file, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("first")
	share := func() string {
		t.Helper()
		res := owner.PostJSON("/files/share", map[string]any{"path": name, "hours": 1}).AssertOK()
		var payload struct {
			URL string `json:"url"`
		}
		if err := json.Unmarshal([]byte(res.Body), &payload); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(payload.URL)
		if err != nil || strings.Contains(payload.URL, name) {
			t.Fatalf("expected opaque link, got %v", err)
		}
		return u.RequestURI()
	}
	old := share()
	guest.Get(old).AssertOK()
	if got := guest.WithHeader("Range", "bytes=2-4").Get(old).AssertStatus(206).Body; string(got) != "rst" {
		t.Fatalf("unexpected range body %q", got)
	}
	if err := os.Rename(file, file+".old"); err != nil {
		t.Fatal(err)
	}
	write("other")
	guest.Get(old).AssertNotFound()
	first, second := share(), share()
	owner.Delete("/files/share?path=" + name).AssertNoContent()
	guest.Get(first).AssertNotFound()
	guest.Get(second).AssertNotFound()
	current := share()
	guest.Get(current).AssertOK()
	client.Travel(2 * time.Hour)
	guest.Get(current).AssertForbidden()
}

func TestUncheckedContentPolicy(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MAGNETO_ALLOW_UNSCANNED": "false"}))
	user := client.Create(factories.User)
	owner := client.ActingAs(&user)
	svc := services.From(client.Context())
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	writeTestZip(t, filepath.Join(root, "incoming.zip"), map[string]string{"content": "body"})
	for _, status := range []scanner.Status{scanner.StatusSkipped, scanner.StatusPartial, scanner.StatusInfected, scanner.StatusFailed} {
		svc.Scanner = fakeScanner{result: scanner.Result{Status: status}}
		for _, endpoint := range []string{"/files/share", "/files/extract"} {
			owner.PostJSON(endpoint, map[string]any{"path": "incoming.zip"}).AssertInvalid("path")
		}
	}
	svc.Scanner = pathAwareScanner{}
	owner.PostJSON("/files/extract", map[string]any{"path": "incoming.zip"}).AssertInvalid("path")
	svc.Scanner = scanner.Noop{}
	tr := models.Transfer{UserID: user.ID, Name: "incoming.zip", SourceType: models.SourceUpload, Source: "incoming.zip", DestinationPath: new("incoming.zip"), Status: models.TransferQueued, ScanStatus: models.ScanPending, AutoExtract: true}
	if err := model.Create(client.Context(), &tr); err != nil {
		t.Fatal(err)
	}
	if err := actions.ProcessTransfer(client.Context(), tr.ID); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "scan_status": models.ScanSkipped})
	if _, err := os.Stat(filepath.Join(root, "incoming")); !os.IsNotExist(err) {
		t.Fatalf("unverified output published: %v", err)
	}
	client.AssertDatabaseCount("file_shares", 0)
}

func TestPruningRequiresSameFeedAndUnchangedFile(t *testing.T) {
	c := tests.New(t)
	u := c.Create(factories.User)
	ctx := c.Context()
	svc := services.From(ctx)
	feed := models.RSSFeed{UserID: u.ID, Name: "feed", URL: "https://example.test", TargetDir: "shows", PruneOldestOnLowSpace: true}
	if err := model.Create(ctx, &feed); err != nil {
		t.Fatal(err)
	}
	dir, err := svc.Vault.EnsureDir(feed.TargetDir)
	if err != nil {
		t.Fatal(err)
	}
	svc.Downloader = fakeDownloader{run: func(_ context.Context, r downloader.Request) (downloader.Result, error) {
		name := filepath.Base(r.Source)
		err := os.WriteFile(filepath.Join(dir, name), []byte("file"), 0600)
		return downloader.Result{Name: name, DestinationRel: "shows/" + name, TotalBytes: 4}, err
	}}
	run := func(name string) {
		t.Helper()
		tr := models.Transfer{UserID: u.ID, RSSFeedID: &feed.ID, Name: name, TargetDir: feed.TargetDir, SourceType: models.SourceURL, Source: "https://example.test/" + name, Status: models.TransferQueued, ScanStatus: models.ScanPending}
		if err := model.Create(ctx, &tr); err != nil {
			t.Fatal(err)
		}
		if err := actions.ProcessTransfer(ctx, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
	run("from-feed")
	run("changed")
	for _, name := range []string{"changed", "unrelated"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	svc.MinFreeBytes = 1 << 60
	run("trigger")
	if _, err := os.Stat(filepath.Join(dir, "from-feed")); !os.IsNotExist(err) {
		t.Fatalf("feed file still present: %v", err)
	}
	for _, name := range []string{"changed", "unrelated"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != "replacement" {
			t.Fatalf("unexpected deletion of %q", name)
		}
	}
}

func TestLargeTransferManualReview(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MAGNETO_ALLOW_UNSCANNED": "false", "MAGNETO_MAX_EXTRACT_GB": "99", "MAGNETO_MAX_EXTRACT_FILES": "12345"}))
	user := client.Create(factories.User)
	owner := client.ActingAs(&user)
	ctx := client.Context()
	svc := services.From(ctx)
	if svc.Vault.MaxExtractBytes != 99<<30 || svc.Vault.MaxExtractFiles != 12345 {
		t.Fatal("extraction limits ignored")
	}
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "large.zip")
	writeTestZip(t, file, map[string]string{"movie": "contents"})
	token := "mg_test_large_file_policy"
	sum := sha256.Sum256([]byte(token))
	user.APITokenHash = new(hex.EncodeToString(sum[:]))
	user.APITokenPrefix = new(token[:10])
	if err := model.Save(ctx, &user); err != nil {
		t.Fatal(err)
	}
	api := client.NewBrowser().WithToken(token)
	segmented := fakeScanner{result: scanner.Result{Status: scanner.StatusSegmented, Summary: "scanned in sections"}}
	svc.Scanner = segmented
	tr := models.Transfer{UserID: user.ID, Name: "large.zip", SourceType: models.SourceUpload, Source: "large.zip", DestinationPath: new("large.zip"), Status: models.TransferQueued, ScanStatus: models.ScanPending, AutoExtract: true}
	if err := model.Create(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	if err := actions.ProcessTransfer(ctx, tr.ID); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "scan_status": models.ScanSegmented})
	if got, err := os.ReadFile(filepath.Join(root, "large", "movie")); err != nil || string(got) != "contents" {
		t.Fatalf("segmented extraction: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(root, "large")); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{"/files/share", "/files/extract"} {
		form := map[string]any{"path": "large.zip", "review": true}
		res := owner.PostJSON(endpoint, form).AssertStatus(409)
		var body struct {
			Version string `json:"review_version"`
		}
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil || body.Version == "" {
			t.Fatalf("review: %v %s", err, res.Body)
		}
		form["approve_version"] = "stale"
		owner.PostJSON(endpoint, form).AssertInvalid("path")
		form["approve_version"] = body.Version
		api.PostJSON("/api"+endpoint, form).AssertInvalid("path")
		for _, status := range []scanner.Status{scanner.StatusPartial, scanner.StatusSkipped, scanner.StatusInfected, scanner.StatusFailed} {
			svc.Scanner = fakeScanner{result: scanner.Result{Status: status}}
			owner.PostJSON(endpoint, form).AssertInvalid("path")
		}
		svc.Scanner = segmented
		owner.PostJSON(endpoint, form).AssertOK()
	}
	client.AssertDatabaseCount("file_shares", 1)
	if got, err := os.ReadFile(filepath.Join(root, "large", "movie")); err != nil || string(got) != "contents" {
		t.Fatalf("reviewed extraction: %v", err)
	}
}

func TestDirectDownloadBeyondTwoGiB(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	root, err := services.From(client.Context()).Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(root, "huge.iso"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err = file.WriteAt([]byte("tail"), 3<<30); err != nil {
		t.Fatal(err)
	}
	owner := client.ActingAs(&user)
	services.From(client.Context()).Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean}}
	queued := queuetest.New(client)
	pending := owner.PostJSON("/files/share", map[string]any{"path": "huge.iso"}).AssertStatus(202)
	var response struct{ Operation string }
	if err := json.Unmarshal([]byte(pending.Body), &response); err != nil || response.Operation == "" {
		t.Fatal(pending.Body)
	}
	var check jobs.FileOperation
	queued.AssertPushed(func(j queuetest.Job[jobs.FileOperation]) bool { check = j.Job; return check.Path == "huge.iso" })
	if err := check.Handle(client.Context()); err != nil {
		t.Fatal(err)
	}
	poll := map[string]any{"path": "huge.iso", "operation": response.Operation}
	signed := owner.PostJSON("/files/share", poll).AssertOK()
	owner.PostJSON("/files/share", poll).AssertInvalid("path")
	var grant struct{ URL string }
	if err := json.Unmarshal([]byte(signed.Body), &grant); err != nil {
		t.Fatal(err)
	}
	link, err := url.Parse(grant.URL)
	if err != nil {
		t.Fatal(err)
	}
	guest := client.NewBrowser().WithHeader("Range", "bytes=3221225472-")
	shared := guest.Get(link.RequestURI()).AssertStatus(206).AssertHeader("Content-Range", "bytes 3221225472-3221225475/3221225476")
	if string(shared.Body) != "tail" {
		t.Fatalf("signed range: %q", shared.Body)
	}
	res := owner.WithHeader("Range", "bytes=3221225472-").Get("/files/download?bundle=1&path=huge.iso").AssertStatus(206).AssertHeader("Content-Range", "bytes 3221225472-3221225475/3221225476")
	if string(res.Body) != "tail" {
		t.Fatalf("range: %q", res.Body)
	}
}

func TestConfiguredMultipartLimit(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MAGNETO_MAX_UPLOAD_MB": "1"}))
	user := client.Create(factories.User)
	client.ActingAs(&user).Upload("/transfers", nil, webtest.File{Field: "file", Name: "too-large.iso", Content: make([]byte, 2<<20)}).AssertStatus(413)
	client.AssertDatabaseCount("transfers", 0)
}

func TestLargeRescanRunsOffRequest(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"MAGNETO_CLAMAV_MAX_STREAM_MB": "1"}))
	user := client.Create(factories.User)
	ctx := client.Context()
	raw := "mg_queued_rescan_test"
	sum := sha256.Sum256([]byte(raw))
	user.APITokenHash = new(hex.EncodeToString(sum[:]))
	user.APITokenPrefix = new(raw[:10])
	if err := model.Save(ctx, &user); err != nil {
		t.Fatal(err)
	}
	api := client.WithToken(raw)
	queued := queuetest.New(client)
	svc := services.From(ctx)
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusSegmented, Summary: "scanned in sections"}}
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "image.iso"), make([]byte, 2<<20), 0600); err != nil {
		t.Fatal(err)
	}
	tr := models.Transfer{UserID: user.ID, Name: "image.iso", SourceType: models.SourceURL, Source: "https://example.test/image.iso", DestinationPath: new("image.iso"), TotalBytes: 2 << 20, Status: models.TransferCompleted, ScanStatus: models.ScanSkipped}
	if err := model.Create(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	url := "/api/transfers/" + itoa64(tr.ID) + "/scan"
	api.PostJSON(url, nil).AssertStatus(202)
	api.PostJSON(url, nil).AssertInvalid("transfer")
	queued.AssertPushed(func(j queuetest.Job[jobs.RescanTransfer]) bool { return j.Job.TransferID == tr.ID })
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "scan_status": models.ScanScanning})
	job := jobs.RescanTransfer{TransferID: tr.ID}
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "scan_status": models.ScanSegmented})
	api.PostJSON(url, nil).AssertStatus(202)
	if err := job.Failed(ctx, context.DeadlineExceeded); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "scan_status": models.ScanFailed})
	api.PostJSON(url, nil).AssertStatus(202)
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusInfected}}
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferQuarantined, "scan_status": models.ScanInfected})
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusSegmented, Summary: "scanned in sections"}}
	api.PostJSON(url+"?release_sections=1", nil).AssertStatus(202)
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferQuarantined, "scan_status": models.ScanSegmented})
	owner := client.NewBrowser().ActingAs(&user)
	owner.Post("/transfers/"+itoa64(tr.ID)+"/scan?release_sections=1", nil).AssertRedirect("/transfers")
	queued.AssertPushed(func(j queuetest.Job[jobs.RescanTransfer]) bool {
		return j.Job.AllowSections && j.Job.TransferID == tr.ID
	})
	job.AllowSections = true
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "scan_status": models.ScanSegmented})
	api.PostJSON(url, nil).AssertStatus(202)
	api.Delete("/api/transfers/" + itoa64(tr.ID) + "?cancel_scan=1").AssertOK()
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "scan_status": models.ScanFailed})
}

func TestConfiguredRecoveryRetriesSavedDownload(t *testing.T) {
	c := tests.New(t, laraveltest.Env(map[string]string{"MAGNETO_TRANSFER_TRIES": "4", "MAGNETO_TRANSFER_TIMEOUT": "240h", "MAGNETO_DOWNLOAD_IDLE_TIMEOUT": "30m", "MAGNETO_CLAMAV_TIMEOUT": "12m", "MAGNETO_TORRENT_METADATA_MB": "56"}))
	user := c.Create(factories.User)
	ctx := c.Context()
	svc := services.From(ctx)
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "saved.iso"), []byte("payload"), 0600); err != nil {
		t.Fatal(err)
	}
	tr := models.Transfer{UserID: user.ID, Name: "saved.iso", SourceType: models.SourceURL, Source: "https://example.com/saved.iso", DestinationPath: new("saved.iso"), Status: models.TransferScanning, ScanStatus: models.ScanScanning, DownloadedBytes: 7, TotalBytes: 7}
	if err := model.Create(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	svc.Downloader = fakeDownloader{run: func(context.Context, downloader.Request) (downloader.Result, error) {
		t.Fatal("duplicated download")
		return downloader.Result{}, nil
	}}
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusFailed, Summary: "unavailable"}}
	job := jobs.NewProcessTransfer(ctx, tr.ID)
	if opts := job.JobOptions(); opts.Tries != 4 || opts.Timeout != 240*time.Hour || svc.TorrentBytes != 56<<20 {
		t.Fatalf("wrong policy %+v", opts)
	}
	err = job.Handle(ctx)
	if err == nil {
		t.Fatal("expected retryable scan error")
	}
	if err = job.Failed(ctx, err); err != nil {
		t.Fatal(err)
	}
	c.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferFailed})
	queued := queuetest.New(c)
	c.ActingAs(&user).Post("/transfers/"+itoa64(tr.ID)+"/retry", nil).AssertRedirect("/transfers")
	queued.AssertPushed(func(j queuetest.Job[jobs.ProcessTransfer]) bool { return j.Job.TransferID == tr.ID && j.Job.Tries == 4 })
	svc.Scanner = fakeScanner{result: scanner.Result{Status: scanner.StatusClean}}
	if err := job.Handle(ctx); err != nil {
		t.Fatal(err)
	}
	c.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCompleted, "destination_path": "saved.iso", "downloaded_bytes": 7})
}

type stopDuringScan struct {
	requestStop func()
}

func (stopDuringScan) Name() string { return "fixture" }
func (s stopDuringScan) Scan(ctx context.Context, _ string) (scanner.Result, error) {
	s.requestStop()
	select {
	case <-ctx.Done():
		return scanner.Result{}, ctx.Err()
	case <-time.After(4 * time.Second):
		return scanner.Result{Status: scanner.StatusClean}, nil
	}
}

func TestCancelDuringScanRetainsDestination(t *testing.T) {
	c := tests.New(t)
	user := c.Create(factories.User)
	owner := c.ActingAs(&user)
	ctx := c.Context()
	svc := services.From(ctx)
	root, err := svc.Vault.EnsureRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scan.iso"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	tr := models.Transfer{UserID: user.ID, Name: "scan.iso", SourceType: models.SourceURL, Source: "https://example.com/scan.iso", DestinationPath: new("scan.iso"), Status: models.TransferScanning, ScanStatus: models.ScanScanning, TotalBytes: 4}
	if err := model.Create(ctx, &tr); err != nil {
		t.Fatal(err)
	}
	svc.Scanner = stopDuringScan{requestStop: func() { owner.Delete("/transfers/" + itoa64(tr.ID)).AssertRedirect("/transfers") }}
	if err := actions.ProcessTransfer(ctx, tr.ID); err != nil {
		t.Fatal(err)
	}
	c.AssertDatabaseHas("transfers", db.Values{"id": tr.ID, "status": models.TransferCancelled, "destination_path": "scan.iso"})
}
