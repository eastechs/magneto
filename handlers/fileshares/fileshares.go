package fileshares

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/urls"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/services"
)

type CreateShare struct {
	Path  string `json:"path"`
	Hours int    `json:"hours"`
}

func (f *CreateShare) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
		rule.Field(&f.Hours, rule.Min(1), rule.Max(168)),
	)
}

type SharedQuery struct {
	Generation int64  `json:"generation"`
	Path       string `json:"path"`
}

func Store(r *web.Request) *web.Response {
	form := CreateShare{Hours: 24}
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}
	if form.Hours == 0 {
		form.Hours = 24
	}
	if form.Hours < 1 || form.Hours > 168 {
		return web.Invalid("hours", "Expiration must be between 1 and 168 hours.")
	}
	if form.Path == "" {
		return web.Invalid("path", "Choose a file to share.")
	}

	absPath, norm, err := services.From(r).Vault.Resolve(form.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusBadRequest)
	}
	info, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return web.Invalid("path", "Only individual files can be shared directly.")
	}

	// Bind new links to the resolved path even when the request used a folder alias.
	norm, err = services.From(r).Vault.Relative(absPath)
	if err != nil {
		return web.Fail(err)
	}
	generation, allowed, err := actions.ShareGeneration(r, norm)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed {
		return web.Abort(http.StatusNotFound)
	}
	lifetime := time.Duration(form.Hours) * time.Hour
	signed, err := urls.TemporarySignedURL(r, "/shared/download", lifetime, url.Values{"path": {norm}, "generation": {strconv.FormatInt(generation, 10)}})
	if err != nil {
		return web.Fail(err)
	}

	return web.JSON(map[string]any{
		"url":        signed,
		"expires_at": date.Now(r).Add(lifetime).Format(time.RFC3339),
	})
}

func Show(r *web.Request) *web.Response {
	var query SharedQuery
	if err := r.QueryInto(&query); err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	if query.Path == "" {
		return web.Abort(http.StatusBadRequest)
	}

	absPath, norm, err := services.From(r).Vault.Resolve(query.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusBadRequest)
	}

	info, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return web.Abort(http.StatusBadRequest)
	}

	generation, allowed, err := actions.ShareGeneration(r, norm)
	if err != nil {
		return web.Fail(err)
	}
	if !allowed || generation != query.Generation {
		return web.Abort(http.StatusNotFound)
	}
	return web.Download(absPath, filepath.Base(absPath)).WithHeader("Cache-Control", "private, no-store")
}
