package jobs

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/queue"

	"app/actions"
	"app/models"
)

type RescanTransfer struct {
	AllowSections bool
	Policy        ProcessTransfer
	TransferID    int64 `json:"transfer_id"`
}

func (j RescanTransfer) JobOptions() queue.Options {
	return j.Policy.JobOptions()
}

func (j RescanTransfer) Handle(ctx context.Context) error {
	return actions.FinishRescan(ctx, j.TransferID, j.AllowSections)
}

func (j RescanTransfer) Failed(ctx context.Context, _ error) error {
	_, err := db.Table("transfers").WhereEq("id", j.TransferID).WhereIn("status", []string{models.TransferCompleted, models.TransferQuarantined}).WhereEq("scan_status", models.ScanScanning).Update(ctx, db.Values{"scan_status": models.ScanFailed, "scan_summary": "Re-scan interrupted. Try again."})
	return err
}
