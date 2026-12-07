package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/actions"
)

type ProcessTransfer struct {
	TransferID int64 `json:"transfer_id"`
}

func (ProcessTransfer) JobOptions() queue.Options {
	return queue.Options{
		Tries:   1,
		Timeout: 24 * time.Hour,
	}
}

func (j ProcessTransfer) Handle(ctx context.Context) error {
	return actions.ProcessTransfer(ctx, j.TransferID)
}
