package vaultaccess

import (
	"net/http"
	"path"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
)

// While an atomic move is pending, protect its source and operations that
// would recursively expose or relocate it. Unrelated files remain available.
func CheckPending(r *web.Request, paths ...string) *web.Response {
	rows, err := model.Query[models.QuarantineEntry]().WhereEq("state", "pending").Get(db.Writer(r))
	if err != nil {
		return web.Fail(err)
	}
	if len(rows) == 0 {
		return nil
	}
	v := services.From(r).Vault
	for _, p := range paths {
		abs, norm, err := v.Resolve(p)
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		canonical, err := v.Relative(abs)
		if err != nil {
			return web.Abort(http.StatusBadRequest)
		}
		ancestors, err := v.ShareAncestors(norm)
		if err != nil {
			return web.Fail(err)
		}
		for _, row := range rows {
			if norm == "" {
				return web.Abort(http.StatusNotFound)
			}
			for _, name := range ancestors {
				same, err := v.SameSharePath(name, row.OriginalPath)
				if err != nil {
					return web.Fail(err)
				}
				if same {
					return web.Abort(http.StatusNotFound)
				}
			}
			for parent := path.Dir(row.OriginalPath); parent != "." && parent != "/"; parent = path.Dir(parent) {
				same, err := v.SameSharePath(parent, canonical)
				if err != nil {
					return web.Fail(err)
				}
				if same {
					return web.Abort(http.StatusNotFound)
				}
			}
		}
	}
	return nil
}
