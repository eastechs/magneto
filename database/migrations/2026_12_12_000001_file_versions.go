package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func fileVersions(ctx context.Context) error {
	if err := schema.Create(ctx, "feed_files", func(t *schema.Blueprint) {
		t.BigInteger("transfer_id")
		t.Unique("transfer_id")
		t.BigInteger("feed_id")
		t.Index("feed_id", "transfer_id")
		t.Text("path")
		t.String("version").Length(64)
	}); err != nil {
		return err
	}
	return schema.Create(ctx, "file_shares", func(t *schema.Blueprint) {
		t.String("grant_id").Length(32)
		t.Unique("grant_id")
		t.Text("path")
		t.String("path_key").Length(64)
		t.Index("path_key")
		t.String("version").Length(64)
		t.BigInteger("generation")
		t.BigInteger("expires_at")
		t.Index("expires_at")
	})
}
