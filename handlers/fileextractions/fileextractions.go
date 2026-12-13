package fileextractions

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/handlers/vaultaccess"
	"app/services"
	"app/vault"
)

type ExtractFile struct {
	Operation      string `json:"operation"`
	Background     bool   `json:"background"`
	Review         bool   `json:"review"`
	ApproveVersion string `json:"approve_version"`
	Path           string `json:"path"`
}

func (f *ExtractFile) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[ExtractFile]()
	if err != nil {
		return web.Fail(err)
	}

	if denied := vaultaccess.CheckPending(r, form.Path); denied != nil {
		return denied
	}

	v := services.From(r).Vault
	abs, _, err := v.Resolve(form.Path)
	if err != nil || !vault.IsArchive(form.Path) {
		return web.Invalid("path", "Choose an archive in the vault.")
	}
	version, err := vault.FileVersion(abs)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	review := form.Review && r.URL.Path == "/files/extract"
	approved := review && form.ApproveVersion == version
	if review && form.ApproveVersion != "" && !approved {
		return web.Invalid("path", "File changed. Review it again.")
	}
	info, err := os.Stat(abs)
	if err != nil {
		return web.Abort(http.StatusNotFound)
	}
	if form.Background || form.Operation != "" || info.Size() > services.From(r).ScanWindowBytes {
		return vaultaccess.Operation(r, form.Path, version, form.Operation, true, review, approved)
	}
	if err := actions.CheckContent(r, abs, approved); err != nil {
		if review && errors.Is(err, actions.ErrSegmented) {
			return web.JSON(map[string]string{"review_version": version}).WithStatus(http.StatusConflict).WithHeader("Cache-Control", "no-store")
		}
		return web.Invalid("path", err.Error())
	}
	extractedRel, err := v.ExtractChecked(r, form.Path, func(staged string) error {
		if current, err := vault.FileVersion(abs); err != nil || current != version {
			return actions.ErrUnverified
		}
		return actions.CheckContent(r, staged, approved)
	})
	if err != nil {
		if review && errors.Is(err, actions.ErrSegmented) {
			return web.JSON(map[string]string{"review_version": version}).WithStatus(http.StatusConflict).WithHeader("Cache-Control", "no-store")
		}
		if errors.Is(err, actions.ErrSegmented) || errors.Is(err, actions.ErrUnverified) || errors.Is(err, vault.ErrLowDiskSpace) || errors.Is(err, vault.ErrArchiveLimit) {
			return web.Invalid("path", err.Error())
		}
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrUnsupportedArchive) || errors.Is(err, vault.ErrInvalidPath) {
			return web.Invalid("path", err.Error())
		}
		return web.Fail(err)
	}

	if review || strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"extracted_path": extractedRel})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Extracted into %q.", path.Base(extractedRel)))

	return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {extractedRel}})
}
