package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apistatus"
	"app/handlers/apitokens"
	"app/handlers/fileextractions"
	"app/handlers/filemoves"
	"app/handlers/files"
	"app/handlers/fileshares"
	"app/handlers/folders"
	"app/handlers/rssfeedchecks"
	"app/handlers/rssfeeds"
	"app/handlers/rssfeedtoggles"
	"app/handlers/transfercleanups"
	"app/handlers/transferretries"
	"app/handlers/transfers"
	"app/handlers/transferscans"
	"app/handlers/trash"
)

func API(route *routing.Router, limits FileLimits) {
	route.Get("/version", version)

	route.Middleware(auth.Via(apitokens.User)).Group(func(route *routing.Router) {
		route.Get("/status", apistatus.Show)

		route.Get("/transfers", transfers.Index)
		route.Post("/transfers", transfers.Store).Limits(web.Limits{Uploads: limits.UploadBytes}).Timeout(limits.Timeout)
		route.Post("/transfers/clear-completed", transfercleanups.Store)
		route.Delete("/transfers/{transfer}", transfers.Destroy)
		route.Post("/transfers/{transfer}/retry", transferretries.Store)
		route.Post("/transfers/{transfer}/scan", transferscans.Store).Timeout(limits.Timeout)

		route.Get("/files", files.Index)
		route.Delete("/files", files.Destroy)
		route.Post("/folders", folders.Store)
		route.Post("/files/rename", filemoves.Rename)
		route.Post("/files/move", filemoves.Move)
		route.Post("/files/extract", fileextractions.Store).Timeout(limits.Timeout)
		route.Post("/files/share", fileshares.Store).Timeout(limits.Timeout)
		route.Delete("/files/share", fileshares.Destroy)

		route.Get("/rss", rssfeeds.Index)
		route.Post("/rss", rssfeeds.Store)
		route.Put("/rss/{feed}", rssfeeds.Update)
		route.Delete("/rss/{feed}", rssfeeds.Destroy)
		route.Post("/rss/{feed}/check", rssfeedchecks.Store)
		route.Post("/rss/{feed}/toggle", rssfeedtoggles.Store)

		route.Get("/trash", trash.Index)
		route.Post("/trash/{item}/restore", trash.Restore)
		route.Delete("/trash/{item}", trash.Destroy)
		route.Post("/trash/empty", trash.Empty)
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
