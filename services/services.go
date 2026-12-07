package services

import (
	"context"
	"net/http"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/downloader"
	"app/rss"
	"app/scanner"
	"app/vault"
)

type Services struct {
	Vault              *vault.Vault
	Downloader         downloader.Engine
	Scanner            scanner.Scanner
	RSS                *rss.Client
	WebhookHTTP        *http.Client
	AutoExtractDefault bool
	TorrentPort        int
	AllowSeeding       bool
	DownloadLimitKBps  int
	MinFreeBytes       int64
	YtdlpBin           string
}

func New(env *config.Env, app *laravel.App) Services {
	v := vault.New(env.String("MAGNETO_STORAGE_PATH", "storage/magneto"))
	torrentPort := env.Int("MAGNETO_TORRENT_PORT", 42069)
	allowSeeding := env.Bool("MAGNETO_ALLOW_SEEDING", false)
	downloadLimitKBps := env.Int("MAGNETO_DOWNLOAD_LIMIT_KBPS", 0)
	ytdlpBin := env.String("MAGNETO_YTDLP_BIN", "yt-dlp")
	minFreeMB := env.Int("MAGNETO_MIN_FREE_MB", 512)
	if minFreeMB < 0 {
		minFreeMB = 0
	}
	minFreeBytes := int64(minFreeMB) << 20

	engine := downloader.New(downloader.Config{
		Vault:             v,
		TorrentPort:       torrentPort,
		AllowSeeding:      allowSeeding,
		DownloadLimitKBps: downloadLimitKBps,
		YtdlpBin:          ytdlpBin,
	})

	return Services{
		Vault:      v,
		Downloader: engine,
		Scanner: scanner.New(scanner.Config{
			Driver:           env.String("MAGNETO_SCANNER_DRIVER", "noop"),
			ClamAVAddress:    env.String("MAGNETO_CLAMAV_ADDRESS", "unix:///run/clamav/clamd.ctl"),
			VirusTotalAPIKey: env.String("MAGNETO_VIRUSTOTAL_API_KEY", ""),
		}),
		RSS:                rss.NewClient(),
		WebhookHTTP:        &http.Client{Timeout: 10 * time.Second},
		AutoExtractDefault: env.Bool("MAGNETO_AUTO_EXTRACT_DEFAULT", true),
		TorrentPort:        torrentPort,
		AllowSeeding:       allowSeeding,
		DownloadLimitKBps:  downloadLimitKBps,
		MinFreeBytes:       minFreeBytes,
		YtdlpBin:           ytdlpBin,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
