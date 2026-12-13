package jobs

import (
	"context"
	"time"

	"go.laravel.com/queue"

	"app/actions"
	"app/services"
)

type ProcessTransfer struct {
	Tries      int
	TimeoutNS  int64
	TransferID int64 `json:"transfer_id"`
}

func NewProcessTransfer(ctx context.Context, id int64) ProcessTransfer {
	svc := services.From(ctx)
	return ProcessTransfer{TransferID: id, Tries: svc.TransferTries, TimeoutNS: int64(svc.TransferTimeout)}
}

func (j ProcessTransfer) JobOptions() queue.Options {
	return queue.Options{
		Tries:   max(j.Tries, 1),
		Timeout: orTimeout(time.Duration(j.TimeoutNS)),
		Backoff: []time.Duration{10 * time.Second, time.Minute},
	}
}

func (j ProcessTransfer) Handle(ctx context.Context) error {
	if j.Tries <= 1 {
		return actions.ProcessTransfer(ctx, j.TransferID)
	}
	return actions.RunTransfer(ctx, j.TransferID)
}

func orTimeout(d time.Duration) time.Duration {
	if d <= 0 {
		return 168 * time.Hour
	}
	return d
}

func (j ProcessTransfer) Failed(ctx context.Context, err error) error {
	return actions.FailTransfer(context.WithoutCancel(ctx), j.TransferID, err)
}
