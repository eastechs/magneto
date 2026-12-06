package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/apitokens"
	"app/handlers/transfers"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)

	route.Middleware(auth.Via(apitokens.User)).Group(func(route *routing.Router) {
		route.Get("/transfers", transfers.Index)
		route.Post("/transfers", transfers.Store).Limits(web.Limits{Uploads: 512 << 20})
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
