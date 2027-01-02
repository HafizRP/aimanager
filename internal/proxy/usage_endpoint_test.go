package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"9router-gateway/internal/config"
	"9router-gateway/internal/database"
	"9router-gateway/internal/entity"
	"9router-gateway/internal/repository"
)

func TestHandleGetUsage(t *testing.T) {
	db, err := database.InitDB(":memory:")
	if err != nil {
		t.Fatalf("InitDB failed: %v", err)
	}
	defer db.Close()

	repo := repository.NewSQLiteRepo(db)
	ctx := context.Background()

	user := &entity.User{
		ID:         "u-usage",
		Username:   "usagetest",
		Role:       "user",
		IsActive:   true,
		TokenQuota: 1000000,
		TokensUsed: 4200,
	}
	if err := repo.CreateUser(ctx, user); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	lastUsed := time.Now().Add(-2 * time.Minute)
	key := &entity.APIKey{
		ID:             "k-usage",
		UserID:         user.ID,
		Key:            "sk-gw-usage-test",
		Name:           "Usage Test Key",
		AllowedModels:  `["main"]`,
		RateLimitRPM:   30,
		MaxTokensLimit: 50000,
		TokenUsage:     1234,
		IsActive:       true,
		LastUsedAt:     &lastUsed,
		LastUsedIP:     "10.1.2.3",
	}
	if err := repo.CreateAPIKey(ctx, key); err != nil {
		t.Fatalf("CreateAPIKey failed: %v", err)
	}
	// CreateAPIKey persists a subset of fields; apply the usage state via the
	// canonical update paths so the row round-trips through SQLite.
	if err := repo.UpdateKeyTokenUsage(ctx, key.ID, 1234); err != nil {
		t.Fatalf("UpdateKeyTokenUsage failed: %v", err)
	}
	if err := repo.UpdateKeyLastUsed(ctx, key.ID, "10.1.2.3"); err != nil {
		t.Fatalf("UpdateKeyLastUsed failed: %v", err)
	}

	cfg := &config.Config{UpstreamURL: "http://127.0.0.1:20128"}
	p := NewGatewayProxy(cfg, repo)

	req := httptest.NewRequest(http.MethodGet, "/v1/usage", nil)
	req.Header.Set("Authorization", "Bearer sk-gw-usage-test")
	w := httptest.NewRecorder()

	// Simulate the authenticated branch of ServeHTTP.
	gotUser, err := repo.GetUserByID(ctx, key.UserID)
	if err != nil {
		t.Fatalf("GetUserByID failed: %v", err)
	}
	gotKey, err := repo.GetAPIKeyByKey(ctx, "sk-gw-usage-test")
	if err != nil {
		t.Fatalf("GetAPIKeyByKey failed: %v", err)
	}

	p.handleGetUsage(w, req, gotUser, gotKey)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		Object     string `json:"object"`
		Key        struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			TokenUsage  int64  `json:"token_usage"`
			MaxTokens   int    `json:"max_tokens"`
			TokensToday int64  `json:"tokens_today"`
			LastUsedIP  string `json:"last_used_ip"`
		} `json:"key"`
		User struct {
			Username   string `json:"username"`
			TokensUsed int64  `json:"tokens_used"`
			TokenQuota int64  `json:"token_quota"`
		} `json:"user"`
		RateWindow struct {
			RequestsThisMinute int `json:"requests_this_minute"`
		} `json:"rate_window"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if resp.Object != "usage" {
		t.Errorf("expected object 'usage', got %q", resp.Object)
	}
	if resp.Key.ID != "k-usage" || resp.Key.Name != "Usage Test Key" {
		t.Errorf("unexpected key identity: %+v", resp.Key)
	}
	if resp.Key.TokenUsage != 1234 || resp.Key.MaxTokens != 50000 {
		t.Errorf("unexpected key usage figures: %+v", resp.Key)
	}
	if resp.Key.LastUsedIP != "10.1.2.3" {
		t.Errorf("expected last_used_ip '10.1.2.3', got %q", resp.Key.LastUsedIP)
	}
	if resp.User.Username != "usagetest" || resp.User.TokenQuota != 1000000 || resp.User.TokensUsed != 4200 {
		t.Errorf("unexpected user info: %+v", resp.User)
	}
}

func TestUsageEndpointScopeExemption(t *testing.T) {
	// A key restricted to chat-only scope must still be allowed to call
	// /v1/usage — the endpoint is exempt from endpoint-scope enforcement.
	key := &entity.APIKey{
		Key:              "sk-gw-scope",
		AllowedEndpoints: `["chat"]`,
		IsActive:         true,
	}
	// Verify /v1/usage would NOT pass HasEndpointAccess (so the exemption must
	// happen before that check in ServeHTTP).
	if key.HasEndpointAccess("/v1/usage") {
		t.Fatal("expected /v1/usage to be outside 'chat' scope (hence needs explicit exemption)")
	}
}
