package files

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

	"app/services"
	"app/vault"
)

type BrowseQuery struct {
	Path string `json:"path"`
}

type DeleteFile struct {
	Path string `json:"path"`
}

func (f *DeleteFile) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Path, rule.Required),
	)
}

type Breadcrumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func Index(r *web.Request) *web.Response {
	var query BrowseQuery
	_ = r.QueryInto(&query)

	norm := vault.NormalizeRel(query.Path)
	if strings.HasPrefix(norm, "..") {
		return web.Abort(http.StatusBadRequest)
	}

	svc := services.From(r)
	absTarget, _, err := svc.Vault.Resolve(norm)
	if err != nil {
		return web.Abort(http.StatusBadRequest)
	}
	if info, statErr := os.Stat(absTarget); statErr == nil && !info.IsDir() {
		parent := parentPath(norm)
		if parent != "" {
			return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {parent}})
		}
		return web.RedirectRoute("files.index")
	}

	entries, err := svc.Vault.List(norm)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		if errors.Is(err, vault.ErrInvalidPath) {
			return web.Abort(http.StatusBadRequest)
		}
		return web.Fail(err)
	}

	diskStats, _ := svc.Vault.Stats()

	return inertia.Render("Files/Index", inertia.Props{
		"currentPath":   norm,
		"parentPath":    parentPath(norm),
		"breadcrumbs":   buildBreadcrumbs(norm),
		"entries":       entries,
		"storage":       diskStats,
		"scannerEngine": svc.Scanner.Name(),
	})
}

func Destroy(r *web.Request) *web.Response {
	var query BrowseQuery
	_ = r.QueryInto(&query)

	rawPath := query.Path
	if rawPath == "" {
		form, err := r.Validate[DeleteFile]()
		if err != nil {
			return web.Fail(err)
		}
		rawPath = form.Path
	}

	norm := vault.NormalizeRel(rawPath)
	if norm == "" || strings.HasPrefix(norm, "..") {
		return web.Invalid("path", "Cannot delete the storage root.")
	}

	svc := services.From(r)
	if err := svc.Vault.Delete(norm); err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Deleted %q.", path.Base(norm)))

	parent := parentPath(norm)
	if parent != "" {
		return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {parent}})
	}

	return web.RedirectRoute("files.index")
}

func buildBreadcrumbs(norm string) []Breadcrumb {
	crumbs := []Breadcrumb{{Name: "Files", Path: ""}}
	if norm == "" {
		return crumbs
	}

	parts := strings.Split(norm, "/")
	acc := ""
	for _, part := range parts {
		if acc == "" {
			acc = part
		} else {
			acc += "/" + part
		}
		crumbs = append(crumbs, Breadcrumb{Name: part, Path: acc})
	}

	return crumbs
}

func parentPath(norm string) string {
	if norm == "" {
		return ""
	}
	dir := path.Dir(norm)
	if dir == "." {
		return ""
	}

	return dir
}
