package models

import (
	"context"
	"time"

	"go.laravel.com/auth"
)

type TrashItem struct {
	ID           int64     `json:"id"`
	UserID       int64     `json:"user_id"`
	OriginalPath string    `json:"original_path"`
	Name         string    `json:"name"`
	TrashKey     string    `json:"trash_key"`
	IsDir        bool      `json:"is_dir"`
	SizeBytes    int64     `json:"size_bytes"`
	DeletedAt    time.Time `json:"deleted_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (TrashItem) Table() string {
	return "trash_items"
}

func ManageTrashItem(item *TrashItem) auth.Ability[User] {
	return func(_ context.Context, user *User) error {
		return auth.Allow(user != nil && item != nil && user.ID == item.UserID)
	}
}
