package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"9router-gateway/internal/entity"
)

// handleGetUsage serves GET /v1/usage (and /api/v1/usage): a self-service,
// read-only usage snapshot for the caller's own API key. It answers with the
// key's lifetime/daily token spend, remaining budgets, rate-limit window
// usage, and last-use metadata so SDKs and CLI tools can self-monitor without
// touching the web dashboard.
//
// Deliberately exempt from endpoint-scope enforcement: knowing your own
// consumption is always permitted, even for keys restricted to chat-only
// scopes. Authentication, expiry, IP whitelist, and all other checks still
// apply because the branch runs inside the authenticated portion of
// ServeHTTP.
func (p *GatewayProxy) handleGetUsage(w http.ResponseWriter, r *http.Request, user *entity.User, key *entity.APIKey) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	keyInfo := map[string]any{
		"id":             key.ID,
		"name":           key.Name,
		"token_usage":    key.TokenUsage,
		"max_tokens":     key.MaxTokensLimit, // 0 = unlimited
		"daily_quota":    key.DailyTokenQuota,
		"rate_limit_rpm": key.RateLimitRPM,
		"is_active":      key.IsActive,
	}
	userInfo := map[string]any{
		"id":             user.ID,
		"username":       user.Username,
		"tokens_used":    user.TokensUsed,
		"token_quota":    user.TokenQuota,
		"daily_quota":    user.DailyTokenQuota,
		"rate_limit_rpm": user.RateLimitRPM,
		"rate_limit_tpm": user.RateLimitTPM,
	}

	if today, err := p.repo.GetTodayTokenUsageByKey(ctx, key.ID); err == nil {
		keyInfo["tokens_today"] = today
	}
	if today, err := p.repo.GetTodayTokenUsageByUser(ctx, user.ID); err == nil {
		userInfo["tokens_today"] = today
	}

	reqs, resetSecs := p.rateLimiter.Used("key:" + key.ID)
	if key.LastUsedAt != nil {
		keyInfo["last_used_at"] = key.LastUsedAt
		keyInfo["last_used_ip"] = key.LastUsedIP
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"object":       "usage",
		"key":          keyInfo,
		"user":         userInfo,
		"rate_window": map[string]any{
			"requests_this_minute": reqs,
			"resets_in_seconds":    resetSecs,
		},
	})
}
