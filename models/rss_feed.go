package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
)

type RSSFeed struct {
	ID                        int64      `json:"id"`
	UserID                    int64      `json:"user_id"`
	Name                      string     `json:"name"`
	URL                       string     `json:"url"`
	TargetDir                 string     `json:"target_dir" db:",default"`
	OnlyNew                   bool       `json:"only_new" db:",default"`
	PruneOldestOnLowSpace     bool       `json:"prune_oldest_on_low_space" db:",default"`
	IncludeKeywords           string     `json:"include_keywords" db:",default"`
	ExcludeKeywords           string     `json:"exclude_keywords" db:",default"`
	AutoExtract               bool       `json:"auto_extract" db:",default"`
	DeleteArchiveAfterExtract bool       `json:"delete_archive_after_extract" db:",default"`
	UseYtdlp                  bool       `json:"use_ytdlp" db:",default"`
	MediaFormat               string     `json:"media_format" db:",default"`
	Paused                    bool       `json:"paused" db:",default"`
	Initialized               bool       `json:"initialized" db:",default"`
	ItemsMatched              int        `json:"items_matched" db:",default"`
	LastCheckedAt             *time.Time `json:"last_checked_at"`
	LastError                 *string    `json:"last_error"`
	CreatedAt                 time.Time  `json:"created_at"`
	UpdatedAt                 time.Time  `json:"updated_at"`

	User *User `json:"user,omitzero" model:"belongs_to"`
}

func (RSSFeed) Table() string {
	return "rss_feeds"
}

func ManageRSSFeed(feed *RSSFeed) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user != nil && user.ID == feed.UserID)
	}
}

type RSSSeenItem struct {
	ID        int64     `json:"id"`
	RSSFeedID int64     `json:"rss_feed_id"`
	GUID      string    `json:"guid"`
	Title     string    `json:"title"`
	Link      string    `json:"link"`
	Status    string    `json:"status" db:",default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (RSSSeenItem) Table() string {
	return "rss_seen_items"
}
