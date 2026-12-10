package transferretries

import (
	"fmt"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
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
	unlock, err := actions.LockTransfer(r, &transfer)
	if err != nil {
		return web.Fail(err)
	}
	defer unlock()

	if transfer.Status == models.TransferQuarantined {
		return web.Invalid("transfer", "Re-scan quarantined files before releasing them.")
	}
	if transfer.IsActive() {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			return web.JSON(map[string]any{"transfer": transfer, "message": "Transfer is already active."})
		}
		return web.RedirectRoute("dashboard")
	}

	if transfer.SourceType != models.SourceUpload {
		transfer.DestinationPath = nil
	}
	transfer.ExtractedPath = nil
	transfer.ScanStatus = models.ScanPending
	transfer.ScanEngine = nil
	transfer.ScanSummary = nil
	transfer.Status = models.TransferQueued
	transfer.Progress = 0
	transfer.DownloadedBytes = 0
	transfer.DownloadSpeed = 0
	transfer.Peers = 0
	transfer.ErrorMessage = nil
	transfer.CompletedAt = nil
	if err := model.Save(r, &transfer); err != nil {
		return web.Fail(err)
	}

	unlock()
	if _, err := queue.Dispatch(r, jobs.ProcessTransfer{TransferID: transfer.ID}); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfer": transfer})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Retrying %q.", transfer.Name))

	return web.RedirectRoute("dashboard")
}
