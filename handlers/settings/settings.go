package settings

import (
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/downloader"
	"app/models"
	"app/services"
)

type UpdateProfile struct {
	Name  string `json:"name"`
	Email string `json:"email" transform:"lowercase"`
}

func (f *UpdateProfile) Rules(r *web.Request) (validation.Rules, error) {
	user := models.CurrentUser(r)
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(100)),
		rule.Field(&f.Email, rule.Required, rule.Email, model.Unique[models.User]().Ignore(user.ID)),
	), nil
}

func Show(r *web.Request) *web.Response {
	svc := services.From(r)
	stats, _ := svc.Vault.Stats()
	ytdlp := downloader.ProbeYtdlp(svc.YtdlpBin)

	user := models.CurrentUser(r)
	hasWebhookSecret := user != nil && user.WebhookSecret != nil && *user.WebhookSecret != ""

	return inertia.Render("Settings/Index", inertia.Props{
		"appUrl":           r.Root(),
		"hasWebhookSecret": hasWebhookSecret,
		"server": map[string]any{
			"storagePath":        stats.StoragePath,
			"scannerEngine":      svc.Scanner.Name(),
			"torrentPort":        svc.TorrentPort,
			"allowSeeding":       svc.AllowSeeding,
			"downloadLimitKbps":  svc.DownloadLimitKBps,
			"minFreeMb":          svc.MinFreeBytes >> 20,
			"autoExtractDefault": svc.AutoExtractDefault,
			"ytdlpAvailable":     ytdlp.Available,
			"ytdlpVersion":       ytdlp.Version,
			"ytdlpBinary":        ytdlp.Binary,
		},
	})
}

func Update(r *web.Request) *web.Response {
	form, err := r.Validate[UpdateProfile]()
	if err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)
	user.Name = form.Name
	user.Email = form.Email
	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Profile updated.")

	return web.RedirectRoute("settings.show")
}
