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
	"go.laravel.com/model"

	"app/downloader"
	"app/models"
	"app/scanner"
	"app/services"
	"app/vault"
)

func ProcessTransfer(ctx context.Context, transferID int64) error {
	rows, err := model.Query[models.Transfer]().WhereEq("id", transferID).Get(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	transfer := rows[0]

	if !transfer.IsActive() {
		return nil
	}
	if transfer.Status == models.TransferCancelling {
		return markCancelled(ctx, &transfer)
	}

	svc := services.From(ctx)
	dlCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Step 1: Download (unless it was a direct file upload already placed in the vault)...
	if transfer.SourceType != models.SourceUpload {
		if err := ensureSpaceForTransfer(ctx, svc, &transfer); err != nil {
			return markFailed(ctx, &transfer, err)
		}

		transfer.Status = models.TransferDownloading
		if transfer.SourceType == models.SourceMagnet {
			transfer.Status = models.TransferFetchingMetadata
		}
		transfer.ErrorMessage = nil
		if err := model.Save(ctx, &transfer); err != nil {
			return err
		}

		var selectedFiles []string
		if transfer.SelectedFiles != nil && *transfer.SelectedFiles != "" {
			_ = json.Unmarshal([]byte(*transfer.SelectedFiles), &selectedFiles)
		}

		// Watch for external cancellation even while blocked on metadata fetch or stalled I/O...
		watchDone := make(chan struct{})
		go func() {
			ticker := time.NewTicker(1500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-watchDone:
					return
				case <-dlCtx.Done():
					return
				case <-ticker.C:
					cur, findErr := model.Query[models.Transfer]().WhereEq("id", transfer.ID).Get(ctx)
					if findErr != nil || len(cur) == 0 || cur[0].Status == models.TransferCancelling || cur[0].Status == models.TransferCancelled {
						cancel()
						return
					}
				}
			}
		}()

		res, dlErr := svc.Downloader.Download(dlCtx, downloader.Request{
			TransferID:    transfer.ID,
			SourceType:    downloader.SourceType(transfer.SourceType),
			Source:        transfer.Source,
			TargetDir:     transfer.TargetDir,
			MediaFormat:   transfer.MediaFormat,
			SelectedFiles: selectedFiles,
		}, func(p downloader.Progress) {
			cur, findErr := model.Query[models.Transfer]().WhereEq("id", transfer.ID).Get(ctx)
			if findErr != nil || len(cur) == 0 || cur[0].Status == models.TransferCancelling || cur[0].Status == models.TransferCancelled {
				cancel()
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
			_ = model.Save(ctx, &transfer)
		})
		close(watchDone)

		if dlErr != nil {
			checkCtx, checkCancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer checkCancel()

			latest, findErr := model.Query[models.Transfer]().WhereEq("id", transfer.ID).Get(checkCtx)
			if findErr == nil && len(latest) == 0 {
				return nil
			}
			if findErr == nil && (latest[0].Status == models.TransferCancelling || latest[0].Status == models.TransferCancelled) {
				return markCancelled(checkCtx, &latest[0])
			}
			if errors.Is(dlErr, context.Canceled) {
				return markFailed(checkCtx, &transfer, errors.New("transfer was interrupted — click Retry to restart"))
			}
			return markFailed(checkCtx, &transfer, dlErr)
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
		if err := model.Save(ctx, &transfer); err != nil {
			return err
		}

	}

	// Step 2: Threat scan downloaded payload...
	transfer.Status = models.TransferScanning
	transfer.ScanStatus = models.ScanScanning
	if err := model.Save(ctx, &transfer); err != nil {
		return err
	}
	if err := ScanTransfer(ctx, &transfer); err != nil {
		return markFailed(ctx, &transfer, err)
	}
	if transfer.ScanStatus == models.ScanFailed {
		return markFailed(ctx, &transfer, fmt.Errorf("threat scan failed: %s", *transfer.ScanSummary))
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
		if err == nil && len(archivesFound) > 0 {
			if spaceErr := ensureSpaceForTransfer(ctx, svc, &transfer); spaceErr != nil {
				msg := fmt.Sprintf("Downloaded, but skipped extraction: %v", spaceErr)
				transfer.ErrorMessage = &msg
			} else {
				transfer.Status = models.TransferExtracting
				if err := model.Save(ctx, &transfer); err != nil {
					return err
				}

				type extractedPair struct {
					archiveRel   string
					extractedRel string
				}
				var extracted []extractedPair
				for _, archiveRel := range archivesFound {
					extractedRel, extractErr := svc.Vault.ExtractArchive(ctx, archiveRel)
					if extractErr != nil {
						msg := fmt.Sprintf("Downloaded, but extraction of %s failed: %v", path.Base(archiveRel), extractErr)
						transfer.ErrorMessage = &msg
						continue
					}
					extracted = append(extracted, extractedPair{archiveRel: archiveRel, extractedRel: extractedRel})
				}

				if len(extracted) > 0 {
					firstExtracted := extracted[0].extractedRel
					transfer.ExtractedPath = &firstExtracted

					// Re-scan extracted files when a real scanner is active so nested/RAR/7z payloads are inspected...
					for _, pair := range extracted {
						if err := scanPath(ctx, &transfer, pair.extractedRel); err != nil {
							return markFailed(ctx, &transfer, err)
						}
						if transfer.ScanStatus == models.ScanFailed {
							return markFailed(ctx, &transfer, fmt.Errorf("threat scan failed: %s", *transfer.ScanSummary))
						}
						if transfer.ScanStatus == models.ScanInfected {
							infectedPath := pair.extractedRel
							transfer.ExtractedPath = &infectedPath
							if err := QuarantineTransfer(ctx, &transfer); err != nil {
								return err
							}
							DispatchTransferWebhook(ctx, &transfer)
							return nil
						}
					}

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

	now := date.Now(ctx)
	transfer.Status = models.TransferCompleted
	transfer.Progress = 100
	transfer.DownloadSpeed = 0
	transfer.CompletedAt = &now

	if err := model.Save(ctx, &transfer); err != nil {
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
	if firstStatus == models.ScanSkipped && transfer.ScanStatus == models.ScanClean {
		transfer.ScanStatus, transfer.ScanSummary = firstStatus, firstSummary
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
		feeds, err := model.Query[models.RSSFeed]().WhereEq("id", *transfer.RSSFeedID).Get(ctx)
		if err == nil && len(feeds) > 0 && feeds[0].PruneOldestOnLowSpace {
			_, _ = svc.Vault.PruneOldestUntilFree(transfer.TargetDir, svc.MinFreeBytes)
		}
	}
	return svc.Vault.CheckFreeSpace(svc.MinFreeBytes)
}
