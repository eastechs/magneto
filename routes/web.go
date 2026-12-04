package routes

import (
	"net/http"

	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/filebundles"
	"app/handlers/filedownloads"
	"app/handlers/fileextractions"
	"app/handlers/files"
	"app/handlers/folders"
	"app/handlers/registrations"
	"app/handlers/sessions"
	"app/handlers/transferretries"
	"app/handlers/transfers"
	"app/handlers/transferscans"
)

func Web(route *routing.Router, cfg *config.Config) {
	route.Get("/", func(r *web.Request) *web.Response {
		if auth.Check(r) {
			return web.RedirectRoute("dashboard")
		}
		return web.RedirectRoute("login")
	}).Name("home")

	route.Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", sessions.Create).Name("login")
		route.Post("/login", sessions.Store)
		route.Get("/register", registrations.Create).Name("register")
		route.Post("/register", registrations.Store)
	})

	route.Middleware(auth.Authenticate{}).Group(func(route *routing.Router) {
		route.Post("/logout", sessions.Destroy).Name("logout")

		route.Get("/transfers", transfers.Index).Name("dashboard")
		route.Post("/transfers", transfers.Store).
			Limits(web.Limits{Uploads: 512 << 20}).
			Name("transfers.store")
		route.Delete("/transfers/{transfer}", transfers.Destroy).Name("transfers.destroy")
		route.Post("/transfers/{transfer}/retry", transferretries.Store).Name("transfers.retry")
		route.Post("/transfers/{transfer}/scan", transferscans.Store).Name("transfers.scan")

		route.Get("/files", files.Index).Name("files.index")
		route.Delete("/files", files.Destroy).Name("files.destroy")
		route.Post("/folders", folders.Store).Name("folders.store")
		route.Get("/files/download", filedownloads.Show).Name("files.download")
		route.Get("/files/zip", filebundles.Show).Name("files.zip")
		route.Post("/files/zip", filebundles.Store).Name("files.zip.selection")
		route.Post("/files/extract", fileextractions.Store).Name("files.extract")
	})

	route.Fallback(func(*web.Request) *web.Response {
		return web.Abort(http.StatusNotFound)
	})
}
