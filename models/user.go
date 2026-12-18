package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
)

type User struct {
	ID                int64      `json:"id"`
	Name              string     `json:"name"`
	Email             string     `json:"email"`
	EmailVerifiedAt   *time.Time `json:"email_verified_at"`
	Password          string     `json:"-"`
	RegistrationOwner *bool      `json:"-"`
	RememberToken     *string    `json:"-"`
	APITokenHash      *string    `json:"-"`
	APITokenPrefix    *string    `json:"api_token_prefix"`
	Theme             string     `json:"theme"`
	TrashEnabled      bool       `json:"trash_enabled"`
	DiskDisplayFormat string     `json:"disk_display_format"`
	DiskDisplayType   string     `json:"disk_display_type"`
	NotifyOnComplete  bool       `json:"notify_on_complete"`
	WebhookURL        *string    `json:"webhook_url"`
	WebhookSecret     *string    `json:"-"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (u User) AuthIdentifier() string {
	return strconv.FormatInt(u.ID, 10)
}

func (u User) AuthPassword() string {
	return u.Password
}

func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

func CurrentUser(ctx context.Context) *User {
	return auth.User[User](ctx)
}
