package filebundles

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/services"
	"app/vault"
)

type BundleQuery struct {
	Path  string   `json:"path"`
	Paths []string `json:"paths"`
}

type BundleSelection struct {
	Paths []string `json:"paths"`
}

func (f *BundleSelection) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Paths, rule.Required),
	)
}

func Show(r *web.Request) *web.Response {
	var query BundleQuery
	_ = r.QueryInto(&query)

	requested := query.Paths
	if len(requested) == 0 {
		requested = []string{query.Path}
	}

	return streamBundle(r, requested)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[BundleSelection]()
	if err != nil {
		return web.Fail(err)
	}

	return streamBundle(r, form.Paths)
}

func streamBundle(r *web.Request, requested []string) *web.Response {
	svc := services.From(r)
	cleanPaths := make([]string, 0, len(requested))
	for _, p := range requested {
		absPath, norm, err := svc.Vault.Resolve(p)
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		if _, err := os.Stat(absPath); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return web.Abort(http.StatusNotFound)
			}
			return web.Fail(err)
		}
		cleanPaths = append(cleanPaths, norm)
	}

	zipName := "magneto-bundle.zip"
	if len(cleanPaths) == 1 {
		if cleanPaths[0] == "" {
			zipName = "magneto-files.zip"
		} else {
			zipName = vault.SanitizeName(path.Base(cleanPaths[0])) + ".zip"
		}
	}

	return web.StreamDownload(zipName, func(w io.Writer) error {
		return svc.Vault.StreamZip(r, cleanPaths, w)
	})
}
