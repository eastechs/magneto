package commands

import (
	"context"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/actions"
	"app/jobs"
	"app/models"
)

type PollRSS struct{}

func (*PollRSS) Name() string { return "rss:poll" }
func (*PollRSS) Description() string {
	return "Poll active RSS automation feeds and queue matching transfers"
}

func (*PollRSS) Run(ctx context.Context, c *console.Console) error {
	feeds, err := model.Query[models.RSSFeed]().WhereEq("paused", false).Get(ctx)
	if err != nil {
		return err
	}

	totalQueued := 0
	for i := range feeds {
		feed := &feeds[i]
		created, err := actions.PollRSSFeed(ctx, feed)
		for _, tr := range created {
			if _, err := queue.Dispatch(ctx, jobs.NewProcessTransfer(ctx, tr.ID)); err != nil {
				return err
			}
		}
		totalQueued += len(created)
		if err != nil {
			c.Line(fmt.Sprintf("Feed %d failed", feed.ID))
		}
	}

	c.Line(fmt.Sprintf("Checked %d RSS feed(s); queued %d transfer(s).", len(feeds), totalQueued))

	return nil
}
