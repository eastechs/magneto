package transferscans

import (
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

	prevStatus := transfer.Status
	if err := actions.ScanTransfer(r, &transfer); err != nil {
		return web.Fail(err)
	}

	if transfer.ScanStatus == models.ScanInfected {
		transfer.Status = models.TransferQuarantined
	} else if prevStatus == models.TransferCompleted || prevStatus == models.TransferQuarantined {
		transfer.Status = models.TransferCompleted
	}
	if err := model.Save(r, &transfer); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfer": transfer})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Scan finished for %q (%s).", transfer.Name, transfer.ScanStatus))

	return web.RedirectRoute("dashboard")
}
