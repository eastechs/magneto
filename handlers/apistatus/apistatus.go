package apistatus

import (
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/downloader"
	"app/models"
	"app/services"
)

func Show(r *web.Request) *web.Response {
	svc := services.From(r)
	user := models.CurrentUser(r)

	storage, err := svc.Vault.Stats()
	if err != nil {
		return web.Fail(err)
	}

	transfers, err := model.Query[models.Transfer]().WhereEq("user_id", user.ID).Get(r)
	if err != nil {
		return web.Fail(err)
	}
	activeCount := 0
	for i := range transfers {
		if transfers[i].IsActive() {
			activeCount++
		}
	}

	feedCount, err := model.Query[models.RSSFeed]().WhereEq("user_id", user.ID).Count(r)
	if err != nil {
		return web.Fail(err)
	}

	ytdlp := downloader.ProbeYtdlp(svc.YtdlpBin)

	return web.JSON(map[string]any{
		"status":               "ok",
		"user":                 map[string]any{"name": user.Name, "email": user.Email, "theme": user.Theme},
		"storage":              storage,
		"scanner_engine":       svc.Scanner.Name(),
		"ytdlp":                ytdlp,
		"active_transfers":     activeCount,
		"total_transfers":      len(transfers),
		"rss_feeds_count":      feedCount,
		"allow_seeding":        svc.AllowSeeding,
		"download_limit_kbps":  svc.DownloadLimitKBps,
		"auto_extract_default": svc.AutoExtractDefault,
	})
}
