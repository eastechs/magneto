package rssfeedtoggles

import (
	"fmt"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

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

	feed.Paused = !feed.Paused
	if err := model.Save(r, &feed); err != nil {
		return web.Fail(err)
	}

	if feed.Paused {
		inertia.Flash(r, "toast", fmt.Sprintf("Paused RSS feed %q.", feed.Name))
	} else {
		inertia.Flash(r, "toast", fmt.Sprintf("Resumed RSS feed %q.", feed.Name))
	}

	return web.RedirectRoute("rss.index")
}
