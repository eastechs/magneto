package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addTrashPreferencesAndWebhooks(ctx context.Context) error {
	if err := schema.Create(ctx, "trash_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("original_path").Length(1024)
		table.String("name").Length(255)
		table.String("trash_key").Length(128).Unique()
		table.Boolean("is_dir").Default(false)
		table.BigInteger("size_bytes").Default(0)
		table.Timestamp("deleted_at")
		table.Timestamp("expires_at")
		table.Timestamps()

		table.Index("user_id", "deleted_at")
		table.Index("expires_at")
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Boolean("trash_enabled").Default(true)
		table.String("disk_display_format").Length(16).Default("simple")
		table.String("disk_display_type").Length(16).Default("free")
		table.Boolean("notify_on_complete").Default(true)
		table.Text("webhook_url").Nullable()
		table.String("webhook_secret").Length(255).Nullable()
	})
}
