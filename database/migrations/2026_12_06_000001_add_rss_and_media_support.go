package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addRSSAndMediaSupport(ctx context.Context) error {
	if err := schema.Create(ctx, "rss_feeds", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("user_id").Constrained().CascadeOnDelete()
		table.String("name")
		table.Text("url")
		table.String("target_dir").Default("")
		table.Boolean("only_new").Default(false)
		table.Boolean("prune_oldest_on_low_space").Default(false)
		table.Text("include_keywords").Default("")
		table.Text("exclude_keywords").Default("")
		table.Boolean("auto_extract").Default(true)
		table.Boolean("delete_archive_after_extract").Default(false)
		table.Boolean("use_ytdlp").Default(false)
		table.String("media_format").Length(32).Default("best")
		table.Boolean("paused").Default(false)
		table.Boolean("initialized").Default(false)
		table.Integer("items_matched").Default(0)
		table.Timestamp("last_checked_at").Nullable()
		table.Text("last_error").Nullable()
		table.Timestamps()

		table.Index("user_id", "created_at")
	}); err != nil {
		return err
	}

	if err := schema.Create(ctx, "rss_seen_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("rss_feed_id").Constrained().CascadeOnDelete()
		table.String("guid").Length(512)
		table.String("title")
		table.Text("link")
		table.String("status").Length(32).Default("queued")
		table.Timestamps()

		table.Unique("rss_feed_id", "guid")
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "transfers", func(table *schema.Blueprint) {
		table.String("media_format").Length(32).Default("best")
		table.ForeignID("rss_feed_id").Nullable()
	})
}
