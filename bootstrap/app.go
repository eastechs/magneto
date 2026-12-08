package bootstrap

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/commands"
	"app/database/migrations"
	"app/database/schema"
	"app/database/seeders"
	"app/jobs"
	"app/listeners"
	"app/models"
	"app/resources"
	"app/routes"
	"app/services"
	"app/vault"
)

func Options() laravel.Options {
	return laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			if _, ok := env.Lookup("SERVER_PORT"); !ok && !cfg.App.Cloud {
				cfg.Server.Port = 42080
			}
		},
		Routes: laravel.Routes{
			Web:      routes.Web,
			API:      routes.API,
			Channels: routes.Channels,
			Health:   "/up",
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// Trust loopback and private-network reverse proxies (Herd, Docker, local Caddy/Nginx)...
			m.Proxies = []string{
				"127.0.0.1",
				"::1",
				"10.0.0.0/8",
				"172.16.0.0/12",
				"192.168.0.0/16",
			}

			m.Web.Append(auth.Session[models.User]{})

			m.Web.Append(inertia.Middleware{
				Share:          share,
				ErrorPage:      "Error",
				EncryptHistory: true,
			})
		},
		Views: resources.Views,

		Drivers:    []db.Driver{postgres.Driver, sqlite.Driver},
		Migrations: migrations.All,
		Schema:     schema.Dumps,
		Seeders:    seeders.All,

		Commands:  commands.All,
		Schedule:  commands.Schedule,
		Listeners: listeners.All,
		Jobs:      jobs.All,

		Services: laravel.BuildServices(services.New),
	}
}

func share(r *web.Request) (inertia.Props, error) {
	user := models.CurrentUser(r)
	svc := services.From(r)

	props := inertia.Props{
		"name":      config.From(r).App.Name,
		"auth.user": user,
		"status":    r.Session().Get("status"),
		"csrfToken": r.Session().Token(),
	}

	if user != nil {
		props["scannerEngine"] = svc.Scanner.Name()
		props["autoExtractDefault"] = svc.AutoExtractDefault
		props["storage"] = inertia.Lazy(func(context.Context) (vault.DiskStats, error) {
			return svc.Vault.Stats()
		})
		props["vaultFolders"] = inertia.Lazy(func(context.Context) ([]string, error) {
			return svc.Vault.ListFolders()
		})
		props["activeTransfersCount"] = inertia.Lazy(func(ctx context.Context) (int, error) {
			all, err := model.Query[models.Transfer]().WhereEq("user_id", user.ID).Get(ctx)
			if err != nil {
				return 0, err
			}
			active := 0
			for _, t := range all {
				if t.IsActive() {
					active++
				}
			}
			return active, nil
		})
		props["trashCount"] = inertia.Lazy(func(ctx context.Context) (int, error) {
			return model.Query[models.TrashItem]().WhereEq("user_id", user.ID).Count(ctx)
		})
	}

	return props, nil
}
