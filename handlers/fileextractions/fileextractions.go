package fileextractions

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/handlers/vaultaccess"
	"app/services"
	"app/vault"
)

type ExtractFile struct {
	Path string `json:"path"`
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

	extractedRel, err := services.From(r).Vault.ExtractArchive(r, form.Path)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrUnsupportedArchive) || errors.Is(err, vault.ErrInvalidPath) {
			return web.Invalid("path", err.Error())
		}
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"extracted_path": extractedRel})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Extracted into %q.", path.Base(extractedRel)))

	return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {extractedRel}})
}
