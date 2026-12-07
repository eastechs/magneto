package folders

import (
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/services"
	"app/vault"
)

type CreateFolder struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

func (f *CreateFolder) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(120)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[CreateFolder]()
	if err != nil {
		return web.Fail(err)
	}

	parent := vault.NormalizeRel(form.Parent)
	if strings.HasPrefix(parent, "..") {
		return web.Invalid("parent", "Invalid parent directory.")
	}

	name := vault.SanitizeName(form.Name)
	rel := name
	if parent != "" {
		rel = parent + "/" + name
	}

	if _, err := services.From(r).Vault.MakeDir(rel); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.Created(map[string]any{"path": rel, "name": name})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Created folder %q.", name))

	if parent != "" {
		return web.RedirectRoute("files.index").WithQuery(url.Values{"path": {parent}})
	}

	return web.RedirectRoute("files.index")
}
