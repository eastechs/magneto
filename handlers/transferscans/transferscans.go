package transferscans

import (
	"errors"
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	transfer, err := model.FromRoute[models.Transfer](r, "transfer")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageTransfer(&transfer)); err != nil {
		return web.Fail(err)
	}

	if transfer.DestinationPath == nil || *transfer.DestinationPath == "" {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			return web.Invalid("transfer", "No downloaded files available to scan yet.")
		}
		inertia.Flash(r, "toast", "No downloaded files available to scan yet.")
		return web.RedirectRoute("dashboard")
	}

	if transfer.IsActive() {
		return web.Invalid("transfer", "Wait for this transfer to finish before scanning it.")
	}
	if err := actions.RescanTransfer(r, &transfer); err != nil {
		if errors.Is(err, actions.ErrReleaseConflict) {
			inertia.Flash(r, "toast", err.Error())
			return web.Invalid("transfer", err.Error())
		}
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfer": transfer})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Scan finished for %q (%s).", transfer.Name, transfer.ScanStatus))

	return web.RedirectRoute("dashboard")
}
