package rssfeedchecks

import (
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
	"app/models"
)

func Store(r *web.Request) *web.Response {
	feed, err := model.FromRoute[models.RSSFeed](r, "feed")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageRSSFeed(&feed)); err != nil {
		return web.Fail(err)
	}

	created, pollErr := actions.PollRSSFeed(r, &feed)
	for _, tr := range created {
		if _, err := queue.Dispatch(r, jobs.ProcessTransfer{TransferID: tr.ID}); err != nil {
			return web.Fail(err)
		}
	}

	if pollErr != nil {
		inertia.Flash(r, "toast", fmt.Sprintf("Failed to check %q: %v", feed.Name, pollErr))
	} else if len(created) == 0 {
		inertia.Flash(r, "toast", fmt.Sprintf("Checked %q — no new matching items.", feed.Name))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Checked %q — queued %d new transfer(s).", feed.Name, len(created)))
	}

	return web.RedirectRoute("rss.index")
}
