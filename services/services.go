package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/downloader"
	"app/scanner"
	"app/vault"
)

type Services struct {
	Vault              *vault.Vault
	Downloader         downloader.Engine
	Scanner            scanner.Scanner
	AutoExtractDefault bool
}

func New(env *config.Env, app *laravel.App) Services {
	v := vault.New(env.String("MAGNETO_STORAGE_PATH", "storage/magneto"))
	engine := downloader.New(downloader.Config{
		Vault:        v,
		TorrentPort:  env.Int("MAGNETO_TORRENT_PORT", 42069),
		AllowSeeding: env.Bool("MAGNETO_ALLOW_SEEDING", false),
	})

	return Services{
		Vault:      v,
		Downloader: engine,
		Scanner: scanner.New(scanner.Config{
			Driver:        env.String("MAGNETO_SCANNER_DRIVER", "noop"),
			ClamAVAddress: env.String("MAGNETO_CLAMAV_ADDRESS", "unix:///run/clamav/clamd.ctl"),
		}),
		AutoExtractDefault: env.Bool("MAGNETO_AUTO_EXTRACT_DEFAULT", true),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
