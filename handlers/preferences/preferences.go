package preferences

import (
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/inertia"
	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

type UpdatePreferences struct {
	TrashEnabled       *bool   `json:"trash_enabled"`
	DiskDisplayFormat  *string `json:"disk_display_format"`
	DiskDisplayType    *string `json:"disk_display_type"`
	NotifyOnComplete   *bool   `json:"notify_on_complete"`
	WebhookURL         *string `json:"webhook_url"`
	WebhookSecret      *string `json:"webhook_secret"`
	ClearWebhookSecret bool    `json:"clear_webhook_secret"`
}

type TestWebhookInput struct {
	WebhookURL    string `json:"webhook_url"`
	WebhookSecret string `json:"webhook_secret"`
}

func Update(r *web.Request) *web.Response {
	var form UpdatePreferences
	if err := r.BindInto(&form); err != nil {
		return web.Fail(err)
	}

	user := models.CurrentUser(r)

	if form.TrashEnabled != nil {
		user.TrashEnabled = *form.TrashEnabled
	}
	if form.DiskDisplayFormat != nil {
		v := strings.ToLower(strings.TrimSpace(*form.DiskDisplayFormat))
		if v != "simple" && v != "detailed" {
			return web.Invalid("disk_display_format", "Choose either simple or detailed.")
		}
		user.DiskDisplayFormat = v
	}
	if form.DiskDisplayType != nil {
		v := strings.ToLower(strings.TrimSpace(*form.DiskDisplayType))
		if v != "free" && v != "used" {
			return web.Invalid("disk_display_type", "Choose either free or used.")
		}
		user.DiskDisplayType = v
	}
	if form.NotifyOnComplete != nil {
		user.NotifyOnComplete = *form.NotifyOnComplete
	}
	if form.WebhookURL != nil {
		trimmed := strings.TrimSpace(*form.WebhookURL)
		if trimmed == "" {
			user.WebhookURL = nil
		} else {
			parsed, err := url.Parse(trimmed)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
				return web.Invalid("webhook_url", "Enter a valid http(s):// webhook URL.")
			}
			user.WebhookURL = &trimmed
		}
	}
	if form.ClearWebhookSecret {
		user.WebhookSecret = nil
	} else if form.WebhookSecret != nil {
		trimmed := strings.TrimSpace(*form.WebhookSecret)
		if trimmed != "" {
			user.WebhookSecret = &trimmed
		}
	}

	if err := model.Save(r, user); err != nil {
		return web.Fail(err)
	}

	inertia.Flash(r, "toast", "Preferences saved.")

	return web.RedirectRoute("settings.show")
}

func TestWebhook(r *web.Request) *web.Response {
	var form TestWebhookInput
	_ = r.BindInto(&form)

	user := models.CurrentUser(r)
	targetURL := strings.TrimSpace(form.WebhookURL)
	if targetURL == "" && user.WebhookURL != nil {
		targetURL = strings.TrimSpace(*user.WebhookURL)
	}
	if targetURL == "" {
		return web.Invalid("webhook_url", "Enter a webhook URL before sending a test request.")
	}

	secret := strings.TrimSpace(form.WebhookSecret)
	if secret == "" && user.WebhookSecret != nil {
		secret = strings.TrimSpace(*user.WebhookSecret)
	}

	status, err := actions.SendTestWebhook(r, targetURL, secret)
	if err != nil {
		inertia.Flash(r, "toast", fmt.Sprintf("Test webhook failed: %v", err))
		return web.RedirectRoute("settings.show")
	}

	inertia.Flash(r, "toast", fmt.Sprintf("Test webhook delivered (HTTP %d).", status))

	return web.RedirectRoute("settings.show")
}
