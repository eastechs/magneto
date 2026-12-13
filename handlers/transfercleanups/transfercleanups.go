package transfercleanups

import (
	"fmt"
	"os"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/services"
)

func Store(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	transfers, err := model.Query[models.Transfer]().
		WhereEq("user_id", user.ID).
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	removed := 0
	for i := range transfers {
		t := &transfers[i]
		if t.IsActive() || t.Status == models.TransferQuarantined {
			continue
		}
		ok, err := clearFinished(r, t)
		if err != nil {
			return web.Fail(err)
		}
		if !ok {
			continue
		}
		removed++
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"cleared": removed})
	}

	if removed == 0 {
		inertia.Flash(r, "toast", "No finished transfers to clear.")
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Cleared %d finished transfer(s).", removed))
	}

	return web.RedirectRoute("dashboard")
}

func clearFinished(r *web.Request, t *models.Transfer) (bool, error) {
	unlock, err := actions.LockTransfer(r, t)
	if err != nil {
		return false, err
	}
	defer unlock()
	if t.IsActive() || t.Status == models.TransferQuarantined {
		return false, nil
	}
	if err := services.From(r).Vault.ForgetTransfer(t.ID); err != nil {
		return false, err
	}
	if err := model.Delete(r, t); err != nil {
		return false, err
	}
	if t.SourceType == models.SourceTorrent && strings.Contains(t.Source, ".magneto-torrents") {
		_ = os.Remove(t.Source)
	}
	return true, nil
}
