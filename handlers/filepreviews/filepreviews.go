package filepreviews

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"go.laravel.com/web"

	"app/handlers/vaultaccess"
	"app/services"
)

type PreviewQuery struct {
	Path string `json:"path"`
}

func Show(r *web.Request) *web.Response {
	var query PreviewQuery
	if err := r.QueryInto(&query); err != nil {
		return web.Fail(err)
	}
	if query.Path == "" {
		return web.Abort(http.StatusBadRequest)
	}

	absPath, norm, err := services.From(r).Vault.Resolve(query.Path)
	if err != nil || norm == "" {
		return web.Abort(http.StatusBadRequest)
	}

	if denied := vaultaccess.CheckPending(r, norm); denied != nil {
		return denied
	}

	info, err := os.Lstat(absPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}
	if !info.Mode().IsRegular() {
		return web.Abort(http.StatusBadRequest)
	}

	response := web.File(absPath).WithHeader("X-Content-Type-Options", "nosniff")
	ext := strings.ToLower(filepath.Ext(absPath))
	switch ext {
	case ".mp4", ".webm", ".mov", ".m4v", ".ogv", ".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac",
		".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".pdf":
		contentType := mime.TypeByExtension(ext)
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		return response.WithHeader("Content-Type", contentType)
	case ".svg":
		return response.WithHeader("Content-Type", "image/svg+xml").
			WithHeader("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
	default:
		return response.WithHeader("Content-Type", "text/plain; charset=utf-8")
	}
}
