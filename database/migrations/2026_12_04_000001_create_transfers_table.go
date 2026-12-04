package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createTransfersTable(ctx context.Context) error {
	return schema.Create(ctx, "transfers", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.String("source_type").Length(32)
		table.Text("source")
		table.String("info_hash").Length(64).Nullable()
		table.String("status").Length(32).Default("queued")
		table.Double("progress").Default(0)
		table.BigInteger("downloaded_bytes").Default(0)
		table.BigInteger("total_bytes").Default(0)
		table.BigInteger("download_speed").Default(0)
		table.Integer("peers").Default(0)
		table.Boolean("auto_extract").Default(true)
		table.String("target_dir").Default("")
		table.String("destination_path").Nullable()
		table.String("extracted_path").Nullable()
		table.String("scan_status").Length(32).Default("pending")
		table.String("scan_engine").Length(64).Nullable()
		table.Text("scan_summary").Nullable()
		table.Text("error_message").Nullable()
		table.Timestamp("completed_at").Nullable()
		table.Timestamps()

		table.Index("user_id", "created_at")
		table.Index("status")
	})
}
