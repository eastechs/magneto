package transferscans

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
	"app/models"
	"app/services"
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
	large := transfer.TotalBytes > services.From(r).ScanWindowBytes || transfer.ExtractedPath != nil
	held := transfer.Status == models.TransferQuarantined
	if (large && (held || transfer.Status == models.TransferCompleted)) || (held && transfer.ScanStatus == models.ScanSegmented) {
		return enqueue(r, &transfer)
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

	verdict := transfer.ScanStatus
	if verdict == models.ScanClean || verdict == models.ScanSegmented {
		verdict = "No threats detected"
	}
	inertia.Flash(r, "toast", fmt.Sprintf("Scan finished for %q (%s).", transfer.Name, verdict))

	return web.RedirectRoute("dashboard")
}

func enqueue(r *web.Request, transfer *models.Transfer) *web.Response {
	unlock, err := actions.LockTransfer(r, transfer)
	if err != nil {
		return web.Fail(err)
	}
	defer unlock()
	if (transfer.Status != models.TransferCompleted && transfer.Status != models.TransferQuarantined) || transfer.IsRescanning() {
		return web.Invalid("transfer", "Wait for this transfer to finish before scanning it.")
	}
	allow := transfer.Status == models.TransferQuarantined && transfer.ScanStatus == models.ScanSegmented && !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Query().Get("release_sections") == "1"
	if err := actions.ResetRescan(r, transfer.ID); err != nil {
		return web.Fail(err)
	}
	transfer.ScanStatus = models.ScanScanning
	transfer.ScanSummary = nil
	if err := model.Save(r, transfer); err != nil {
		return web.Fail(err)
	}
	unlock()
	job := jobs.RescanTransfer{AllowSections: allow, TransferID: transfer.ID, Policy: jobs.NewProcessTransfer(r, transfer.ID)}
	if _, err := queue.Dispatch(r, job); err != nil {
		return web.Fail(errors.Join(err, job.Failed(r, err)))
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfer": transfer}).WithStatus(http.StatusAccepted)
	}
	inertia.Flash(r, "toast", fmt.Sprintf("Queued a re-scan of %q.", transfer.Name))
	return web.RedirectRoute("dashboard")
}
