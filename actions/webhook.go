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
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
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
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	Status          string  `json:"status"`
	SourceType      string  `json:"source_type"`
	TotalBytes      int64   `json:"total_bytes"`
	DestinationPath *string `json:"destination_path"`
	ExtractedPath   *string `json:"extracted_path"`
	ScanStatus      string  `json:"scan_status"`
	ScanEngine      *string `json:"scan_engine"`
	ErrorMessage    *string `json:"error_message"`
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
	summary := formatWebhookSummary(transfer)

	payload := WebhookPayload{
		Event:     event,
		Timestamp: date.Now(ctx).UTC().Format(time.RFC3339),
		Content:   summary,
		Text:      summary,
		Transfer: WebhookTransfer{
			ID:              transfer.ID,
			Name:            transfer.Name,
			Status:          transfer.Status,
			SourceType:      transfer.SourceType,
			TotalBytes:      transfer.TotalBytes,
			DestinationPath: transfer.DestinationPath,
			ExtractedPath:   transfer.ExtractedPath,
			ScanStatus:      transfer.ScanStatus,
			ScanEngine:      transfer.ScanEngine,
			ErrorMessage:    transfer.ErrorMessage,
		},
	}

	_, _ = PostWebhook(ctx, *user.WebhookURL, secret, payload)
}

func SendTestWebhook(ctx context.Context, rawURL, secret string) (int, error) {
	dest := "Downloads/Sample_Test_File.zip"
	engine := services.From(ctx).Scanner.Name()
	summary := "Magneto test webhook — transfer completion notifications are connected."
	payload := WebhookPayload{
		Event:     "transfer.test",
		Timestamp: date.Now(ctx).UTC().Format(time.RFC3339),
		Content:   summary,
		Text:      summary,
		Transfer: WebhookTransfer{
			ID:              0,
			Name:            "Sample Test Transfer",
			Status:          models.TransferCompleted,
			SourceType:      models.SourceURL,
			TotalBytes:      1048576,
			DestinationPath: &dest,
			ScanStatus:      models.ScanClean,
			ScanEngine:      &engine,
		},
	}

	return PostWebhook(ctx, rawURL, secret, payload)
}

func PostWebhook(ctx context.Context, rawURL, secret string, payload WebhookPayload) (int, error) {
	rawURL = strings.TrimSpace(rawURL)
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return 0, errors.New("webhook URL must be a valid http(s):// URL")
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
		client = &http.Client{Timeout: 10 * time.Second}
	}

	resp, err := client.Do(req)
	if err != nil {
		return 0, err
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
		if t.ErrorMessage != nil && *t.ErrorMessage != "" {
			return fmt.Sprintf("Magneto transfer failed: %s — %s", t.Name, *t.ErrorMessage)
		}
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
