package transfers

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
	"app/models"
	"app/services"
	"app/vault"
)

type CreateTransfer struct {
	Source      string      `json:"source"`
	File        *web.Upload `json:"file"`
	TargetDir   string      `json:"target_dir"`
	AutoExtract *bool       `json:"auto_extract"`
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

	svc := services.From(r)
	diskStats, _ := svc.Vault.Stats()

	return inertia.Render("Transfers/Index", inertia.Props{
		"transfers":          transfers,
		"storage":            diskStats,
		"scannerEngine":      svc.Scanner.Name(),
		"autoExtractDefault": svc.AutoExtractDefault,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Bind[CreateTransfer]()
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	user := models.CurrentUser(r)

	targetDir := vault.NormalizeRel(form.TargetDir)
	if strings.HasPrefix(targetDir, "..") {
		return web.Invalid("target_dir", "Target directory must stay inside Magneto storage.")
	}

	autoExtract := svc.AutoExtractDefault
	if form.AutoExtract != nil {
		autoExtract = *form.AutoExtract
	}

	rawSource := strings.TrimSpace(form.Source)
	if rawSource == "" && form.File == nil {
		return web.Invalid("source", "Paste a magnet link, URL, or choose a .torrent / file to upload.")
	}

	var (
		sourceType  string
		storedSrc   string
		displayName string
		infoHash    *string
		destRel     *string
		totalBytes  int64
	)

	if form.File != nil {
		ext := strings.ToLower(filepath.Ext(form.File.Name))
		if ext == ".torrent" {
			sourceType = models.SourceTorrent
			savedPath, saveErr := saveUploadedTorrent(svc.Vault, form.File)
			if saveErr != nil {
				return web.Fail(saveErr)
			}
			storedSrc = savedPath
			displayName, infoHash = actions.ParseSourceMetadata(sourceType, savedPath, form.File.Name)
		} else {
			sourceType = models.SourceUpload
			relPath, size, saveErr := saveUploadedFile(svc.Vault, targetDir, form.File)
			if saveErr != nil {
				return web.Fail(saveErr)
			}
			storedSrc = form.File.Name
			displayName = filepath.Base(relPath)
			destRel = &relPath
			totalBytes = size
		}
	} else if strings.HasPrefix(strings.ToLower(rawSource), "magnet:?") {
		sourceType = models.SourceMagnet
		storedSrc = rawSource
		displayName, infoHash = actions.ParseSourceMetadata(sourceType, rawSource, "")
	} else {
		parsed, parseErr := url.Parse(rawSource)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return web.Invalid("source", "Enter a valid magnet:? link or http(s):// URL.")
		}
		sourceType = models.SourceURL
		storedSrc = rawSource
		displayName, infoHash = actions.ParseSourceMetadata(sourceType, rawSource, "")
	}

	transfer := models.Transfer{
		UserID:          user.ID,
		Name:            displayName,
		SourceType:      sourceType,
		Source:          storedSrc,
		InfoHash:        infoHash,
		Status:          models.TransferQueued,
		AutoExtract:     autoExtract,
		TargetDir:       targetDir,
		DestinationPath: destRel,
		TotalBytes:      totalBytes,
		DownloadedBytes: totalBytes,
		ScanStatus:      models.ScanPending,
	}
	if err := model.Create(r, &transfer); err != nil {
		return web.Fail(err)
	}

	if _, err := queue.Dispatch(r, jobs.ProcessTransfer{TransferID: transfer.ID}); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Queued %q.", transfer.Name))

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

	var opts DeleteTransferOptions
	_ = r.QueryInto(&opts)

	if transfer.IsActive() && transfer.Status != models.TransferQueued {
		transfer.Status = models.TransferCancelling
		if err := model.Save(r, &transfer); err != nil {
			return web.Fail(err)
		}
		inertia.Flash(r, "toast", fmt.Sprintf("Cancelling %q...", transfer.Name))
		return web.RedirectRoute("dashboard")
	}

	if opts.DeleteFiles {
		svc := services.From(r)
		if transfer.DestinationPath != nil && *transfer.DestinationPath != "" {
			_ = svc.Vault.Delete(*transfer.DestinationPath)
		}
		if transfer.ExtractedPath != nil && *transfer.ExtractedPath != "" {
			_ = svc.Vault.Delete(*transfer.ExtractedPath)
		}
	}

	if err := model.Delete(r, &transfer); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Removed %q.", transfer.Name))

	return web.RedirectRoute("dashboard")
}

func saveUploadedTorrent(v *vault.Vault, upload *web.Upload) (string, error) {
	dir, err := v.EnsureDir(".magneto-torrents")
	if err != nil {
		return "", err
	}

	src, err := upload.Open()
	if err != nil {
		return "", err
	}
	defer src.Close()

	dst, err := os.CreateTemp(dir, "upload-*.torrent")
	if err != nil {
		return "", err
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		_ = os.Remove(dst.Name())
		return "", err
	}

	return dst.Name(), nil
}

func saveUploadedFile(v *vault.Vault, targetDir string, upload *web.Upload) (string, int64, error) {
	absDir, err := v.EnsureDir(targetDir)
	if err != nil {
		return "", 0, err
	}

	safeName := vault.SanitizeName(upload.Name)
	absTarget := filepath.Join(absDir, safeName)
	if _, statErr := os.Stat(absTarget); statErr == nil {
		ext := filepath.Ext(safeName)
		stem := strings.TrimSuffix(safeName, ext)
		for i := 2; i < 1000; i++ {
			candidate := filepath.Join(absDir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
			if _, err := os.Stat(candidate); os.IsNotExist(err) {
				absTarget = candidate
				break
			}
		}
	}

	src, err := upload.Open()
	if err != nil {
		return "", 0, err
	}
	defer src.Close()

	dst, err := os.OpenFile(absTarget, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return "", 0, err
	}
	defer dst.Close()

	written, err := io.Copy(dst, src)
	if err != nil {
		_ = os.Remove(absTarget)
		return "", 0, err
	}

	rel, err := v.Relative(absTarget)
	if err != nil {
		return "", 0, err
	}

	return rel, written, nil
}
