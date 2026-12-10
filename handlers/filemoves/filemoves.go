package filemoves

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

type RenameInput struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

func (f *RenameInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
		rule.Field(&f.Name, rule.Required, rule.Max(180)),
	)
}

type MoveInput struct {
	Paths       []string `json:"paths"`
	Destination string   `json:"destination"`
}

func (f *MoveInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Paths, rule.Required),
	)
}

func Rename(r *web.Request) *web.Response {
	form, err := r.Validate[RenameInput]()
	if err != nil {
		return web.Fail(err)
	}

	if denied := vaultaccess.CheckPending(r, form.Path); denied != nil {
		return denied
	}

	newRel, err := services.From(r).Vault.Rename(form.Path, form.Name)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrAlreadyExists) {
			return web.Invalid("name", "An item with that name already exists here.")
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Invalid("name", "Invalid file or folder name.")
		}
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"path": newRel, "name": path.Base(newRel)})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Renamed to %q.", path.Base(newRel)))

	parent := path.Dir(newRel)
	if parent != "." && parent != "" {
		return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {parent}})
	}

	return web.RedirectRoute("files.index")
}

func Move(r *web.Request) *web.Response {
	form, err := r.Validate[MoveInput]()
	if err != nil {
		return web.Fail(err)
	}

	if denied := vaultaccess.CheckPending(r, form.Paths...); denied != nil {
		return denied
	}

	dest := vault.NormalizeRel(form.Destination)
	if err := services.From(r).Vault.Move(form.Paths, dest); err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrAlreadyExists) {
			return web.Invalid("destination", "An item with the same name already exists in the destination folder.")
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Invalid("destination", "Cannot move a folder into itself or outside Magneto storage.")
		}
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"moved": len(form.Paths), "destination": dest})
	}

	if len(form.Paths) == 1 {
		inertia.Flash(r, "toast", fmt.Sprintf("Moved %q.", path.Base(vault.NormalizeRel(form.Paths[0]))))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Moved %d items.", len(form.Paths)))
	}

	if dest != "" {
		return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {dest}})
	}

	return web.RedirectRoute("files.index")
}
