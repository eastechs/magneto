package transfers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/downloader"
	"app/jobs"
	"app/models"
	"app/services"
	"app/vault"
)

type CreateTransfer struct {
	Source                    string        `json:"source"`
	File                      *web.Upload   `json:"file"`
	Files                     []*web.Upload `json:"files"`
	TargetDir                 string        `json:"target_dir"`
	AutoExtract               *bool         `json:"auto_extract"`
	DeleteArchiveAfterExtract bool          `json:"delete_archive_after_extract"`
	UseYtdlp                  bool          `json:"use_ytdlp"`
	MediaFormat               string        `json:"media_format"`
	SelectedFiles             []string      `json:"selected_files"`
}

type createTransferLinks struct {
	Source                    string   `json:"source"`
	TargetDir                 string   `json:"target_dir"`
	AutoExtract               *bool    `json:"auto_extract"`
	DeleteArchiveAfterExtract bool     `json:"delete_archive_after_extract"`
	UseYtdlp                  bool     `json:"use_ytdlp"`
	MediaFormat               string   `json:"media_format"`
	SelectedFiles             []string `json:"selected_files"`
}

type DeleteTransferOptions struct {
	DeleteFiles bool `json:"delete_files"`
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	transfers, err := model.Query[models.Transfer]().
		WhereEq("user_id", user.ID).
		Latest("created_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfers": transfers})
	}

	return inertia.Render("Transfers/Index", inertia.Props{
		"transfers": transfers,
	})
}

func Summary(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	all, err := model.Query[models.Transfer]().
		WhereEq("user_id", user.ID).
		Latest("updated_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	activeCount := 0
	var recentFinished []map[string]any
	for i := range all {
		t := &all[i]
		if t.IsActive() {
			activeCount++
			continue
		}
		if len(recentFinished) < 10 && (t.Status == models.TransferCompleted || t.Status == models.TransferFailed || t.Status == models.TransferQuarantined) {
			recentFinished = append(recentFinished, map[string]any{
				"id":            t.ID,
				"name":          t.Name,
				"status":        t.Status,
				"total_bytes":   t.TotalBytes,
				"scan_engine":   t.ScanEngine,
				"error_message": t.ErrorMessage,
				"updated_at":    t.UpdatedAt,
			})
		}
	}

	return web.JSON(map[string]any{
		"active_count":    activeCount,
		"recent_finished": recentFinished,
	})
}

func bindCreateTransfer(r *web.Request) (CreateTransfer, error) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/") {
		return r.Bind[CreateTransfer]()
	}

	links, err := r.Bind[createTransferLinks]()
	if err != nil {
		return CreateTransfer{}, err
	}
	return CreateTransfer{
		Source:                    links.Source,
		TargetDir:                 links.TargetDir,
		AutoExtract:               links.AutoExtract,
		DeleteArchiveAfterExtract: links.DeleteArchiveAfterExtract,
		UseYtdlp:                  links.UseYtdlp,
		MediaFormat:               links.MediaFormat,
		SelectedFiles:             links.SelectedFiles,
	}, nil
}

func Store(r *web.Request) *web.Response {
	form, err := bindCreateTransfer(r)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	user := models.CurrentUser(r)

	targetDir := vault.NormalizeRel(form.TargetDir)
	if _, _, resolveErr := svc.Vault.Resolve(targetDir); resolveErr != nil {
		return web.Invalid("target_dir", "Target directory must stay inside Magneto storage.")
	}

	autoExtract := svc.AutoExtractDefault
	if form.AutoExtract != nil {
		autoExtract = *form.AutoExtract
	}

	uploads := make([]*web.Upload, 0, len(form.Files)+1)
	if form.File != nil {
		uploads = append(uploads, form.File)
	}
	for _, f := range form.Files {
		if f != nil {
			uploads = append(uploads, f)
		}
	}

	links := parseBatchLinks(form.Source)
	if len(links) == 0 && len(uploads) == 0 {
		return web.Invalid("source", "Paste one or more magnet links / URLs, or choose files to upload.")
	}

	var selectedJSON *string
	if len(form.SelectedFiles) > 0 {
		if raw, err := json.Marshal(form.SelectedFiles); err == nil {
			s := string(raw)
			selectedJSON = &s
		}
	}

	created := make([]models.Transfer, 0, len(links)+len(uploads))

	for _, upload := range uploads {
		var (
			sourceType  string
			storedSrc   string
			displayName string
			infoHash    *string
			destRel     *string
			totalBytes  int64
			selected    *string
		)

		ext := strings.ToLower(filepath.Ext(upload.Name))
		if ext == ".torrent" {
			if upload.Size > svc.TorrentBytes {
				return web.Invalid("source", fmt.Sprintf("Torrent metadata exceeds %d MiB.", svc.TorrentBytes>>20))
			}
			sourceType = models.SourceTorrent
			savedPath, torrentName, torrentHash, saveErr := saveUploadedTorrent(svc.Vault, upload)
			if saveErr != nil {
				return web.Invalid("source", fmt.Sprintf("Invalid .torrent file %q: %v", upload.Name, saveErr))
			}
			storedSrc = savedPath
			displayName = torrentName
			infoHash = torrentHash
			if len(uploads) == 1 {
				selected = selectedJSON
			}
		} else {
			sourceType = models.SourceUpload
			relPath, size, saveErr := saveUploadedFile(svc.Vault, targetDir, upload)
			if saveErr != nil {
				return web.Fail(saveErr)
			}
			storedSrc = upload.Name
			displayName = filepath.Base(relPath)
			destRel = &relPath
			totalBytes = size
		}

		tr := models.Transfer{
			UserID:                    user.ID,
			Name:                      displayName,
			SourceType:                sourceType,
			Source:                    storedSrc,
			InfoHash:                  infoHash,
			Status:                    models.TransferQueued,
			AutoExtract:               autoExtract,
			DeleteArchiveAfterExtract: form.DeleteArchiveAfterExtract,
			TargetDir:                 targetDir,
			DestinationPath:           destRel,
			SelectedFiles:             selected,
			TotalBytes:                totalBytes,
			DownloadedBytes:           totalBytes,
			ScanStatus:                models.ScanPending,
		}
		if err := model.Create(r, &tr); err != nil {
			return web.Fail(err)
		}
		if _, err := queue.Dispatch(r, jobs.NewProcessTransfer(r, tr.ID)); err != nil {
			return web.Fail(err)
		}
		created = append(created, tr)
	}

	for _, rawLink := range links {
		var (
			sourceType  string
			displayName string
			infoHash    *string
		)

		if strings.HasPrefix(strings.ToLower(rawLink), "magnet:?") {
			sourceType = models.SourceMagnet
			displayName, infoHash = actions.ParseSourceMetadata(sourceType, rawLink, "")
			if infoHash == nil {
				return web.Invalid("source", fmt.Sprintf("Magnet link is missing a valid btih info hash: %q", rawLink))
			}
		} else {
			parsed, parseErr := url.Parse(rawLink)
			if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return web.Invalid("source", fmt.Sprintf("Enter valid magnet:? links or http(s):// URLs (invalid: %q).", rawLink))
			}
			if form.UseYtdlp || downloader.IsMediaPageURL(rawLink) {
				sourceType = models.SourceMedia
			} else {
				sourceType = models.SourceURL
			}
			displayName, infoHash = actions.ParseSourceMetadata(models.SourceURL, rawLink, "")
		}

		mediaFormat := "best"
		switch strings.ToLower(strings.TrimSpace(form.MediaFormat)) {
		case "1080p", "720p", "audio":
			mediaFormat = strings.ToLower(strings.TrimSpace(form.MediaFormat))
		}

		tr := models.Transfer{
			UserID:                    user.ID,
			Name:                      displayName,
			SourceType:                sourceType,
			Source:                    rawLink,
			InfoHash:                  infoHash,
			Status:                    models.TransferQueued,
			AutoExtract:               autoExtract,
			DeleteArchiveAfterExtract: form.DeleteArchiveAfterExtract,
			TargetDir:                 targetDir,
			MediaFormat:               mediaFormat,
			ScanStatus:                models.ScanPending,
		}
		if err := model.Create(r, &tr); err != nil {
			return web.Fail(err)
		}
		if _, err := queue.Dispatch(r, jobs.NewProcessTransfer(r, tr.ID)); err != nil {
			return web.Fail(err)
		}
		created = append(created, tr)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.Created(map[string]any{"transfers": created})
	}

	if len(created) == 1 {
		inertia.Flash(r, "toast", fmt.Sprintf("Queued %q.", created[0].Name))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Queued %d transfers.", len(created)))
	}

	return web.RedirectRoute("dashboard")
}

func Destroy(r *web.Request) *web.Response {
	transfer, err := model.FromRoute[models.Transfer](r, "transfer")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageTransfer(&transfer)); err != nil {
		return web.Fail(err)
	}

	if r.URL.Query().Get("cancel_scan") == "1" {
		if !transfer.IsRescanning() {
			return web.Invalid("transfer", "Re-scan already finished.")
		}
		if err := actions.CancelRescan(r, transfer.ID); err != nil {
			return web.Fail(err)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			return web.JSON(map[string]string{"status": "cancelling"})
		}
		return web.RedirectRoute("dashboard")
	}
	unlock, err := actions.LockTransfer(r, &transfer)
	if err != nil {
		return web.Fail(err)
	}
	defer unlock()

	if transfer.IsRescanning() {
		return web.Invalid("transfer", "Wait for the re-scan to finish.")
	}
	var opts DeleteTransferOptions
	_ = r.QueryInto(&opts)

	if transfer.IsActive() && transfer.Status != models.TransferQueued {
		changed, err := db.Table("transfers").WhereEq("id", transfer.ID).WhereIn("status", []string{models.TransferDownloading, models.TransferFetchingMetadata, models.TransferScanning, models.TransferExtracting, models.TransferCancelling}).Update(r, db.Values{"status": models.TransferCancelling})
		if err != nil {
			return web.Fail(err)
		}
		if changed == 0 {
			return web.Invalid("transfer", "Transfer already finished.")
		}
		transfer.Status = models.TransferCancelling
		if strings.HasPrefix(r.URL.Path, "/api/") {
			return web.JSON(map[string]any{"status": "cancelling", "transfer": transfer})
		}
		inertia.Flash(r, "toast", fmt.Sprintf("Cancelling %q...", transfer.Name))
		return web.RedirectRoute("dashboard")
	}

	if transfer.Status == models.TransferQuarantined {
		if !opts.DeleteFiles {
			return web.Invalid("transfer", "Use Delete + Files to remove a quarantined transfer.")
		}
		if err := actions.DeleteQuarantined(r, &transfer); err != nil {
			return web.Fail(err)
		}
		if transfer.SourceType == models.SourceTorrent && strings.Contains(transfer.Source, ".magneto-torrents") {
			_ = os.Remove(transfer.Source)
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			return web.JSON(map[string]any{"deleted": true, "id": transfer.ID, "deleted_files": true})
		}
		inertia.Flash(r, "toast", fmt.Sprintf("Deleted %q and its quarantined files.", transfer.Name))
		return web.RedirectRoute("dashboard")
	}

	if transfer.SourceType == models.SourceTorrent && strings.Contains(transfer.Source, ".magneto-torrents") {
		_ = os.Remove(transfer.Source)
	}

	if opts.DeleteFiles {
		svc := services.From(r)
		for _, rel := range []*string{transfer.DestinationPath, transfer.ExtractedPath} {
			if rel == nil || *rel == "" {
				continue
			}
			if err := svc.Vault.Delete(*rel); err != nil && !errors.Is(err, vault.ErrNotFound) {
				return web.Fail(err)
			}
		}
	}

	if err := services.From(r).Vault.ForgetTransfer(transfer.ID); err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &transfer); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"deleted": true, "id": transfer.ID, "deleted_files": opts.DeleteFiles})
	}

	if opts.DeleteFiles {
		inertia.Flash(r, "toast", fmt.Sprintf("Deleted %q and its files.", transfer.Name))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Removed %q.", transfer.Name))
	}

	return web.RedirectRoute("dashboard")
}

func parseBatchLinks(raw string) []string {
	var links []string
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			links = append(links, trimmed)
		}
	}
	return links
}

func saveUploadedTorrent(v *vault.Vault, upload *web.Upload) (savedPath string, displayName string, infoHash *string, err error) {
	src, err := upload.Open()
	if err != nil {
		return "", "", nil, err
	}
	defer src.Close()

	mi, err := metainfo.Load(src)
	if err != nil {
		return "", "", nil, err
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return "", "", nil, err
	}

	dir, err := v.InternalDir(".magneto-torrents")
	if err != nil {
		return "", "", nil, err
	}

	dst, err := os.CreateTemp(dir, "upload-*.torrent")
	if err != nil {
		return "", "", nil, err
	}
	defer dst.Close()

	if err := mi.Write(v.Writer(dst)); err != nil {
		_ = os.Remove(dst.Name())
		return "", "", nil, err
	}

	name := strings.TrimSpace(info.BestName())
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(upload.Name), ".torrent")
	}
	hash := mi.HashInfoBytes().HexString()

	return dst.Name(), name, &hash, nil
}

func saveUploadedFile(v *vault.Vault, targetDir string, upload *web.Upload) (string, int64, error) {
	absDir, err := v.EnsureDir(targetDir)
	if err != nil {
		return "", 0, err
	}

	safeName := vault.SanitizeName(upload.Name)
	src, err := upload.Open()
	if err != nil {
		return "", 0, err
	}
	defer src.Close()

	dst, err := os.CreateTemp(absDir, ".magneto-upload-*.part")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(dst.Name())

	written, copyErr := io.Copy(v.Writer(dst), src)
	closeErr := dst.Close()
	if copyErr != nil {
		return "", 0, copyErr
	}
	if closeErr != nil {
		return "", 0, closeErr
	}
	absTarget, err := vault.MoveUnique(dst.Name(), absDir, safeName)
	if err != nil {
		return "", 0, err
	}

	rel, err := v.Relative(absTarget)
	return rel, written, err
}
