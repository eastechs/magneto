package transfers

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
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
	if _, _, resolveErr := svc.Vault.Resolve(targetDir); resolveErr != nil {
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
			savedPath, torrentName, torrentHash, saveErr := saveUploadedTorrent(svc.Vault, form.File)
			if saveErr != nil {
				return web.Invalid("source", fmt.Sprintf("Invalid .torrent file: %v", saveErr))
			}
			storedSrc = savedPath
			displayName = torrentName
			infoHash = torrentHash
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
		if infoHash == nil {
			return web.Invalid("source", "Magnet link is missing a valid btih info hash.")
		}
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

	if transfer.SourceType == models.SourceTorrent && strings.Contains(transfer.Source, ".magneto-torrents") {
		_ = os.Remove(transfer.Source)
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

	if opts.DeleteFiles {
		inertia.Flash(r, "toast", fmt.Sprintf("Deleted %q and its files.", transfer.Name))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Removed %q.", transfer.Name))
	}

	return web.RedirectRoute("dashboard")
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

	if err := mi.Write(dst); err != nil {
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
