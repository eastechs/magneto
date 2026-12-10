package trash

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/vault"
)

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	items, err := model.Query[models.TrashItem]().
		WhereEq("user_id", user.ID).
		Latest("deleted_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"items": items})
	}

	return inertia.Render("Trash/Index", inertia.Props{
		"items": items,
	})
}

func Restore(r *web.Request) *web.Response {
	item, err := model.FromRoute[models.TrashItem](r, "item")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageTrashItem(&item)); err != nil {
		return web.Fail(err)
	}

	restoredRel, err := services.From(r).Vault.RestoreFromTrash(item.TrashKey, item.OriginalPath)
	if err != nil {
		if errors.Is(err, vault.ErrNotFound) {
			_ = model.Delete(r, &item)
			return web.Abort(http.StatusNotFound)
		}
		return web.Fail(err)
	}

	if err := model.Delete(r, &item); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"restored": true, "path": restoredRel})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Restored %q.", restoredRel))

	return web.RedirectRoute("trash.index")
}

func Destroy(r *web.Request) *web.Response {
	item, err := model.FromRoute[models.TrashItem](r, "item")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageTrashItem(&item)); err != nil {
		return web.Fail(err)
	}

	if err := services.From(r).Vault.DeleteFromTrash(item.TrashKey); err != nil {
		return web.Fail(err)
	}
	if err := model.Delete(r, &item); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"deleted": true, "id": item.ID})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Permanently deleted %q.", item.Name))

	return web.RedirectRoute("trash.index")
}

func Empty(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	items, err := model.Query[models.TrashItem]().
		WhereEq("user_id", user.ID).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	svc := services.From(r)
	count := 0
	for i := range items {
		if err := svc.Vault.DeleteFromTrash(items[i].TrashKey); err != nil {
			return web.Fail(err)
		}
		if err := model.Delete(r, &items[i]); err != nil {
			return web.Fail(err)
		}
		count++
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"emptied": count})
	}

	if count == 0 {
		inertia.Flash(r, "toast", "Trash is already empty.")
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Permanently emptied %d item(s) from Trash.", count))
	}

	return web.RedirectRoute("trash.index")
}
