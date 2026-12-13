package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/downloader"
	"app/models"
	"app/scanner"
	"app/services"
	"app/vault"
)

func ProcessTransfer(ctx context.Context, transferID int64) error {
	return processTransfer(ctx, transferID, false)
}

func RunTransfer(ctx context.Context, id int64) error { return processTransfer(ctx, id, true) }

func FailTransfer(ctx context.Context, id int64, cause error) error {
	t, err := model.Find[models.Transfer](ctx, id)
	if err != nil {
		return err
	}
	if !t.IsActive() || t.IsRescanning() {
		return nil
	}
	if t.Status == models.TransferCancelling {
		return markCancelled(ctx, &t)
	}
	if t.ScanStatus == models.ScanScanning {
		t.ScanStatus = models.ScanFailed
	}
	return markFailed(ctx, &t, cause)
}

// A progress callback or phase transition must never undo a concurrent stop.
func saveStage(ctx context.Context, t *models.Transfer) error {
	return db.Transaction(ctx, func(tx context.Context) error {
		current, err := model.Query[models.Transfer]().WhereEq("id", t.ID).LockForUpdate().First(tx)
		if err != nil {
			return err
		}
		if current.Status == models.TransferCancelling || current.Status == models.TransferCancelled {
			t.Status = models.TransferCancelled
			t.DownloadSpeed, t.Peers = 0, 0
			t.CompletedAt = nil
			if t.ScanStatus == models.ScanScanning {
				t.ScanStatus = models.ScanPending
			}
		}
		return model.Save(tx, t)
	})
}

func processTransfer(ctx context.Context, transferID int64, retry bool) error {
	unlock, err := services.From(ctx).Vault.WorkLock(transferID)
	if err != nil {
		return err
	}
	defer unlock()
	rows, err := model.Query[models.Transfer]().WhereEq("id", transferID).Get(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	transfer := rows[0]

	if !transfer.IsActive() || transfer.IsRescanning() {
		return nil
	}
	if transfer.Status == models.TransferCancelling {
		return markCancelled(ctx, &transfer)
	}

	svc := services.From(ctx)
	work, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				if err := svc.Vault.CheckFreeSpace(svc.MinFreeBytes); err != nil {
					cancel(err)
					return
				}
				cur, err := model.Query[models.Transfer]().WhereEq("id", transferID).Get(work)
				if err == nil && (len(cur) == 0 || cur[0].Status == models.TransferCancelling || cur[0].Status == models.TransferCancelled) {
					cancel(context.Canceled)
					return
				}
			}
		}
	}()
	fail := func(cause error) error {
		check, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer done()
		latest, err := model.Query[models.Transfer]().WhereEq("id", transferID).Get(check)
		if err != nil {
			return err
		}
		if len(latest) == 0 {
			return nil
		}
		if latest[0].Status == models.TransferCancelling || latest[0].Status == models.TransferCancelled {
			return markCancelled(check, &transfer)
		}
		if reason := context.Cause(work); reason != nil {
			cause = reason
		}
		if retry && !errors.Is(cause, vault.ErrLowDiskSpace) {
			return cause
		}
		return markFailed(check, &transfer, cause)
	}

	// Step 1: Download (unless it was a direct file upload already placed in the vault)...
	if transfer.SourceType != models.SourceUpload && (transfer.DestinationPath == nil || *transfer.DestinationPath == "") {
		if err := ensureSpaceForTransfer(ctx, svc, &transfer); err != nil {
			return markFailed(ctx, &transfer, err)
		}

		transfer.Status = models.TransferDownloading
		if transfer.SourceType == models.SourceMagnet {
			transfer.Status = models.TransferFetchingMetadata
		}
		transfer.ErrorMessage = nil
		if err := saveStage(ctx, &transfer); err != nil || transfer.Status == models.TransferCancelled {
			return err
		}

		var selectedFiles []string
		if transfer.SelectedFiles != nil && *transfer.SelectedFiles != "" {
			_ = json.Unmarshal([]byte(*transfer.SelectedFiles), &selectedFiles)
		}

		res, dlErr := svc.Downloader.Download(work, downloader.Request{
			TransferID:    transfer.ID,
			SourceType:    downloader.SourceType(transfer.SourceType),
			Source:        transfer.Source,
			TargetDir:     transfer.TargetDir,
			MediaFormat:   transfer.MediaFormat,
			SelectedFiles: selectedFiles,
		}, func(p downloader.Progress) {
			if work.Err() != nil {
				return
			}
			if p.Name != "" {
				transfer.Name = p.Name
			}
			if p.InfoHash != "" {
				hash := p.InfoHash
				transfer.InfoHash = &hash
			}
			if p.Phase == "fetching_metadata" {
				transfer.Status = models.TransferFetchingMetadata
			} else {
				transfer.Status = models.TransferDownloading
			}
			transfer.DownloadedBytes = p.DownloadedBytes
			transfer.TotalBytes = p.TotalBytes
			transfer.DownloadSpeed = p.DownloadSpeed
			transfer.Peers = p.Peers
			if p.TotalBytes > 0 {
				pct := (float64(p.DownloadedBytes) / float64(p.TotalBytes)) * 100
				if pct > 100 {
					pct = 100
				}
				transfer.Progress = pct
			}
			_, err := db.Table("transfers").WhereEq("id", transfer.ID).WhereIn("status", []string{models.TransferDownloading, models.TransferFetchingMetadata}).Update(work, db.Values{
				"name": transfer.Name, "info_hash": transfer.InfoHash, "status": transfer.Status, "progress": transfer.Progress, "downloaded_bytes": transfer.DownloadedBytes, "total_bytes": transfer.TotalBytes, "download_speed": transfer.DownloadSpeed, "peers": transfer.Peers, "updated_at": date.Now(ctx),
			})
			if err != nil && work.Err() == nil {
				cancel(err)
			}
		})
		if dlErr != nil {
			return fail(dlErr)
		}

		if res.Name != "" {
			transfer.Name = res.Name
		}
		if res.InfoHash != "" {
			hash := res.InfoHash
			transfer.InfoHash = &hash
		}
		if len(res.Files) > 0 {
			if raw, err := json.Marshal(res.Files); err == nil {
				s := string(raw)
				transfer.TorrentFiles = &s
			}
		}
		dest := res.DestinationRel
		transfer.DestinationPath = &dest
		transfer.TotalBytes = res.TotalBytes
		transfer.DownloadedBytes = res.TotalBytes
		transfer.DownloadSpeed = 0
		transfer.Peers = 0
		transfer.Progress = 100
		if err := saveStage(ctx, &transfer); err != nil || transfer.Status == models.TransferCancelled {
			return err
		}

	}

	// Capture feed ownership before a potentially slow scan or extraction.
	feedVersion, err := feedFileVersion(ctx, &transfer)
	if err != nil {
		return markFailed(ctx, &transfer, err)
	}

	if work.Err() != nil {
		return fail(work.Err())
	}
	// Step 2: Threat scan downloaded payload...
	transfer.Status = models.TransferScanning
	transfer.ScanStatus = models.ScanScanning
	if err := saveStage(ctx, &transfer); err != nil || transfer.Status == models.TransferCancelled {
		return err
	}
	if err := ScanTransfer(work, &transfer); err != nil {
		return fail(err)
	}
	if work.Err() != nil && transfer.ScanStatus != models.ScanInfected {
		return fail(work.Err())
	}
	if transfer.ScanStatus == models.ScanFailed {
		return fail(fmt.Errorf("threat scan failed: %s", *transfer.ScanSummary))
	}
	if transfer.ScanStatus == models.ScanInfected {
		if err := QuarantineTransfer(ctx, &transfer); err != nil {
			return err
		}
		DispatchTransferWebhook(ctx, &transfer)
		return nil
	}

	// Step 3: Auto-extract archives if enabled...
	if transfer.AutoExtract && transfer.DestinationPath != nil && *transfer.DestinationPath != "" {
		archivesFound, err := svc.Vault.FindArchives(*transfer.DestinationPath)
		if err != nil {
			return fail(err)
		}
		if len(archivesFound) > 0 {
			if transfer.ScanStatus != models.ScanClean && transfer.ScanStatus != models.ScanSegmented && !(transfer.ScanStatus == models.ScanSkipped && svc.AllowUnscanned) {
				msg := "Skipped automatic extraction because the scan was inconclusive."
				transfer.ErrorMessage = &msg
			} else if spaceErr := ensureSpaceForTransfer(ctx, svc, &transfer); spaceErr != nil {
				return fail(spaceErr)
			} else {
				transfer.Status = models.TransferExtracting
				if err := saveStage(ctx, &transfer); err != nil || transfer.Status == models.TransferCancelled {
					return err
				}

				type extractedPair struct {
					archiveRel   string
					extractedRel string
				}
				var extracted []extractedPair
				for _, archiveRel := range archivesFound {
					previousStatus, previousSummary := transfer.ScanStatus, transfer.ScanSummary
					extractedRel, extractErr := svc.Vault.ExtractChecked(work, archiveRel, func(staged string) error {
						scanAbsolute(work, &transfer, staged)
						switch transfer.ScanStatus {
						case models.ScanInfected:
							if err := quarantineExtraction(ctx, &transfer, staged); err != nil {
								return err
							}
							return ErrUnverified
						case models.ScanFailed:
							return ErrUnverified
						case models.ScanPartial:
							return ErrUnverified
						case models.ScanSkipped:
							if !svc.AllowUnscanned {
								return ErrUnverified
							}
						case models.ScanClean:
							if previousStatus == models.ScanSkipped || previousStatus == models.ScanSegmented {
								transfer.ScanStatus, transfer.ScanSummary = previousStatus, previousSummary
							}
						}
						return nil
					})
					if transfer.ScanStatus == models.ScanInfected {
						if !errors.Is(extractErr, ErrUnverified) {
							return extractErr
						}
						DispatchTransferWebhook(ctx, &transfer)
						return nil
					}
					if errors.Is(extractErr, ErrUnverified) && (transfer.ScanStatus == models.ScanPartial || transfer.ScanStatus == models.ScanSegmented || transfer.ScanStatus == models.ScanSkipped) {
						msg := "Archive retained. Extracted files could not be fully verified. Review them before manual extraction."
						transfer.ErrorMessage = &msg
						break
					}
					if errors.Is(extractErr, ErrUnverified) {
						return fail(extractErr)
					}
					if work.Err() != nil {
						return fail(work.Err())
					}
					if extractErr != nil {
						return markFailed(ctx, &transfer, fmt.Errorf("downloaded, but extraction of %s failed: %w", path.Base(archiveRel), extractErr))
					}
					extracted = append(extracted, extractedPair{archiveRel: archiveRel, extractedRel: extractedRel})
				}

				if len(extracted) > 0 {
					firstExtracted := extracted[0].extractedRel
					transfer.ExtractedPath = &firstExtracted

					if transfer.DeleteArchiveAfterExtract {
						for _, pair := range extracted {
							if err := svc.Vault.Delete(pair.archiveRel); err != nil {
								msg := fmt.Sprintf("Extracted, but could not delete %s: %v", pair.archiveRel, err)
								transfer.ErrorMessage = &msg
								continue
							}
							if transfer.DestinationPath != nil && *transfer.DestinationPath == pair.archiveRel {
								dest := pair.extractedRel
								transfer.DestinationPath = &dest
							}
						}
					}
				}
			}
		}
	}

	if err := rememberFeedFile(ctx, &transfer, feedVersion); err != nil {
		return markFailed(ctx, &transfer, err)
	}
	now := date.Now(ctx)
	transfer.Status = models.TransferCompleted
	transfer.Progress = 100
	transfer.DownloadSpeed = 0
	transfer.CompletedAt = &now

	if err := saveStage(ctx, &transfer); err != nil || transfer.Status == models.TransferCancelled {
		return err
	}
	DispatchTransferWebhook(ctx, &transfer)
	return nil
}

func ScanTransfer(ctx context.Context, transfer *models.Transfer) error {
	if transfer.DestinationPath == nil || *transfer.DestinationPath == "" {
		return nil
	}
	if err := scanPath(ctx, transfer, *transfer.DestinationPath); err != nil {
		return err
	}
	if transfer.ScanStatus == models.ScanInfected || transfer.ScanStatus == models.ScanFailed || transfer.ExtractedPath == nil || *transfer.ExtractedPath == "" || *transfer.ExtractedPath == *transfer.DestinationPath {
		return nil
	}
	firstStatus, firstSummary := transfer.ScanStatus, transfer.ScanSummary
	if err := scanPath(ctx, transfer, *transfer.ExtractedPath); err != nil {
		return err
	}
	// A successful scan of the extracted files cannot erase a gap in the archive scan.
	switch transfer.ScanStatus {
	case models.ScanClean:
		if firstStatus != models.ScanClean {
			transfer.ScanStatus, transfer.ScanSummary = firstStatus, firstSummary
		}
	case models.ScanSegmented:
		if firstStatus == models.ScanPartial || firstStatus == models.ScanSkipped {
			transfer.ScanStatus, transfer.ScanSummary = models.ScanPartial, firstSummary
		}
	case models.ScanSkipped:
		if firstStatus == models.ScanSegmented || firstStatus == models.ScanPartial {
			transfer.ScanStatus = models.ScanPartial
		}
	}

	return nil
}

func scanPath(ctx context.Context, transfer *models.Transfer, relPath string) error {
	svc := services.From(ctx)
	absPath, _, err := svc.Vault.Resolve(relPath)
	if err != nil {
		return err
	}

	scanAbsolute(ctx, transfer, absPath)
	return nil
}

func scanAbsolute(ctx context.Context, transfer *models.Transfer, absPath string) {
	svc := services.From(ctx)
	result, scanErr := svc.Scanner.Scan(ctx, absPath)
	engine := result.Engine
	if engine == "" {
		engine = svc.Scanner.Name()
	}
	transfer.ScanEngine = &engine

	if scanErr != nil {
		summary := scanErr.Error()
		transfer.ScanStatus = models.ScanFailed
		transfer.ScanSummary = &summary
		return
	}

	summary := result.Summary
	transfer.ScanSummary = &summary

	switch result.Status {
	case scanner.StatusClean:
		transfer.ScanStatus = models.ScanClean
	case scanner.StatusInfected:
		transfer.ScanStatus = models.ScanInfected
		if len(result.Threats) > 0 && summary == "" {
			joined := strings.Join(result.Threats, ", ")
			transfer.ScanSummary = &joined
		}
	case scanner.StatusSegmented:
		transfer.ScanStatus = models.ScanSegmented
	case scanner.StatusPartial:
		transfer.ScanStatus = models.ScanPartial
	case scanner.StatusSkipped:
		transfer.ScanStatus = models.ScanSkipped
	default:
		transfer.ScanStatus = models.ScanFailed
	}
}

func ParseSourceMetadata(sourceType, rawSource, fallbackName string) (name string, infoHash *string) {
	switch sourceType {
	case models.SourceMagnet:
		u, err := url.Parse(rawSource)
		if err == nil {
			q := u.Query()
			if dn := strings.TrimSpace(q.Get("dn")); dn != "" {
				name = dn
			}
			for _, xt := range q["xt"] {
				lower := strings.ToLower(xt)
				if strings.HasPrefix(lower, "urn:btih:") {
					h := strings.TrimPrefix(lower, "urn:btih:")
					if h != "" {
						infoHash = &h
						if name == "" {
							short := h
							if len(short) > 12 {
								short = short[:12]
							}
							name = "Magnet " + strings.ToUpper(short)
						}
					}
				}
			}
		}
		if name == "" {
			name = "Magnet Transfer"
		}
		return name, infoHash

	case models.SourceURL:
		u, err := url.Parse(rawSource)
		if err == nil {
			base := path.Base(u.Path)
			if decoded, decErr := url.PathUnescape(base); decErr == nil && decoded != "" && decoded != "." && decoded != "/" {
				return vault.SanitizeName(decoded), nil
			}
			if u.Host != "" {
				return u.Host, nil
			}
		}
		return "Direct Download", nil

	default:
		if fallbackName != "" {
			return strings.TrimSuffix(filepath.Base(fallbackName), ".torrent"), nil
		}
		return "File Transfer", nil
	}
}

func markFailed(ctx context.Context, transfer *models.Transfer, err error) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	msg := err.Error()
	if transfer.ScanStatus == models.ScanScanning {
		transfer.ScanStatus = models.ScanFailed
	}
	transfer.Status = models.TransferFailed
	transfer.DownloadSpeed = 0
	transfer.Peers = 0
	transfer.ErrorMessage = &msg

	if err := model.Save(saveCtx, transfer); err != nil {
		return err
	}
	DispatchTransferWebhook(saveCtx, transfer)
	return nil
}

func markCancelled(ctx context.Context, transfer *models.Transfer) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()

	if transfer.ScanStatus == models.ScanScanning {
		transfer.ScanStatus = models.ScanPending
	}
	transfer.Status = models.TransferCancelled
	transfer.DownloadSpeed = 0
	transfer.Peers = 0

	return model.Save(saveCtx, transfer)
}

func ensureSpaceForTransfer(ctx context.Context, svc *services.Services, transfer *models.Transfer) error {
	if err := svc.Vault.CheckFreeSpace(svc.MinFreeBytes); !errors.Is(err, vault.ErrLowDiskSpace) {
		return err
	}
	if transfer.RSSFeedID != nil {
		feed, err := model.Find[models.RSSFeed](ctx, *transfer.RSSFeedID)
		if err == nil && feed.UserID == transfer.UserID && feed.PruneOldestOnLowSpace && feed.TargetDir == transfer.TargetDir {
			if err := pruneFeed(ctx, &feed); err != nil {
				return err
			}
		}
	}
	return svc.Vault.CheckFreeSpace(svc.MinFreeBytes)
}
