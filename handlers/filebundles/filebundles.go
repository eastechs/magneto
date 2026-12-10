package filebundles

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/vaultaccess"
	"app/services"
	"app/vault"
)

type BundleSelection struct {
	Paths []string `json:"paths"`
}

func (f *BundleSelection) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Paths, rule.Required),
	)
}

func Show(r *web.Request) *web.Response {
	q := r.URL.Query()
	var requested []string
	for _, key := range []string{"paths", "paths[]"} {
		for _, v := range q[key] {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				requested = append(requested, trimmed)
			}
		}
	}

	if len(requested) == 0 {
		if single := strings.TrimSpace(q.Get("path")); single != "" {
			requested = []string{single}
		} else if q.Has("path") || len(q) == 0 {
			requested = []string{""}
		} else {
			return web.Abort(http.StatusBadRequest)
		}
	}

	return streamBundle(r, requested)
}

func Store(r *web.Request) *web.Response {
	if strings.Contains(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		form, err := r.Validate[BundleSelection]()
		if err != nil {
			return web.Fail(err)
		}
		return streamBundle(r, form.Paths)
	}

	if err := r.ParseForm(); err != nil {
		return web.Abort(http.StatusBadRequest)
	}

	var requested []string
	for _, key := range []string{"paths", "paths[]"} {
		for _, v := range r.PostForm[key] {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				requested = append(requested, trimmed)
			}
		}
	}
	if len(requested) == 0 {
		return web.Invalid("paths", "Select at least one file or folder to download.")
	}

	return streamBundle(r, requested)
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

	if denied := vaultaccess.CheckPending(r, cleanPaths...); denied != nil {
		return denied
	}

	plan, err := svc.Vault.PlanZip(r, cleanPaths)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Abort(http.StatusBadRequest)
		}
		return web.Fail(err)
	}

	zipName := "magneto-bundle.zip"
	if len(cleanPaths) == 1 {
		if cleanPaths[0] == "" {
			zipName = "magneto-files.zip"
		} else {
			zipName = vault.SanitizeName(path.Base(cleanPaths[0])) + ".zip"
		}
	}

	resp := web.StreamDownload(zipName, func(w io.Writer) error {
		return svc.Vault.StreamZipPlan(r, plan, w)
	})
	if plan.TotalBytes > 0 {
		resp.Header.Set("Content-Length", strconv.FormatInt(plan.TotalBytes, 10))
	}
	return resp
}
