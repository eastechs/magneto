package rssfeeds

import (
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/jobs"
	"app/models"
	"app/services"
	"app/vault"
)

type FeedForm struct {
	Name                      string `json:"name"`
	URL                       string `json:"url"`
	TargetDir                 string `json:"target_dir"`
	OnlyNew                   bool   `json:"only_new"`
	PruneOldestOnLowSpace     bool   `json:"prune_oldest_on_low_space"`
	IncludeKeywords           string `json:"include_keywords"`
	ExcludeKeywords           string `json:"exclude_keywords"`
	AutoExtract               *bool  `json:"auto_extract"`
	DeleteArchiveAfterExtract bool   `json:"delete_archive_after_extract"`
	UseYtdlp                  bool   `json:"use_ytdlp"`
	MediaFormat               string `json:"media_format"`
}

func (f *FeedForm) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(150)),
		rule.Field(&f.URL, rule.Required, rule.Max(2000)),
	)
}

func Index(r *web.Request) *web.Response {
	user := models.CurrentUser(r)
	feeds, err := model.Query[models.RSSFeed]().
		WhereEq("user_id", user.ID).
		Latest("created_at").
		OrderByDesc("id").
		Get(r)
	if err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"feeds": feeds})
	}

	return inertia.Render("RSS/Index", inertia.Props{
		"feeds": feeds,
	})
}

func Create(r *web.Request) *web.Response {
	return inertia.Render("RSS/Form", inertia.Props{
		"feed": nil,
	})
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[FeedForm]()
	if err != nil {
		return web.Fail(err)
	}

	rawURL := strings.TrimSpace(form.URL)
	parsed, parseErr := url.Parse(rawURL)
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return web.Invalid("url", "Enter a valid http(s):// RSS or Atom feed URL.")
	}

	svc := services.From(r)
	targetDir := vault.NormalizeRel(form.TargetDir)
	if _, _, err := svc.Vault.Resolve(targetDir); err != nil {
		return web.Invalid("target_dir", "Download folder must stay inside Magneto storage.")
	}

	autoExtract := svc.AutoExtractDefault
	if form.AutoExtract != nil {
		autoExtract = *form.AutoExtract
	}
	mediaFormat := normalizeMediaFormat(form.MediaFormat)

	feed := models.RSSFeed{
		UserID:                    models.CurrentUser(r).ID,
		Name:                      strings.TrimSpace(form.Name),
		URL:                       rawURL,
		TargetDir:                 targetDir,
		OnlyNew:                   form.OnlyNew,
		PruneOldestOnLowSpace:     form.PruneOldestOnLowSpace,
		IncludeKeywords:           strings.TrimSpace(form.IncludeKeywords),
		ExcludeKeywords:           strings.TrimSpace(form.ExcludeKeywords),
		AutoExtract:               autoExtract,
		DeleteArchiveAfterExtract: form.DeleteArchiveAfterExtract,
		UseYtdlp:                  form.UseYtdlp,
		MediaFormat:               mediaFormat,
	}
	if err := model.Create(r, &feed); err != nil {
		return web.Fail(err)
	}

	// Perform initial poll right away so "only new items" seeds immediately or matching items start right away...
	created, pollErr := actions.PollRSSFeed(r, &feed)
	for _, tr := range created {
		if _, err := queue.Dispatch(r, jobs.ProcessTransfer{TransferID: tr.ID}); err != nil {
			return web.Fail(err)
		}
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		var pollError string
		if pollErr != nil {
			pollError = pollErr.Error()
		}
		return web.Created(map[string]any{
			"feed":       feed,
			"queued":     len(created),
			"transfers":  created,
			"poll_error": pollError,
		})
	}

	switch {
	case pollErr != nil:
		inertia.Flash(r, "toast", fmt.Sprintf("Saved feed %q, but initial check failed: %v", feed.Name, pollErr))
	case feed.OnlyNew:
		inertia.Flash(r, "toast", fmt.Sprintf("Added %q. Existing items marked seen — only future items will transfer.", feed.Name))
	case len(created) > 0:
		inertia.Flash(r, "toast", fmt.Sprintf("Added %q and queued %d matching transfer(s).", feed.Name, len(created)))
	default:
		inertia.Flash(r, "toast", fmt.Sprintf("Added RSS feed %q.", feed.Name))
	}

	return web.RedirectRoute("rss.index")
}

func Edit(r *web.Request) *web.Response {
	feed, err := model.FromRoute[models.RSSFeed](r, "feed")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageRSSFeed(&feed)); err != nil {
		return web.Fail(err)
	}

	return inertia.Render("RSS/Form", inertia.Props{
		"feed": feed,
	})
}

func Update(r *web.Request) *web.Response {
	feed, err := model.FromRoute[models.RSSFeed](r, "feed")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageRSSFeed(&feed)); err != nil {
		return web.Fail(err)
	}

	form, err := r.Validate[FeedForm]()
	if err != nil {
		return web.Fail(err)
	}

	rawURL := strings.TrimSpace(form.URL)
	parsed, parseErr := url.Parse(rawURL)
	if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return web.Invalid("url", "Enter a valid http(s):// RSS or Atom feed URL.")
	}

	svc := services.From(r)
	targetDir := vault.NormalizeRel(form.TargetDir)
	if _, _, err := svc.Vault.Resolve(targetDir); err != nil {
		return web.Invalid("target_dir", "Download folder must stay inside Magneto storage.")
	}

	feed.Name = strings.TrimSpace(form.Name)
	feed.URL = rawURL
	feed.TargetDir = targetDir
	feed.OnlyNew = form.OnlyNew
	feed.PruneOldestOnLowSpace = form.PruneOldestOnLowSpace
	feed.IncludeKeywords = strings.TrimSpace(form.IncludeKeywords)
	feed.ExcludeKeywords = strings.TrimSpace(form.ExcludeKeywords)
	if form.AutoExtract != nil {
		feed.AutoExtract = *form.AutoExtract
	}
	feed.DeleteArchiveAfterExtract = form.DeleteArchiveAfterExtract
	feed.UseYtdlp = form.UseYtdlp
	feed.MediaFormat = normalizeMediaFormat(form.MediaFormat)

	if err := model.Save(r, &feed); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"feed": feed})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Updated RSS feed %q.", feed.Name))

	return web.RedirectRoute("rss.index")
}

func Destroy(r *web.Request) *web.Response {
	feed, err := model.FromRoute[models.RSSFeed](r, "feed")
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, models.ManageRSSFeed(&feed)); err != nil {
		return web.Fail(err)
	}

	if err := model.Delete(r, &feed); err != nil {
		return web.Fail(err)
	}

	if strings.HasPrefix(r.URL.Path, "/api/") {
		return web.JSON(map[string]any{"deleted": true, "id": feed.ID})
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Deleted RSS feed %q.", feed.Name))

	return web.RedirectRoute("rss.index")
}

func normalizeMediaFormat(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1080p", "720p", "audio":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "best"
	}
}
