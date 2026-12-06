package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addMagnetoPowerFeatures(ctx context.Context) error {
	if err := schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("api_token_hash").Length(64).Nullable()
		table.String("api_token_prefix").Length(16).Nullable()
		table.Index("api_token_hash")
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "transfers", func(table *schema.Blueprint) {
		table.Boolean("delete_archive_after_extract").Default(false)
		table.Text("selected_files").Nullable()
		table.Text("torrent_files").Nullable()
	})
}
