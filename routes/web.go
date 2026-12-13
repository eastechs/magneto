package routes

import (
	"net/http"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apitokens"
	"app/handlers/filebundles"
	"app/handlers/filedownloads"
	"app/handlers/fileextractions"
	"app/handlers/filemoves"
	"app/handlers/filepreviews"
	"app/handlers/files"
	"app/handlers/fileshares"
	"app/handlers/folders"
	"app/handlers/passwords"
	"app/handlers/preferences"
	"app/handlers/registrations"
	"app/handlers/rssfeedchecks"
	"app/handlers/rssfeeds"
	"app/handlers/rssfeedtoggles"
	"app/handlers/sessions"
	"app/handlers/settings"
	"app/handlers/themes"
	"app/handlers/torrentinspections"
	"app/handlers/transfercleanups"
	"app/handlers/transferretries"
	"app/handlers/transfers"
	"app/handlers/transferscans"
	"app/handlers/trash"
)

type FileLimits struct {
	UploadBytes  int64
	TorrentBytes int64
	Timeout      time.Duration
}

func Web(route *routing.Router, limits FileLimits) {
	route.Get("/", func(r *web.Request) *web.Response {
		if auth.Check(r) {
			return web.RedirectRoute("files.index")
		}
		return web.RedirectRoute("login")
	}).Name("home")

	// Public signed download endpoint (temporary expiring share links)...
	route.Middleware(middleware.ValidateSignature{}).
		Get("/shared/download", fileshares.Show).
		Name("files.shared")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
		route.Get("/register", registrations.Create).Name("register")
		route.Post("/register", registrations.Store)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")

		route.Get("/transfers", transfers.Index).Name("dashboard")
		route.Get("/transfers/summary", transfers.Summary).Name("transfers.summary")
		route.Post("/transfers", transfers.Store).
			Limits(web.Limits{Uploads: limits.UploadBytes}).Timeout(limits.Timeout).
			Name("transfers.store")
		route.Post("/transfers/clear-completed", transfercleanups.Store).Name("transfers.clear")
		route.Delete("/transfers/{transfer}", transfers.Destroy).Name("transfers.destroy")
		route.Post("/transfers/{transfer}/retry", transferretries.Store).Name("transfers.retry")
		route.Post("/transfers/{transfer}/scan", transferscans.Store).Timeout(limits.Timeout).Name("transfers.scan")

		route.Post("/torrents/inspect", torrentinspections.Store).
			Limits(web.Limits{Uploads: limits.TorrentBytes}).
			Name("torrents.inspect")

		route.Get("/files", files.Index).Name("files.index")
		route.Delete("/files", files.Destroy).Name("files.destroy")
		route.Post("/folders", folders.Store).Name("folders.store")
		route.Post("/files/rename", filemoves.Rename).Name("files.rename")
		route.Post("/files/move", filemoves.Move).Name("files.move")
		route.Get("/files/download", filedownloads.Show).Name("files.download")
		route.Get("/files/preview", filepreviews.Show).Name("files.preview")
		route.Post("/files/share", fileshares.Store).Timeout(limits.Timeout).Name("files.share")
		route.Delete("/files/share", fileshares.Destroy).Name("files.share.destroy")
		route.Get("/files/zip", filebundles.Show).Name("files.zip")
		route.Post("/files/zip", filebundles.Store).Name("files.zip.selection")
		route.Post("/files/extract", fileextractions.Store).Timeout(limits.Timeout).Name("files.extract")

		route.Get("/rss", rssfeeds.Index).Name("rss.index")
		route.Get("/rss/create", rssfeeds.Create).Name("rss.create")
		route.Post("/rss", rssfeeds.Store).Name("rss.store")
		route.Get("/rss/{feed}/edit", rssfeeds.Edit).Name("rss.edit")
		route.Put("/rss/{feed}", rssfeeds.Update).Name("rss.update")
		route.Delete("/rss/{feed}", rssfeeds.Destroy).Name("rss.destroy")
		route.Post("/rss/{feed}/check", rssfeedchecks.Store).Name("rss.check")
		route.Post("/rss/{feed}/toggle", rssfeedtoggles.Store).Name("rss.toggle")

		route.Get("/trash", trash.Index).Name("trash.index")
		route.Post("/trash/{item}/restore", trash.Restore).Name("trash.restore")
		route.Delete("/trash/{item}", trash.Destroy).Name("trash.destroy")
		route.Post("/trash/empty", trash.Empty).Name("trash.empty")

		route.Get("/settings", settings.Show).Name("settings.show")
		route.Put("/settings/profile", settings.Update).Name("settings.profile")
		route.Put("/settings/theme", themes.Update).Name("settings.theme")
		route.Put("/settings/preferences", preferences.Update).Name("settings.preferences")
		route.Post("/settings/webhook/test", preferences.TestWebhook).Name("settings.webhook.test")
		route.Put("/settings/password", passwords.Update).Name("settings.password")
		route.Post("/settings/logout-others", passwords.LogoutOthers).Name("settings.logout-others")
		route.Post("/settings/api-token", apitokens.Store).Name("settings.api-token.store")
		route.Delete("/settings/api-token", apitokens.Destroy).Name("settings.api-token.destroy")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
