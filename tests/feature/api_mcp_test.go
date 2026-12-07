package feature_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"go.laravel.com/model"
	"go.laravel.com/queuetest"

	"app/database/factories"
	"app/models"
	"app/services"
	"app/tests"
)

func TestBearerAPIEndpointsForMCP(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)
	queued := queuetest.New(client)
	_ = queued

	rawToken := "mg_mcp_integration_token_123456"
	sum := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(sum[:])
	prefix := rawToken[:10]
	user.APITokenHash = &hashHex
	user.APITokenPrefix = &prefix
	if err := model.Save(client.Context(), &user); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated requests are rejected...
	client.GetJSON("/api/status").AssertUnauthorized()
	client.GetJSON("/api/files").AssertUnauthorized()
	client.GetJSON("/api/rss").AssertUnauthorized()

	authed := client.WithToken(rawToken)

	// 1. Status endpoint
	statusResp := authed.GetJSON("/api/status").AssertOK()
	var statusBody map[string]any
	if err := json.Unmarshal([]byte(statusResp.Body), &statusBody); err != nil {
		t.Fatalf("decode /api/status: %v", err)
	}
	if statusBody["status"] != "ok" {
		t.Fatalf("unexpected /api/status payload: %v", statusBody)
	}

	// 2. Files & Vault operations via API
	authed.PostJSON("/api/folders", map[string]any{
		"name": "MCPFolder",
	}).AssertCreated()

	svc := services.From(client.Context())
	dir, err := svc.Vault.EnsureDir("MCPFolder")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}

	listResp := authed.GetJSON("/api/files?path=MCPFolder").AssertOK()
	if listResp.Body == "" {
		t.Fatal("expected JSON file list")
	}

	authed.PostJSON("/api/files/rename", map[string]any{
		"path": "MCPFolder/hello.txt",
		"name": "renamed.txt",
	}).AssertOK()

	shareResp := authed.PostJSON("/api/files/share", map[string]any{
		"path":  "MCPFolder/renamed.txt",
		"hours": 12,
	}).AssertOK()
	var shareBody map[string]any
	if err := json.Unmarshal([]byte(shareResp.Body), &shareBody); err != nil || shareBody["url"] == "" {
		t.Fatalf("unexpected share response: %s", shareResp.Body)
	}

	authed.DeleteJSON("/api/files", map[string]any{
		"paths": []string{"MCPFolder"},
	}).AssertOK()

	// 3. Transfers CRUD via API
	createTrResp := authed.PostJSON("/api/transfers", map[string]any{
		"source": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
	}).AssertCreated()
	var createTrBody struct {
		Transfers []models.Transfer `json:"transfers"`
	}
	if err := json.Unmarshal([]byte(createTrResp.Body), &createTrBody); err != nil || len(createTrBody.Transfers) != 1 {
		t.Fatalf("unexpected transfer create response: %s", createTrResp.Body)
	}
	trID := createTrBody.Transfers[0].ID

	authed.DeleteJSON("/api/transfers/" + itoa64(trID)).AssertOK()
	authed.PostJSON("/api/transfers/clear-completed", nil).AssertOK()

	// 4. RSS Automation CRUD via API
	svc.RSS.HTTP = &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return xmlResponse(`<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>`), nil
		}),
	}

	createFeedResp := authed.PostJSON("/api/rss", map[string]any{
		"name":     "API Feed",
		"url":      "https://feeds.example.com/api.xml",
		"only_new": true,
	}).AssertCreated()
	var createFeedBody struct {
		Feed models.RSSFeed `json:"feed"`
	}
	if err := json.Unmarshal([]byte(createFeedResp.Body), &createFeedBody); err != nil || createFeedBody.Feed.ID == 0 {
		t.Fatalf("unexpected rss create response: %s", createFeedResp.Body)
	}
	feedID := createFeedBody.Feed.ID

	authed.GetJSON("/api/rss").AssertOK()
	authed.PostJSON("/api/rss/"+itoa64(feedID)+"/check", nil).AssertOK()
	authed.PostJSON("/api/rss/"+itoa64(feedID)+"/toggle", nil).AssertOK()
	authed.DeleteJSON("/api/rss/" + itoa64(feedID)).AssertOK()
}
