package actions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/anacrolix/torrent/metainfo"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/downloader"
	"app/models"
	"app/rss"
	"app/services"
)

func PollRSSFeed(ctx context.Context, feed *models.RSSFeed) ([]models.Transfer, error) {
	svc := services.From(ctx)
	now := date.Now(ctx)

	items, err := svc.RSS.Fetch(ctx, feed.URL)
	feed.LastCheckedAt = &now
	if err != nil {
		msg := "Unable to fetch or parse feed."
		feed.LastError = &msg
		if _, saveErr := db.Table("rss_feeds").WhereEq("id", feed.ID).Update(ctx, db.Values{"last_checked_at": now, "last_error": msg, "updated_at": now}); saveErr != nil {
			return nil, saveErr
		}
		return nil, errors.New(msg)
	}
	feed.LastError = nil

	existing, err := model.Query[models.RSSSeenItem]().
		WhereEq("rss_feed_id", feed.ID).
		Get(ctx)
	if err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(existing))
	for _, item := range existing {
		seen[item.GUID] = struct{}{}
	}

	seedingOnly := feed.OnlyNew && !feed.Initialized
	var created []models.Transfer

	for _, item := range items {
		if _, already := seen[item.GUID]; already {
			continue
		}
		seen[item.GUID] = struct{}{}

		record := models.RSSSeenItem{
			RSSFeedID: feed.ID, GUID: item.GUID, Title: truncateString(item.Title, 250), Link: item.DownloadURL,
		}
		var transfer models.Transfer
		switch {
		case seedingOnly:
			record.Status = "seeded"
		case !rss.MatchesKeywords(item.Title, feed.IncludeKeywords, feed.ExcludeKeywords):
			record.Status = "skipped"
		default:
			transfer, err = buildTransferForRSSItem(ctx, feed, item)
			if err != nil {
				continue
			}
			record.Status = "queued"
		}

		err := db.Transaction(ctx, func(tx context.Context) error {
			if err := model.Create(tx, &record); err != nil {
				return err
			}
			if record.Status != "queued" {
				return nil
			}
			if err := model.Create(tx, &transfer); err != nil {
				return err
			}
			_, err := db.Table("rss_feeds").WhereEq("id", feed.ID).Increment(tx, "items_matched", 1)
			return err
		})
		if err != nil {
			if transfer.SourceType == models.SourceTorrent {
				_ = os.Remove(transfer.Source)
			}
			if db.IsUniqueViolation(err) {
				continue
			}
			return created, err
		}
		if record.Status == "queued" {
			created = append(created, transfer)
			feed.ItemsMatched++
		}
	}

	feed.Initialized = true
	if _, err := db.Table("rss_feeds").WhereEq("id", feed.ID).Update(ctx, db.Values{
		"initialized": true, "last_checked_at": now, "last_error": nil, "updated_at": now,
	}); err != nil {
		return created, err
	}

	return created, nil
}

func buildTransferForRSSItem(ctx context.Context, feed *models.RSSFeed, item rss.Item) (models.Transfer, error) {
	svc := services.From(ctx)
	rawURL := strings.TrimSpace(item.DownloadURL)
	feedID := feed.ID

	var (
		sourceType  string
		storedSrc   string
		displayName string
		infoHash    *string
	)

	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "magnet:?") {
		sourceType = models.SourceMagnet
		storedSrc = rawURL
		displayName, infoHash = ParseSourceMetadata(sourceType, rawURL, item.Title)
		if item.Title != "" {
			displayName = truncateString(item.Title, 180)
		}
	} else {
		parsed, err := url.Parse(rawURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return models.Transfer{}, fmt.Errorf("unsupported RSS item URL: %q", rawURL)
		}

		switch {
		case strings.HasSuffix(strings.ToLower(parsed.Path), ".torrent"):
			savedPath, tName, tHash, err := fetchRemoteTorrent(ctx, svc, rawURL)
			if err == nil {
				sourceType = models.SourceTorrent
				storedSrc = savedPath
				displayName = tName
				infoHash = tHash
			} else {
				sourceType = models.SourceURL
				storedSrc = rawURL
				displayName = item.Title
			}

		case feed.UseYtdlp || downloader.IsMediaPageURL(rawURL):
			sourceType = models.SourceMedia
			storedSrc = rawURL
			displayName = item.Title

		default:
			sourceType = models.SourceURL
			storedSrc = rawURL
			displayName, _ = ParseSourceMetadata(sourceType, rawURL, item.Title)
			if item.Title != "" {
				displayName = truncateString(item.Title, 180)
			}
		}
	}

	if strings.TrimSpace(displayName) == "" {
		displayName = "RSS Download"
	}

	mediaFormat := feed.MediaFormat
	if mediaFormat == "" {
		mediaFormat = "best"
	}

	return models.Transfer{
		UserID:                    feed.UserID,
		RSSFeedID:                 &feedID,
		Name:                      truncateString(displayName, 240),
		SourceType:                sourceType,
		Source:                    storedSrc,
		InfoHash:                  infoHash,
		Status:                    models.TransferQueued,
		AutoExtract:               feed.AutoExtract,
		DeleteArchiveAfterExtract: feed.DeleteArchiveAfterExtract,
		TargetDir:                 feed.TargetDir,
		MediaFormat:               mediaFormat,
		ScanStatus:                models.ScanPending,
	}, nil
}

func fetchRemoteTorrent(ctx context.Context, svc *services.Services, torrentURL string) (string, string, *string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, torrentURL, nil)
	if err != nil {
		return "", "", nil, err
	}
	req.Header.Set("User-Agent", "Magneto/1.0")

	resp, err := svc.RSS.HTTP.Do(req)
	if err != nil {
		return "", "", nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	reader := &io.LimitedReader{R: resp.Body, N: svc.TorrentBytes + 1}
	mi, err := metainfo.Load(reader)
	if reader.N == 0 || resp.ContentLength > svc.TorrentBytes {
		return "", "", nil, fmt.Errorf("torrent metadata exceeds %d bytes", svc.TorrentBytes)
	}
	if err != nil {
		return "", "", nil, err
	}
	info, err := mi.UnmarshalInfo()
	if err != nil {
		return "", "", nil, err
	}

	dir, err := svc.Vault.InternalDir(".magneto-torrents")
	if err != nil {
		return "", "", nil, err
	}
	dst, err := os.CreateTemp(dir, "rss-*.torrent")
	if err != nil {
		return "", "", nil, err
	}
	defer dst.Close()

	if err := mi.Write(svc.Vault.Writer(dst)); err != nil {
		_ = os.Remove(dst.Name())
		return "", "", nil, err
	}

	hash := mi.HashInfoBytes().HexString()
	return dst.Name(), info.BestName(), &hash, nil
}

func truncateString(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	runes := []rune(s)
	return string(runes[:min(maxLen, len(runes))])
}
