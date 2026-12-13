package services

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/downloader"
	"app/outbound"
	"app/rss"
	"app/scanner"
	"app/vault"
)

type Services struct {
	TransferTimeout     time.Duration
	TransferTries       int
	WebhookIncludeNames bool
	AllowUnscanned      bool
	Vault               *vault.Vault
	Downloader          downloader.Engine
	Scanner             scanner.Scanner
	RSS                 *rss.Client
	WebhookHTTP         *http.Client
	AutoExtractDefault  bool
	TorrentPort         int
	AllowSeeding        bool
	DownloadLimitKBps   int
	MinFreeBytes        int64
	ScanWindowBytes     int64
	TorrentBytes        int64
	YtdlpBin            string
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

	v.MinFreeBytes = minFreeBytes
	v.MaxExtractBytes = env.Value("MAGNETO_MAX_EXTRACT_GB", int64(vault.DefaultMaxExtractGB), positiveLimit) << 30
	v.MaxExtractFiles = int(env.Value("MAGNETO_MAX_EXTRACT_FILES", int64(vault.DefaultMaxExtractFiles), positiveLimit))
	engine := downloader.New(downloader.Config{
		IdleTimeout:       env.Value("MAGNETO_DOWNLOAD_IDLE_TIMEOUT", 10*time.Minute, positiveDuration),
		Concurrency:       env.Int("MAGNETO_WORKER_CONCURRENCY", 3),
		MaxTorrentBytes:   TorrentBytes(env),
		Vault:             v,
		TorrentPort:       torrentPort,
		AllowSeeding:      allowSeeding,
		DownloadLimitKBps: downloadLimitKBps,
		YtdlpBin:          ytdlpBin,
	})

	streamMB := env.Value("MAGNETO_CLAMAV_MAX_STREAM_MB", scanner.DefaultClamAVMaxStreamMB, parseClamAVLimit)
	webhook := outbound.Client(10 * time.Second)
	webhook.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return Services{
		TorrentBytes:        TorrentBytes(env),
		TransferTimeout:     env.Value("MAGNETO_TRANSFER_TIMEOUT", 168*time.Hour, positiveDuration),
		TransferTries:       int(env.Value("MAGNETO_TRANSFER_TRIES", int64(3), positiveLimit)),
		WebhookIncludeNames: env.Bool("MAGNETO_WEBHOOK_INCLUDE_NAMES", false),
		AllowUnscanned:      env.Bool("MAGNETO_ALLOW_UNSCANNED", false),
		Vault:               v,
		Downloader:          engine,
		Scanner: scanner.New(scanner.Config{
			Driver:            env.String("MAGNETO_SCANNER_DRIVER", "noop"),
			ClamAVAddress:     env.String("MAGNETO_CLAMAV_ADDRESS", "unix:///run/clamav/clamd.ctl"),
			ClamAVMaxStreamMB: streamMB,
			ClamAVTimeout:     env.Value("MAGNETO_CLAMAV_TIMEOUT", 5*time.Minute, positiveDuration),
			VirusTotalAPIKey:  env.String("MAGNETO_VIRUSTOTAL_API_KEY", ""),
		}),
		RSS:                rss.NewClient(),
		WebhookHTTP:        webhook,
		AutoExtractDefault: env.Bool("MAGNETO_AUTO_EXTRACT_DEFAULT", true),
		TorrentPort:        torrentPort,
		AllowSeeding:       allowSeeding,
		DownloadLimitKBps:  downloadLimitKBps,
		MinFreeBytes:       minFreeBytes,
		ScanWindowBytes:    int64(streamMB) << 20,
		YtdlpBin:           ytdlpBin,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}

func FileTimeout(env *config.Env) time.Duration {
	return env.Value("MAGNETO_FILE_TIMEOUT", time.Hour, positiveDuration)
}
func positiveDuration(raw string) (time.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, errors.New("must be a positive duration such as 1h")
	}
	return d, nil
}

func TorrentBytes(env *config.Env) int64 {
	return env.Value("MAGNETO_TORRENT_METADATA_MB", int64(32), positiveLimit) << 20
}

func UploadBytes(env *config.Env) int64 {
	return env.Value("MAGNETO_MAX_UPLOAD_MB", int64(512), positiveLimit) << 20
}

func positiveLimit(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil || n < 1 {
		return 0, errors.New("must be a positive 32-bit integer")
	}
	return n, nil
}

func parseClamAVLimit(raw string) (int, error) {
	mb, err := strconv.Atoi(raw)
	if err != nil || mb < 1 || mb > 2047 {
		return 0, errors.New("must be a whole number of MiB from 1 to 2047")
	}
	return mb, nil
}
