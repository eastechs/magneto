package tests

import (
	"path/filepath"
	"testing"

	"go.laravel.com/laraveltest"

	"app/bootstrap"
)

func New(t testing.TB, with ...laraveltest.Option) *laraveltest.Client {
	tmpDir := t.TempDir()

	with = append([]laraveltest.Option{
		laraveltest.Env(map[string]string{
			"APP_ENV":                      "testing",
			"APP_DEBUG":                    "true",
			"BCRYPT_ROUNDS":                "4",
			"BROADCAST_CONNECTION":         "discard",
			"CACHE_STORE":                  "memory",
			"DATABASE_URL":                 "sqlite:" + filepath.Join(tmpDir, "test.sqlite"),
			"FEATURE_STORE":                "memory",
			"INERTIA_SSR":                  "false",
			"MAGNETO_STORAGE_PATH":         filepath.Join(tmpDir, "vault"),
			"MAGNETO_ALLOW_UNSCANNED":      "true",
			"MAGNETO_SCANNER_DRIVER":       "noop",
			"MAGNETO_AUTO_EXTRACT_DEFAULT": "true",
			"MAIL_MAILER":                  "log",
			"OTEL_SDK_DISABLED":            "true",
			"QUEUE_CONNECTION":             "sync",
			"SEARCH_ENGINE":                "database",
			"SESSION_DRIVER":               "memory",
			"SMS_SENDER":                   "log",
			"WORKFLOW_STORE":               "memory",
		}),
		laraveltest.RefreshDatabase,
	}, with...)

	return laraveltest.New(t, bootstrap.Options(), with...)
}
