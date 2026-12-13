package filedownloads

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"

	"go.laravel.com/web"

	"app/handlers/filebundles"
	"app/handlers/vaultaccess"
	"app/services"
)

type DownloadQuery struct {
	Path string `json:"path"`
}

func Show(r *web.Request) *web.Response {
	var query DownloadQuery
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
	if info.IsDir() && r.URL.Query().Get("bundle") == "1" {
		return filebundles.Show(r)
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return web.Abort(http.StatusBadRequest)
	}

	return web.Download(absPath, filepath.Base(absPath))
}
