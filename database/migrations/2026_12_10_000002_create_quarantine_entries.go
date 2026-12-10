package migrations

import (
	"context"

	"app/actions"
	"app/models"

	"go.laravel.com/model"
	"go.laravel.com/schema"
)

func createQuarantineEntries(ctx context.Context) error {
	return schema.Create(ctx, "quarantine_entries", func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("transfer_id")
		t.Text("original_path")
		t.String("path_key").Length(64)
		t.String("state").Length(16)
		t.Timestamps()
		t.Index("path_key", "id")
		t.Index("state")
		t.Index("transfer_id", "state")
	})
}

func isolateQuarantinedTransfers(ctx context.Context) error {
	transfers, err := model.Query[models.Transfer]().WhereEq("status", models.TransferQuarantined).OrderBy("id").Get(ctx)
	if err != nil {
		return err
	}
	for i := range transfers {
		if err := actions.QuarantineTransfer(ctx, &transfers[i]); err != nil {
			return err
		}
	}
	return nil
}
