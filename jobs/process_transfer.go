package jobs

import (
	"context"

	"app/actions"
)

type ProcessTransfer struct {
	TransferID int64 `json:"transfer_id"`
}

func (j ProcessTransfer) Handle(ctx context.Context) error {
	return actions.ProcessTransfer(ctx, j.TransferID)
}
