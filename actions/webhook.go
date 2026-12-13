package actions

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/outbound"
	"app/services"
)

type WebhookPayload struct {
	Event     string          `json:"event"`
	Timestamp string          `json:"timestamp"`
	Content   string          `json:"content,omitempty"`
	Text      string          `json:"text,omitempty"`
	Transfer  WebhookTransfer `json:"transfer"`
}

type WebhookTransfer struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	SourceType string  `json:"source_type"`
	TotalBytes int64   `json:"total_bytes"`
	ScanStatus string  `json:"scan_status"`
	ScanEngine *string `json:"scan_engine"`
}

func DispatchTransferWebhook(ctx context.Context, transfer *models.Transfer) {
	if transfer == nil {
		return
	}

	users, err := model.Query[models.User]().WhereEq("id", transfer.UserID).Get(ctx)
	if err != nil || len(users) == 0 {
		return
	}
	user := users[0]
	if user.WebhookURL == nil || strings.TrimSpace(*user.WebhookURL) == "" {
		return
	}

	secret := ""
	if user.WebhookSecret != nil {
		secret = strings.TrimSpace(*user.WebhookSecret)
	}

	event := "transfer." + transfer.Status
	display := *transfer
	if !services.From(ctx).WebhookIncludeNames {
		display.Name = fmt.Sprintf("Transfer #%d", transfer.ID)
	}
	summary := formatWebhookSummary(&display)

	payload := WebhookPayload{
		Event:     event,
		Timestamp: date.Now(ctx).UTC().Format(time.RFC3339),
		Content:   summary,
		Text:      summary,
		Transfer: WebhookTransfer{
			ID:         transfer.ID,
			Name:       display.Name,
			Status:     transfer.Status,
			SourceType: transfer.SourceType,
			TotalBytes: transfer.TotalBytes,
			ScanStatus: transfer.ScanStatus,
			ScanEngine: transfer.ScanEngine,
		},
	}

	if status, err := PostWebhook(ctx, *user.WebhookURL, secret, payload); err != nil {
		slog.Warn("webhook delivery failed", "transfer_id", transfer.ID, "http_status", status)
	}
}

func SendTestWebhook(ctx context.Context, rawURL, secret string) (int, error) {
	engine := services.From(ctx).Scanner.Name()
	summary := "Magneto test webhook — transfer completion notifications are connected."
	payload := WebhookPayload{
		Event:     "transfer.test",
		Timestamp: date.Now(ctx).UTC().Format(time.RFC3339),
		Content:   summary,
		Text:      summary,
		Transfer: WebhookTransfer{
			ID:         0,
			Name:       "Sample Test Transfer",
			Status:     models.TransferCompleted,
			SourceType: models.SourceURL,
			TotalBytes: 1048576,
			ScanStatus: models.ScanClean,
			ScanEngine: &engine,
		},
	}

	return PostWebhook(ctx, rawURL, secret, payload)
}

func PostWebhook(ctx context.Context, rawURL, secret string, payload WebhookPayload) (int, error) {
	rawURL = strings.TrimSpace(rawURL)
	if !outbound.Webhook(rawURL) {
		return 0, errors.New("webhook URL must be a valid https:// URL")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return 0, err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Magneto/1.0 (+Webhook)")
	req.Header.Set("X-Magneto-Event", payload.Event)

	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		req.Header.Set("X-Magneto-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}

	client := services.From(ctx).WebhookHTTP
	if client == nil {
		return 0, errors.New("webhook client is unavailable")
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("webhook delivery failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("webhook endpoint returned HTTP %d", resp.StatusCode)
	}

	return resp.StatusCode, nil
}

func formatWebhookSummary(t *models.Transfer) string {
	switch t.Status {
	case models.TransferCompleted:
		return fmt.Sprintf("Magneto completed: %s (%s)", t.Name, humanBytes(t.TotalBytes))
	case models.TransferQuarantined:
		return fmt.Sprintf("Magneto quarantined infected transfer: %s", t.Name)
	case models.TransferFailed:
		return fmt.Sprintf("Magneto transfer failed: %s", t.Name)
	default:
		return fmt.Sprintf("Magneto transfer update (%s): %s", t.Status, t.Name)
	}
}

func humanBytes(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(b)
	idx := 0
	for v >= 1024 && idx < len(units)-1 {
		v /= 1024
		idx++
	}
	if idx == 0 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.1f %s", v, units[idx])
}
