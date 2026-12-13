package actions

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"

	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/vault"
)

func feedFileVersion(ctx context.Context, t *models.Transfer) (string, error) {
	if t.RSSFeedID == nil || t.DestinationPath == nil {
		return "", nil
	}
	abs, _, err := services.From(ctx).Vault.Resolve(*t.DestinationPath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}
	return vault.FileVersion(abs)
}

func rememberFeedFile(ctx context.Context, t *models.Transfer, version string) error {
	if version == "" {
		return nil
	}
	current, err := feedFileVersion(ctx, t)
	if err != nil || current != version {
		return nil
	}
	norm := vault.NormalizeRel(*t.DestinationPath)
	return db.Table("feed_files").UpdateOrInsert(ctx, db.Values{"transfer_id": t.ID}, db.Values{"feed_id": *t.RSSFeedID, "version": version, "path": norm})
}

func pruneFeed(ctx context.Context, feed *models.RSSFeed) error {
	svc := services.From(ctx)
	type candidate struct {
		TransferID int64
		Path       string
		Version    string
	}
	files, err := db.Table("feed_files").WhereEq("feed_id", feed.ID).OrderBy("transfer_id").Get[candidate](db.Writer(ctx))
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := svc.Vault.CheckFreeSpace(svc.MinFreeBytes); !errors.Is(err, vault.ErrLowDiskSpace) {
			return err
		}
		if path.Dir(f.Path) != path.Clean(feed.TargetDir) {
			continue
		}
		abs, _, err := svc.Vault.Resolve(f.Path)
		if err != nil {
			continue
		}
		version, err := vault.FileVersion(abs)
		if err != nil || version != f.Version {
			continue
		}
		if err := os.Remove(abs); err != nil {
			return err
		}
		slog.Info("pruned feed file", "transfer_id", f.TransferID, "feed_id", feed.ID)
		if _, err := db.Table("feed_files").WhereEq("transfer_id", f.TransferID).Delete(ctx); err != nil {
			return err
		}
	}
	return nil
}
