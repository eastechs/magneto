package transferretries

import (
	"errors"
	"fmt"
	"os"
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

	if transfer.Status == models.TransferCompleted && transfer.SourceType != models.SourceUpload {
		// A deliberate repeat of a successful download requests a new copy.
		transfer.DestinationPath, transfer.ExtractedPath = nil, nil
		transfer.DownloadedBytes, transfer.Progress = 0, 0
	}
	if transfer.DestinationPath != nil && transfer.SourceType != models.SourceUpload {
		abs, _, err := services.From(r).Vault.Resolve(*transfer.DestinationPath)
		if err != nil {
			return web.Fail(err)
		}
		if _, err = os.Stat(abs); os.IsNotExist(err) {
			transfer.DestinationPath = nil
			transfer.ExtractedPath = nil
		} else if err != nil {
			return web.Fail(err)
		}
	}
	transfer.ScanStatus = models.ScanPending
	transfer.ScanEngine = nil
	transfer.ScanSummary = nil
	transfer.Status = models.TransferQueued

	transfer.DownloadSpeed = 0
	transfer.Peers = 0
	transfer.ErrorMessage = nil
	transfer.CompletedAt = nil
	if err := model.Save(r, &transfer); err != nil {
		return web.Fail(err)
	}

	unlock()
	if _, err := queue.Dispatch(r, jobs.NewProcessTransfer(r, transfer.ID)); err != nil {
		return web.Fail(errors.Join(err, actions.FailTransfer(r, transfer.ID, err)))
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"transfer": transfer})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Retrying %q.", transfer.Name))

	return web.RedirectRoute("dashboard")
}
