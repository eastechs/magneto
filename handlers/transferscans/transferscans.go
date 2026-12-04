package transferscans

import (
	"fmt"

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

	inertia.Flash(r, "toast", fmt.Sprintf("Scan finished for %q (%s).", transfer.Name, transfer.ScanStatus))

	return web.RedirectRoute("dashboard")
}
