package feature_test

import (
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/jobs"
	"app/models"
	"app/services"
	"app/tests"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func xmlResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/rss+xml"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestMediaURLAutoDetectsYtdlpAndPersistsFormat(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)

	client.ActingAs(&user).
		Post("/transfers", url.Values{
			"source":       {"https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
			"media_format": {"1080p"},
			"target_dir":   {"YouTube"},
		}).
		AssertRedirect("/transfers")

	client.AssertDatabaseHas("transfers", db.Values{
		"user_id":      user.ID,
		"source_type":  models.SourceMedia,
		"media_format": "1080p",
		"target_dir":   "YouTube",
		"status":       models.TransferQueued,
	})

	// Explicit use_ytdlp forces media engine on arbitrary HTTP URL...
	client.ActingAs(&user).
		Post("/transfers", url.Values{
			"source":       {"https://custom-video-host.example/watch/99"},
			"use_ytdlp":    {"true"},
			"media_format": {"audio"},
		}).
		AssertRedirect("/transfers")

	client.AssertDatabaseHas("transfers", db.Values{
		"user_id":      user.ID,
		"source_type":  models.SourceMedia,
		"source":       "https://custom-video-host.example/watch/99",
		"media_format": "audio",
	})

	queued.AssertPushedTimes[jobs.ProcessTransfer](2)
}

func TestRSSFeedOnlyNewAndKeywordFiltering(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	other := client.Create(factories.User)
	queued := queuetest.New(client)

	var pollCount atomic.Int32
	feedV1 := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>Old Episode S01E01 720p</title>
    <guid>ep-1</guid>
    <enclosure url="magnet:?xt=urn:btih:1111111111111111111111111111111111111111" type="application/x-bittorrent" />
  </item>
</channel></rss>`

	feedV2 := `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>Old Episode S01E01 720p</title>
    <guid>ep-1</guid>
    <enclosure url="magnet:?xt=urn:btih:1111111111111111111111111111111111111111" type="application/x-bittorrent" />
  </item>
  <item>
    <title>New Episode S01E02 720p CAM</title>
    <guid>ep-2-cam</guid>
    <enclosure url="magnet:?xt=urn:btih:2222222222222222222222222222222222222222" type="application/x-bittorrent" />
  </item>
  <item>
    <title>New Episode S01E02 720p WEB</title>
    <guid>ep-2-web</guid>
    <enclosure url="magnet:?xt=urn:btih:3333333333333333333333333333333333333333" type="application/x-bittorrent" />
  </item>
  <item>
    <title>Other Show S01E01 480p</title>
    <guid>ep-other</guid>
    <enclosure url="magnet:?xt=urn:btih:4444444444444444444444444444444444444444" type="application/x-bittorrent" />
  </item>
</channel></rss>`

	svc := services.From(client.Context())
	svc.RSS.HTTP = &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			if pollCount.Add(1) == 1 {
				return xmlResponse(feedV1), nil
			}
			return xmlResponse(feedV2), nil
		}),
	}

	// Create feed with only_new=true: first poll seeds ep-1 without queueing any transfers...
	client.ActingAs(&user).
		Post("/rss", url.Values{
			"name":                      {"My Shows"},
			"url":                       {"https://feeds.example.com/shows.xml"},
			"target_dir":                {"Shows"},
			"only_new":                  {"true"},
			"prune_oldest_on_low_space": {"true"},
			"include_keywords":          {"episode&720p"},
			"exclude_keywords":          {"cam,ts"},
			"auto_extract":              {"true"},
		}).
		AssertRedirect("/rss")

	feeds, err := model.Query[models.RSSFeed]().WhereEq("user_id", user.ID).Get(client.Context())
	if err != nil || len(feeds) != 1 {
		t.Fatalf("expected 1 feed, got %d (err=%v)", len(feeds), err)
	}
	feed := feeds[0]

	// First poll should have seeded ep-1 and queued nothing...
	client.AssertDatabaseHas("rss_seen_items", db.Values{
		"rss_feed_id": feed.ID,
		"guid":        "ep-1",
		"status":      "seeded",
	})
	queued.AssertNothingPushed()

	// Another user must be forbidden from checking, toggling, or deleting this feed...
	client.ActingAs(&other).
		Post("/rss/"+itoa64(feed.ID)+"/check", nil).
		AssertForbidden()
	client.ActingAs(&other).
		Post("/rss/"+itoa64(feed.ID)+"/toggle", nil).
		AssertForbidden()
	client.ActingAs(&other).
		Delete("/rss/" + itoa64(feed.ID)).
		AssertForbidden()

	// Second poll adds ep-2-cam (excluded), ep-2-web (matched), ep-other (not included)...
	client.ActingAs(&user).
		Post("/rss/"+itoa64(feed.ID)+"/check", nil).
		AssertRedirect("/rss")

	client.AssertDatabaseHas("rss_seen_items", db.Values{
		"rss_feed_id": feed.ID,
		"guid":        "ep-2-web",
		"status":      "queued",
	})
	client.AssertDatabaseHas("rss_seen_items", db.Values{
		"rss_feed_id": feed.ID,
		"guid":        "ep-2-cam",
		"status":      "skipped",
	})
	client.AssertDatabaseHas("transfers", db.Values{
		"user_id":     user.ID,
		"rss_feed_id": feed.ID,
		"name":        "New Episode S01E02 720p WEB",
		"target_dir":  "Shows",
		"source_type": models.SourceMagnet,
	})

	queued.AssertPushedTimes[jobs.ProcessTransfer](1)

	// Polling again with the same feed must not duplicate transfers...
	client.ActingAs(&user).
		Post("/rss/"+itoa64(feed.ID)+"/check", nil).
		AssertRedirect("/rss")

	transfers, err := model.Query[models.Transfer]().WhereEq("rss_feed_id", feed.ID).Get(client.Context())
	if err != nil || len(transfers) != 1 {
		t.Fatalf("expected exactly 1 deduplicated transfer, got %d (err=%v)", len(transfers), err)
	}

	// Toggle pause and delete feed cleanly...
	client.ActingAs(&user).
		Post("/rss/"+itoa64(feed.ID)+"/toggle", nil).
		AssertRedirect("/rss")
	client.AssertDatabaseHas("rss_feeds", db.Values{"id": feed.ID, "paused": true})

	client.ActingAs(&user).
		Delete("/rss/" + itoa64(feed.ID)).
		AssertRedirect("/rss")
	client.AssertDatabaseMissing("rss_feeds", db.Values{"id": feed.ID})
}

func TestVaultPruneOldestRemovesOldestEntriesFirst(t *testing.T) {
	client := tests.New(t)
	svc := services.From(client.Context())

	dir, err := svc.Vault.EnsureDir("Shows")
	if err != nil {
		t.Fatalf("EnsureDir: %v", err)
	}

	oldest := filepath.Join(dir, "01-oldest.bin")
	newer := filepath.Join(dir, "02-newer.bin")
	internal := filepath.Join(dir, ".magneto-keep")

	if err := os.WriteFile(oldest, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newer, make([]byte, 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(internal, []byte("internal"), 0o600); err != nil {
		t.Fatal(err)
	}

	oldTime := time.Now().Add(-2 * time.Hour)
	newTime := time.Now().Add(-10 * time.Minute)
	_ = os.Chtimes(oldest, oldTime, oldTime)
	_ = os.Chtimes(newer, newTime, newTime)

	// Ask for an impossibly large free space requirement so it prunes visible files in oldest-first order
	// while never touching internal .magneto* files...
	removed, err := svc.Vault.PruneOldestUntilFree("Shows", 1<<60)
	if err != nil {
		t.Fatalf("PruneOldestUntilFree: %v", err)
	}
	if removed != 2 {
		t.Fatalf("expected 2 entries pruned, got %d", removed)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("expected oldest file to be deleted, err=%v", err)
	}
	if _, err := os.Stat(newer); !os.IsNotExist(err) {
		t.Fatalf("expected newer file to be deleted, err=%v", err)
	}
	if _, err := os.Stat(internal); err != nil {
		t.Fatalf("expected internal .magneto* file to be preserved: %v", err)
	}
}

func itoa64(v int64) string {
	const digits = "0123456789"
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = digits[v%10]
		v /= 10
	}
	return string(buf[i:])
}

func TestOverlappingFeedChecksQueueAnItemOnce(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)
	svc := services.From(client.Context())
	const feedURL = "https://fixture.test/feed"
	const itemURL = "https://fixture.test/file.torrent"
	svc.RSS.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == feedURL {
			return xmlResponse("<rss><channel><item><guid>item-1</guid><link>" + itemURL + "</link></item></channel></rss>"), nil
		}
		if req.URL.String() != itemURL {
			t.Fatalf("unexpected URL %s", req.URL)
		}
		// Another poll claimed this item while torrent metadata was being fetched.
		feed, err := model.Query[models.RSSFeed]().First(client.Context())
		if err != nil {
			t.Fatal(err)
		}
		err = model.Create(client.Context(), &models.RSSSeenItem{RSSFeedID: feed.ID, GUID: "item-1", Link: itemURL, Status: "queued"})
		if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	client.ActingAs(&user).Post("/rss", url.Values{"name": {"Collision test"}, "url": {feedURL}}).AssertRedirect("/rss")
	queued.AssertNothingPushed()
	client.AssertDatabaseCount("transfers", 0)
	client.AssertDatabaseCount("rss_seen_items", 1)
}
