// Package proxy implements the OpenAI/Anthropic-compatible reverse proxy gateway.
package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/rs/zerolog/log"

	"9router-gateway/internal/config"
	"9router-gateway/internal/entity"
	"9router-gateway/internal/notify"
	"9router-gateway/internal/repository"
	"9router-gateway/internal/upstream"
)

// GatewayProxy authenticates requests and forwards them to the 9router upstream.
type GatewayProxy struct {
	cfg             *config.Config
	repo            repository.Repository
	coreClient      upstream.CoreClient
	httpClient      *http.Client
	rateLimiter     *RateLimiter
	concurrency     *ConcurrencyLimiter
	cache           *ResponseCache
	health          *UpstreamHealth
	circuitBreakers *CircuitBreakerRegistry
	notifier        *notify.Sender
}

// CircuitBreakers returns the circuit breaker registry.
func (p *GatewayProxy) CircuitBreakers() *CircuitBreakerRegistry {
	return p.circuitBreakers
}

// SetCoreClient attaches a custom or mock CoreClient.
func (p *GatewayProxy) SetCoreClient(c upstream.CoreClient) {
	p.coreClient = c
}

// Health returns the upstream health tracker for dashboards and APIs.
func (p *GatewayProxy) Health() *UpstreamHealth {
	return p.health
}

// SetNotifier attaches the Telegram alert sender (nil-safe, optional).
func (p *GatewayProxy) SetNotifier(s *notify.Sender) {
	p.notifier = s
}

func (p *GatewayProxy) alert(dedup, msg string) {
	if p.notifier == nil {
		return
	}
	p.notifier.Send(context.Background(), dedup, 6*time.Hour, msg)
}

// NewGatewayProxy builds a GatewayProxy with rate limiting and response caching enabled.
func NewGatewayProxy(cfg *config.Config, repo repository.Repository) *GatewayProxy {
	p := &GatewayProxy{
		cfg:  cfg,
		repo: repo,
		httpClient: &http.Client{
			Timeout: 0, // No global timeout for streaming SSE requests
		},
		rateLimiter: NewRateLimiter(),
		concurrency: NewConcurrencyLimiter(),
		cache:       NewResponseCache(),
		health:      NewUpstreamHealth(),
	}
	p.circuitBreakers = NewCircuitBreakerRegistry(CircuitBreakerSettings{
		FailureThreshold: 3,
		SuccessThreshold: 2,
		Timeout:          30 * time.Second,
		OnStateChange: func(name string, from, to CircuitState) {
			if to == StateOpen {
				log.Warn().Str("target", name).Msg("Upstream circuit breaker tripped to OPEN")
				p.alert("cb:trip:"+name, fmt.Sprintf("⚠️ Circuit breaker tripped to OPEN for '%s' after consecutive failures. Requests will fail fast to prevent timeout latency.", name))
			} else if from == StateOpen && to == StateClosed {
				log.Info().Str("target", name).Msg("Upstream circuit breaker recovered to CLOSED")
				p.alert("cb:reset:"+name, fmt.Sprintf("✅ Circuit breaker recovered to CLOSED for '%s'. Normal traffic restored.", name))
			}
		},
	})
	return p
}

// hopByHopHeaders are connection-scoped headers that a proxy must not forward
// (RFC 7230 §6.1). Forwarding "Connection: close" upstream desynchronizes the
// core's socket lifecycle from the gateway's keep-alive pool.
var hopByHopHeaders = map[string]bool{
	"Connection":          true,
	"Keep-Alive":          true,
	"Proxy-Authenticate":  true,
	"Proxy-Authorization": true,
	"Proxy-Connection":    true,
	"Te":                  true,
	"Trailer":             true,
	"Transfer-Encoding":   true,
	"Upgrade":             true,
}

func isHopByHopHeader(name string) bool {
	return hopByHopHeaders[http.CanonicalHeaderKey(name)]
}

// copyEndToEndHeaders copies src into dst while dropping hop-by-hop headers.
func copyEndToEndHeaders(dst, src http.Header) {
	for k, vv := range src {
		if isHopByHopHeader(k) {
			continue
		}
		for _, v := range vv {
			dst.Add(k, v)
		}
	}
}

// requestIDFor returns the chi correlation ID attached to the request context
// (echoed to clients as X-Request-Id) so request logs can be traced end-to-end.
func requestIDFor(r *http.Request) string {
	if r == nil {
		return ""
	}
	return middleware.GetReqID(r.Context())
}

// Concurrency returns the per-key in-flight limiter (observability/tests).
func (p *GatewayProxy) Concurrency() *ConcurrencyLimiter {
	if p == nil {
		return nil
	}
	return p.concurrency
}

// ServeHTTP handles OpenAI/Anthropic-compatible API requests.
func (p *GatewayProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	startTime := time.Now()
	clientIP := GetClientIP(r)

	// Handle CORS preflight
	if r.Method == http.MethodOptions {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, x-api-key")
		w.WriteHeader(http.StatusOK)
		return
	}

	w.Header().Set("Access-Control-Allow-Origin", "*")

	// 1. Authenticate Request
	rawKey := extractAPIKey(r)
	if rawKey == "" {
		p.writeJSONError(w, http.StatusUnauthorized, "API key required. Provide 'Authorization: Bearer ***' or 'x-api-key: *** header.", "invalid_request_error")
		return
	}

	ctx := r.Context()
	key, err := p.repo.GetAPIKeyByKey(ctx, rawKey)
	if err != nil || !key.IsActive {
		p.writeJSONError(w, http.StatusUnauthorized, "Invalid, revoked, or inactive API key", "invalid_request_error")
		return
	}

	// 1a. Key Expiry Enforcement
	if key.IsExpired() {
		p.writeJSONError(w, http.StatusUnauthorized, "API key has expired. Please contact administrator.", "invalid_request_error")
		return
	}

	user, err := p.repo.GetUserByID(ctx, key.UserID)
	if err != nil || !user.IsActive {
		p.writeJSONError(w, http.StatusForbidden, "User account is suspended or inactive", "permission_denied")
		return
	}

	// 1ab. Client IP Whitelist Enforcement
	if !key.IsIPAllowed(clientIP) {
		msg := fmt.Sprintf("Client IP %s is not permitted for this API key.", clientIP)
		p.writeJSONError(w, http.StatusForbidden, msg, "unauthorized_client_ip")
		_ = p.repo.CreateSecurityEvent(ctx, &entity.SecurityEvent{
			Kind:     "ip_blocked",
			UserID:   user.ID,
			APIKeyID: key.ID,
			Detail:   msg,
			Action:   "blocked",
		})
		return
	}

	// 1ac. Endpoint Scope Enforcement (per-key allowed_endpoints; empty = all)
	if !key.HasEndpointAccess(r.URL.Path) {
		scope := entity.NormalizeEndpointScope(r.URL.Path)
		msg := fmt.Sprintf("API key is not permitted to call endpoint scope '%s'. Allowed scopes: %v", scope, key.GetAllowedEndpoints())
		p.writeJSONError(w, http.StatusForbidden, msg, "endpoint_not_allowed")
		_ = p.repo.CreateSecurityEvent(ctx, &entity.SecurityEvent{
			Kind:     "endpoint_blocked",
			UserID:   user.ID,
			APIKeyID: key.ID,
			Detail:   msg,
			Action:   "blocked",
		})
		return
	}

	// 1b. Rate Limiting Check (Key-level & User-level)
	p.setRateLimitHeaders(w, key, user)
	if key.RateLimitRPM > 0 {
		allowed, msg := p.rateLimiter.Allow("key:"+key.ID, key.RateLimitRPM, 0, 0)
		if !allowed {
			w.Header().Set("Retry-After", "60")
			p.writeJSONError(w, http.StatusTooManyRequests, msg, "rate_limit_exceeded")
			return
		}
	}
	if user.RateLimitRPM > 0 || user.RateLimitTPM > 0 {
		allowed, msg := p.rateLimiter.Allow("user:"+user.ID, user.RateLimitRPM, user.RateLimitTPM, 200)
		if !allowed {
			w.Header().Set("Retry-After", "60")
			p.writeJSONError(w, http.StatusTooManyRequests, msg, "rate_limit_exceeded")
			return
		}
	}

	// 2. Check Token Quota (Admins are exempt from quota lockout)
	if !user.IsAdmin() && user.TokenQuota > 0 && user.TokensUsed >= user.TokenQuota {
		msg := fmt.Sprintf("Token quota limit reached (%d / %d tokens used). Please purchase tokens or contact admin.", user.TokensUsed, user.TokenQuota)
		p.writeJSONError(w, http.StatusTooManyRequests, msg, "insufficient_quota")
		return
	}

	// 2a. Per-Key Lifetime Token Budget Check
	if key.MaxTokensLimit > 0 && key.TokenUsage >= int64(key.MaxTokensLimit) {
		msg := fmt.Sprintf("API key token budget exhausted (%d / %d tokens used). Contact admin to increase the budget.", key.TokenUsage, key.MaxTokensLimit)
		p.writeJSONError(w, http.StatusTooManyRequests, msg, "insufficient_quota")
		return
	}

	// 2b. Daily Token Budget Guard (WIB day; admins exempt like lifetime quota)
	if !user.IsAdmin() && user.DailyTokenQuota > 0 {
		if today, err := p.repo.GetTodayTokenUsageByUser(ctx, user.ID); err == nil && today >= user.DailyTokenQuota {
			msg := fmt.Sprintf("Daily token budget exhausted (%d / %d tokens today). Resets at midnight WIB.", today, user.DailyTokenQuota)
			p.writeJSONError(w, http.StatusTooManyRequests, msg, "insufficient_quota")
			p.alert("budget:user:"+user.ID, "⛔ Daily budget cutoff — user "+user.Username+" ("+fmt.Sprint(today)+" / "+fmt.Sprint(user.DailyTokenQuota)+" tokens today)")
			_ = p.repo.CreateSecurityEvent(ctx, &entity.SecurityEvent{Kind: "budget_cutoff", UserID: user.ID, Detail: msg, Action: "blocked"})
			return
		}
	}
	if key.DailyTokenQuota > 0 {
		if today, err := p.repo.GetTodayTokenUsageByKey(ctx, key.ID); err == nil && int64(today) >= int64(key.DailyTokenQuota) {
			msg := fmt.Sprintf("API key daily budget exhausted (%d / %d tokens today). Resets at midnight WIB.", today, key.DailyTokenQuota)
			p.writeJSONError(w, http.StatusTooManyRequests, msg, "insufficient_quota")
			p.alert("budget:key:"+key.ID, "⛔ Daily budget cutoff — key "+key.Name+" ("+fmt.Sprint(today)+" / "+fmt.Sprint(key.DailyTokenQuota)+" tokens today)")
			_ = p.repo.CreateSecurityEvent(ctx, &entity.SecurityEvent{Kind: "budget_cutoff", UserID: user.ID, APIKeyID: key.ID, Detail: msg, Action: "blocked"})
			return
		}
	}

	// 2c. Per-Key Concurrency Cap (in-flight requests; 0 = unlimited)
	if key.MaxConcurrent > 0 {
		release, ok := p.concurrency.Acquire(key.ID, key.MaxConcurrent)
		if !ok {
			msg := fmt.Sprintf("API key concurrency limit reached (%d in-flight requests). Retry when in-flight requests complete.", key.MaxConcurrent)
			w.Header().Set("Retry-After", "5")
			p.writeJSONError(w, http.StatusTooManyRequests, msg, "concurrency_limit_exceeded")
			return
		}
		defer release()
	}

	// 2d. Handle Special Endpoint: GET /v1/usage (self-service usage snapshot;
	// exempt from endpoint-scope so restricted keys can still inspect usage)
	cleanUsagePath := strings.TrimPrefix(r.URL.Path, "/api")
	if (cleanUsagePath == "/v1/usage" || cleanUsagePath == "/usage") && r.Method == http.MethodGet {
		p.handleGetUsage(w, r, user, key)
		return
	}

	// 3. Handle Special Endpoint: GET /v1/models or /api/v1/models (Model Whitelist Filtering)
	cleanPath := strings.TrimPrefix(r.URL.Path, "/api")
	if (cleanPath == "/v1/models" || cleanPath == "/models") && r.Method == http.MethodGet {
		p.handleGetModels(w, r, user, key)
		return
	}

	// 4. Handle Completions / Upstream Forwarding
	p.handleForwardRequest(w, r, user, key, startTime, clientIP)
}

// setRateLimitHeaders advertises the caller's current minute-window budget so
// SDKs can self-throttle instead of waiting for a 429. When both key and user
// limits apply, the tighter remaining budget wins. Unlimited callers get none.
func (p *GatewayProxy) setRateLimitHeaders(w http.ResponseWriter, key *entity.APIKey, user *entity.User) {
	limit, used, reset, found := 0, 0, 0, false
	check := func(id string, rpm int) {
		if rpm <= 0 {
			return
		}
		u, r := p.rateLimiter.Used(id)
		if !found || rpm-u < limit-used {
			limit, used, reset, found = rpm, u, r, true
		}
	}
	check("key:"+key.ID, key.RateLimitRPM)
	check("user:"+user.ID, user.RateLimitRPM)
	if !found {
		return
	}
	remaining := limit - used
	if remaining < 0 {
		remaining = 0
	}
	h := w.Header()
	h.Set("X-RateLimit-Limit", strconv.Itoa(limit))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
	h.Set("X-RateLimit-Reset", strconv.Itoa(reset))
}

func (p *GatewayProxy) handleGetModels(w http.ResponseWriter, r *http.Request, user *entity.User, key *entity.APIKey) {
	// Merged exposure: core filters oc/* + opencode-go/* (and any future
	// customModels prefix) out of /v1/models, so fetch via CoreClient which
	// merges the management catalog back in before whitelist filtering.
	coreClient := p.coreClient
	if coreClient == nil {
		coreClient = upstream.NewCoreClient(p.cfg)
	}
	if obj, merged, err := coreClient.GetMergedModels(r.Context()); err == nil && len(merged) > 0 {
		allowedList := entity.ParseAllowedModels(user.AllowedModels)
		if entity.HasWildcard(allowedList) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"object": obj, "data": merged})
			return
		}
		allowedMap := make(map[string]bool, len(allowedList))
		for _, m := range allowedList {
			allowedMap[strings.TrimSpace(m)] = true
		}
		filteredData := []map[string]interface{}{}
		for _, m := range merged {
			if id, ok := m["id"].(string); ok && allowedMap[id] {
				filteredData = append(filteredData, m)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"object": obj, "data": filteredData})
		return
	}

	upstreamReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, p.cfg.GetUpstreamURL()+"/v1/models", nil)
	if err != nil {
		p.writeJSONError(w, http.StatusBadGateway, "Failed to create upstream request", "gateway_error")
		return
	}

	authKey := key.Key
	if authKey == "" {
		authKey = p.cfg.GetUpstreamAPIKey()
	}
	upstreamReq.Header.Set("Authorization", "Bearer "+authKey)
	resp, err := p.httpClient.Do(upstreamReq)
	if err != nil {
		p.writeJSONError(w, http.StatusBadGateway, "Failed to contact 9router upstream: "+err.Error(), "upstream_error")
		return
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		p.writeJSONError(w, http.StatusInternalServerError, "Failed to read upstream response", "gateway_error")
		return
	}

	if resp.StatusCode != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.StatusCode)
		w.Write(bodyBytes)
		return
	}

	// Parse models list
	var modelsResp struct {
		Object string                   `json:"object"`
		Data   []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &modelsResp); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write(bodyBytes)
		return
	}

	// Parse user allowed models
	allowedList := entity.ParseAllowedModels(user.AllowedModels)
	if entity.HasWildcard(allowedList) {
		// Return full catalog
		w.Header().Set("Content-Type", "application/json")
		w.Write(bodyBytes)
		return
	}

	// Filter models based on whitelist
	allowedMap := make(map[string]bool)
	for _, m := range allowedList {
		allowedMap[strings.TrimSpace(m)] = true
	}

	filteredData := []map[string]interface{}{}
	for _, m := range modelsResp.Data {
		if id, ok := m["id"].(string); ok && allowedMap[id] {
			filteredData = append(filteredData, m)
		}
	}

	modelsResp.Data = filteredData
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(modelsResp)
}

// transportRetryDelays bounds automatic retries on transport errors. 9router
// core takes ~8-10s to boot after a restart (the hourly model-reorder cron used
// to bounce it), so a single 500ms retry turned every restart into a 502 for
// users. Backing off up to ~6s converts most restart windows into a success.
var transportRetryDelays = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond, 4 * time.Second}

// statusRetryDelay is the single retry used for retryable upstream statuses
// (429/502/503/504). Kept short: those usually mean throttling, not a reboot.
const statusRetryDelay = 500 * time.Millisecond

// doUpstreamWithRetry performs one initial attempt, up to len(transportRetryDelays)
// retries on transport errors, and a single retry on retryable statuses. Health and
// circuit-breaker outcomes are recorded once per request (not per attempt) so a
// retried request cannot trip the breaker on its own.
func (p *GatewayProxy) doUpstreamWithRetry(req *http.Request, bodyBytes []byte, cb *CircuitBreaker) (*http.Response, int) {
	attempts := 0
	transportFails := 0
	statusRetried := false
	failFinal := func() (*http.Response, int) {
		p.health.Record(0, true)
		if cb != nil {
			cb.RecordFailure()
		}
		return nil, attempts
	}
	for {
		attempts++
		// Re-clone the body each attempt (http.Client consumes it).
		req.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))
		req.ContentLength = int64(len(bodyBytes))
		resp, err := p.httpClient.Do(req)
		if err != nil {
			if req.Context().Err() != nil || transportFails >= len(transportRetryDelays) {
				return failFinal()
			}
			delay := transportRetryDelays[transportFails]
			transportFails++
			select {
			case <-req.Context().Done():
				return failFinal()
			case <-time.After(delay):
			}
			continue
		}
		p.health.Record(resp.StatusCode, false)
		if retryableStatus(resp.StatusCode) && !statusRetried && req.Context().Err() == nil {
			// A provider quota / usage-limit rejection is permanent for the
			// current quota window: the limit does not reset within the retry
			// delay, so a retry can only double the latency the client waits.
			// Detect it and fail fast with the upstream status instead.
			if probe, restore := peekBody(resp); IsQuotaExhaustion(probe) {
				restore()
				if cb != nil {
					cb.RecordFailure()
				}
				return resp, attempts
			}
			statusRetried = true
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			select {
			case <-req.Context().Done():
				if cb != nil {
					cb.RecordFailure()
				}
				return nil, attempts
			case <-time.After(statusRetryDelay):
			}
			continue
		}
		if cb != nil {
			if resp.StatusCode >= 500 || resp.StatusCode == 429 {
				cb.RecordFailure()
			} else {
				cb.RecordSuccess()
			}
		}
		return resp, attempts
	}
}

func (p *GatewayProxy) handleForwardRequest(w http.ResponseWriter, r *http.Request, user *entity.User, key *entity.APIKey, startTime time.Time, clientIP string) {
	// Read body for inspection
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		p.writeJSONError(w, http.StatusBadRequest, "Failed to read request body", "invalid_request_error")
		return
	}
	_ = r.Body.Close()

	var reqBodyMap map[string]interface{}
	_ = json.Unmarshal(bodyBytes, &reqBodyMap)

	// Normalize the stream flag for OpenAI chat-completions requests that
	// omit it. OpenAI semantics default `stream` to false, but 9router Core
	// treats an absent field differently: the upstream answer comes back
	// mislabeled as text/event-stream (a JSON body plus a trailing
	// "data: [DONE]"), and for combo models the core's empty-content peek
	// then misreads that body as an empty SSE stream, walks every fallback
	// candidate and returns a confusing 502 ("empty generation" wrapping a
	// 429). Sending an explicit `stream: false` upstream makes the core
	// return a clean application/json body, so non-streaming clients get
	// spec-compliant responses and combos succeed.
	bodyBytes = injectDefaultStreamFalse(bodyBytes, reqBodyMap)

	requestedModel := ""
	isStreamRequested := false
	if reqBodyMap != nil {
		if m, ok := reqBodyMap["model"].(string); ok {
			requestedModel = m
		}
		if s, ok := reqBodyMap["stream"].(bool); ok {
			isStreamRequested = s
		}
	}

	// Model Whitelist Check (for requests specifying a model)
	if requestedModel != "" {
		if !user.HasModelAccess(requestedModel) {
			allowedList := user.GetAllowedModels()
			duration := time.Since(startTime).Milliseconds()
			errMsg := fmt.Sprintf("Model '%s' is not allowed for your API key. Allowed models: %v", requestedModel, allowedList)
			p.writeJSONError(w, http.StatusForbidden, errMsg, "permission_denied")

			// Log unauthorized attempt
			_ = p.repo.CreateRequestLog(r.Context(), &entity.RequestLog{
				UserID:       user.ID,
				APIKeyID:     key.ID,
				Path:         r.URL.Path,
				Method:       r.Method,
				Model:        requestedModel,
				IsStream:     isStreamRequested,
				StatusCode:   http.StatusForbidden,
				DurationMs:   duration,
				ClientIP:     clientIP,
				RequestID:    requestIDFor(r),
				UserAgent:    r.UserAgent(),
				ErrorMessage: errMsg,
			})
			return
		}

		// Key-level Model Whitelist Check
		if key.AllowedModels != "" && key.AllowedModels != "[]" && key.AllowedModels != "[\"*\"]" {
			if !key.HasModelAccess(requestedModel) {
				keyAllowed := key.GetAllowedModels()
				duration := time.Since(startTime).Milliseconds()
				errMsg := fmt.Sprintf("Model '%s' is not allowed for this specific API key. Allowed key models: %v", requestedModel, keyAllowed)
				p.writeJSONError(w, http.StatusForbidden, errMsg, "permission_denied")

				_ = p.repo.CreateRequestLog(r.Context(), &entity.RequestLog{
					UserID:       user.ID,
					APIKeyID:     key.ID,
					Path:         r.URL.Path,
					Method:       r.Method,
					Model:        requestedModel,
					IsStream:     isStreamRequested,
					StatusCode:   http.StatusForbidden,
					DurationMs:   duration,
					ClientIP:     clientIP,
					RequestID:    requestIDFor(r),
					UserAgent:    r.UserAgent(),
					ErrorMessage: errMsg,
				})
				return
			}
		}
	}

	// Exact Response Cache Check (Non-streaming completions; bypassable via
	// Cache-Control: no-cache or X-No-Cache: 1 for fresh debugging)
	var cacheKey string
	bypassCache := r.Header.Get("X-No-Cache") == "1" || strings.Contains(r.Header.Get("Cache-Control"), "no-cache")
	if bypassCache {
		w.Header().Set("X-Cache", "BYPASS")
	}
	if !bypassCache && !isStreamRequested && reqBodyMap != nil && r.Method == http.MethodPost {
		temp := 0.7
		if t, ok := reqBodyMap["temperature"].(float64); ok {
			temp = t
		}
		cacheKey = p.cache.GenerateKey(requestedModel, reqBodyMap["messages"], temp)
		if cached, found := p.cache.Get(cacheKey); found {
			// CACHE HIT
			w.Header().Set("Content-Type", cached.ContentType)
			w.Header().Set("X-Cache", "HIT")
			w.WriteHeader(cached.StatusCode)
			_, _ = w.Write(cached.Body)

			p.recordKeyUse(r.Context(), key.ID, r)
			_ = p.repo.CreateRequestLog(r.Context(), &entity.RequestLog{
				UserID:     user.ID,
				APIKeyID:   key.ID,
				Path:       r.URL.Path,
				Method:     r.Method,
				Model:      requestedModel,
				IsStream:   false,
				StatusCode: cached.StatusCode,
				DurationMs: 1,
				ClientIP:   clientIP,
				RequestID:  requestIDFor(r),
				UserAgent:  r.UserAgent(),
			})
			return
		}
		// Cacheable request but no entry yet → miss is already counted inside Get()
	} else {
		// Streaming or non-cacheable → count as miss (no cache entry possible)
		p.cache.RecordMiss()
	}

	// Circuit Breaker check for upstream / model target
	targetBreaker := requestedModel
	if targetBreaker == "" {
		targetBreaker = "upstream:default"
	}
	cb := p.circuitBreakers.GetOrCreate(targetBreaker)
	if !cb.Allow() {
		p.writeJSONError(w, http.StatusServiceUnavailable, "Upstream circuit breaker is OPEN for '"+targetBreaker+"'. Request failed fast to prevent timeout latency.", "circuit_breaker_open")
		return
	}

	// Prepare outbound upstream request
	reqURI := r.URL.RequestURI()
	if strings.HasPrefix(reqURI, "/api/v1/") {
		reqURI = strings.TrimPrefix(reqURI, "/api")
	}
	upstreamURL := p.cfg.GetUpstreamURL() + reqURI
	upstreamReq, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, bytes.NewBuffer(bodyBytes))
	if err != nil {
		p.writeJSONError(w, http.StatusInternalServerError, "Failed to build upstream request", "gateway_error")
		return
	}

	// Copy headers, skipping hop-by-hop headers (RFC 7230 §6.1). Forwarding
	// the client's "Connection: close" upstream makes the core close the
	// socket after the response while the gateway's keep-alive pool still
	// reuses it, so every other request dies with an upstream 400.
	copyEndToEndHeaders(upstreamReq.Header, r.Header)
	// Inject Upstream Key
	authKey := key.Key
	if authKey == "" {
		authKey = p.cfg.GetUpstreamAPIKey()
	}
	upstreamReq.Header.Set("Authorization", "Bearer "+authKey)
	upstreamReq.Header.Set("X-Forwarded-For", clientIP)

	resp, attempts := p.doUpstreamWithRetry(upstreamReq, bodyBytes, cb)
	if attempts > 1 {
		w.Header().Set("X-Gateway-Retried", "1")
	}
	if resp == nil {
		duration := time.Since(startTime).Milliseconds()
		statusCode, errMsg := upstreamFailureOutcome(r.Context())
		if statusCode == http.StatusBadGateway {
			p.writeJSONError(w, http.StatusBadGateway, errMsg, "upstream_error")
		}

		_ = p.repo.CreateRequestLog(context.Background(), &entity.RequestLog{
			UserID:       user.ID,
			APIKeyID:     key.ID,
			Path:         r.URL.Path,
			Method:       r.Method,
			Model:        requestedModel,
			IsStream:     isStreamRequested,
			StatusCode:   statusCode,
			DurationMs:   duration,
			ClientIP:     clientIP,
			RequestID:    requestIDFor(r),
			UserAgent:    r.UserAgent(),
			ErrorMessage: errMsg,
		})
		return
	}
	defer resp.Body.Close()

	// Record measured upstream round-trip latency for cache analytics (miss path only)
	if requestedModel != "" {
		p.cache.RecordUpstreamLatency(requestedModel, time.Since(startTime).Milliseconds())
	}

	contentType := resp.Header.Get("Content-Type")
	isSSE := strings.Contains(contentType, "text/event-stream") || isStreamRequested

	if isSSE && resp.StatusCode == http.StatusOK {
		p.handleStreamingResponse(w, r, resp, user, key, requestedModel, startTime, clientIP, truncatePayload(bodyBytes, entity.MaxStoredRequestBody))
		return
	}

	// Non-streaming response
	p.handleNonStreamingResponse(w, r, resp, user, key, requestedModel, startTime, clientIP, len(bodyBytes), truncatePayload(bodyBytes, entity.MaxStoredRequestBody), cacheKey)
}

// upstreamFailureOutcome maps the request context state at the moment an
// upstream call returned no response onto the status code and message recorded
// in the request log. A client that hung up (or its own deadline fired) is NOT
// an upstream fault: logging it as 502 "connection error" hides the real cause
// and makes healthy upstreams look broken. context.Canceled maps to the
// conventional nginx-style 499, context.DeadlineExceeded to 504.
func upstreamFailureOutcome(ctx context.Context) (int, string) {
	if ctxErr := ctx.Err(); ctxErr != nil {
		if errors.Is(ctxErr, context.Canceled) {
			return 499, "Client closed request while waiting for upstream"
		}
		return http.StatusGatewayTimeout, "Upstream 9router timeout: " + ctxErr.Error()
	}
	return http.StatusBadGateway, "Upstream 9router connection error after retry"
}

func truncatePayload(b []byte, max int) string {
	if len(b) > max {
		return string(b[:max])
	}
	return string(b)
}

func (p *GatewayProxy) handleStreamingResponse(w http.ResponseWriter, r *http.Request, resp *http.Response, user *entity.User, key *entity.APIKey, model string, startTime time.Time, clientIP string, reqBody string) {
	flusher, isFlusher := w.(http.Flusher)
	if !isFlusher {
		http.Error(w, "Streaming unsupported!", http.StatusInternalServerError)
		return
	}

	// Copy relevant headers (end-to-end only; connection-scoped headers are
	// regenerated by the gateway below)
	copyEndToEndHeaders(w.Header(), resp.Header)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(resp.StatusCode)
	flusher.Flush()

	scanner := bufio.NewScanner(resp.Body)
	// Allow large tokens / lines up to 1MB
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	var promptTokens, completionTokens, totalTokens int
	var completionChars int
	var completionSB strings.Builder
	const maxCompletionCapture = 4096

	for scanner.Scan() {
		line := scanner.Bytes()
		// Forward chunk immediately to client
		_, _ = w.Write(line)
		_, _ = w.Write([]byte("\n"))
		flusher.Flush()

		lineStr := string(line)
		if strings.HasPrefix(lineStr, "data: ") {
			dataPayload := strings.TrimPrefix(lineStr, "data: ")
			if strings.TrimSpace(dataPayload) == "[DONE]" {
				continue
			}

			var chunk struct {
				Usage *struct {
					PromptTokens     int `json:"prompt_tokens"`
					CompletionTokens int `json:"completion_tokens"`
					TotalTokens      int `json:"total_tokens"`
				} `json:"usage"`
				Choices []struct {
					Delta struct {
						Content string `json:"content"`
					} `json:"delta"`
				} `json:"choices"`
			}

			if err := json.Unmarshal([]byte(dataPayload), &chunk); err == nil {
				if chunk.Usage != nil && chunk.Usage.TotalTokens > 0 {
					promptTokens = chunk.Usage.PromptTokens
					completionTokens = chunk.Usage.CompletionTokens
					totalTokens = chunk.Usage.TotalTokens
				}
				for _, c := range chunk.Choices {
					completionChars += len(c.Delta.Content)
					if completionSB.Len() < maxCompletionCapture {
						remain := maxCompletionCapture - completionSB.Len()
						s := c.Delta.Content
						if len(s) > remain {
							s = s[:remain]
						}
						completionSB.WriteString(s)
					}
				}
			}
		}
	}

	duration := time.Since(startTime).Milliseconds()

	// If upstream didn't send usage in SSE, estimate tokens
	if totalTokens == 0 {
		promptTokens = 50 // default base prompt estimate
		completionTokens = completionChars/4 + 1
		totalTokens = promptTokens + completionTokens
	}

	// Deduct tokens and log
	_ = p.repo.DeductTokens(context.Background(), user.ID, totalTokens)
	p.recordKeyUse(context.Background(), key.ID, r)
	_ = p.repo.UpdateKeyTokenUsage(context.Background(), key.ID, totalTokens)
	_ = p.repo.CreateRequestLog(context.Background(), &entity.RequestLog{
		UserID:           user.ID,
		APIKeyID:         key.ID,
		Path:             r.URL.Path,
		Method:           r.Method,
		Model:            model,
		IsStream:         true,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
		StatusCode:       resp.StatusCode,
		DurationMs:       duration,
		ClientIP:         clientIP,
		RequestID:        requestIDFor(r),
		UserAgent:        r.UserAgent(),
		RequestBody:      reqBody,
		ResponseText:     completionSB.String(),
	})
}

func (p *GatewayProxy) handleNonStreamingResponse(w http.ResponseWriter, r *http.Request, resp *http.Response, user *entity.User, key *entity.APIKey, model string, startTime time.Time, clientIP string, reqBodyLen int, reqBody string, cacheKey string) {
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		p.writeJSONError(w, http.StatusInternalServerError, "Failed to read upstream response", "gateway_error")
		return
	}

	duration := time.Since(startTime).Milliseconds()
	var promptTokens, completionTokens, totalTokens int

	if resp.StatusCode == http.StatusOK {
		var respMap struct {
			Usage *struct {
				PromptTokens     int `json:"prompt_tokens"`
				CompletionTokens int `json:"completion_tokens"`
				TotalTokens      int `json:"total_tokens"`
				InputTokens      int `json:"input_tokens"`  // Anthropic format
				OutputTokens     int `json:"output_tokens"` // Anthropic format
			} `json:"usage"`
		}
		if err := json.Unmarshal(respBytes, &respMap); err == nil && respMap.Usage != nil {
			if respMap.Usage.TotalTokens > 0 {
				promptTokens = respMap.Usage.PromptTokens
				completionTokens = respMap.Usage.CompletionTokens
				totalTokens = respMap.Usage.TotalTokens
			} else if respMap.Usage.InputTokens > 0 || respMap.Usage.OutputTokens > 0 {
				promptTokens = respMap.Usage.InputTokens
				completionTokens = respMap.Usage.OutputTokens
				totalTokens = promptTokens + completionTokens
			}
		}

		if totalTokens == 0 {
			promptTokens = reqBodyLen / 4
			completionTokens = len(respBytes) / 4
			totalTokens = promptTokens + completionTokens
		}

		// Deduct tokens
		_ = p.repo.DeductTokens(context.Background(), user.ID, totalTokens)
		p.recordKeyUse(context.Background(), key.ID, r)
		_ = p.repo.UpdateKeyTokenUsage(context.Background(), key.ID, totalTokens)

		// Save response to Exact Match Cache
		if cacheKey != "" && len(respBytes) > 0 {
			p.cache.Set(cacheKey, respBytes, resp.StatusCode, resp.Header.Get("Content-Type"), totalTokens, model, 15*time.Minute)
		}
	}

	// Copy headers (end-to-end only)
	copyEndToEndHeaders(w.Header(), resp.Header)

	// An upstream provider quota rejection often arrives wrapped in a 502 by
	// the core ("[429]: {...FreeUsageLimitError...}"). Forwarding that as a
	// 502 tells the client "bad gateway — retry immediately", which
	// hot-loops against an exhausted quota. Surface it as 429 + Retry-After so
	// the client backs off until the quota window resets.
	statusCode := resp.StatusCode
	if statusCode >= 500 && IsQuotaExhaustion(respBytes) {
		statusCode = http.StatusTooManyRequests
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(statusCode)
	_, _ = w.Write(respBytes)

	// Log request
	errMsg := ""
	if statusCode >= 400 {
		errMsg = fmt.Sprintf("Upstream returned HTTP %d", resp.StatusCode)
		if detail := extractUpstreamError(respBytes); detail != "" {
			errMsg += ": " + detail
		}
	}
	_ = p.repo.CreateRequestLog(context.Background(), &entity.RequestLog{
		UserID:           user.ID,
		APIKeyID:         key.ID,
		Path:             r.URL.Path,
		Method:           r.Method,
		Model:            model,
		IsStream:         false,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      totalTokens,
		StatusCode:       statusCode,
		DurationMs:       duration,
		ClientIP:         clientIP,
		RequestID:        requestIDFor(r),
		UserAgent:        r.UserAgent(),
		ErrorMessage:     errMsg,
		RequestBody:      reqBody,
		ResponseText:     extractCompletionText(respBytes),
	})
}

// injectDefaultStreamFalse returns the request body with an explicit
// `"stream": false` injected when the client omitted the field entirely on an
// OpenAI chat-completions request (detected by the presence of "messages").
// All other fields are preserved byte-for-byte via json.RawMessage, so no
// numeric fidelity is lost. Bodies that already carry a stream flag, are not
// chat requests, or are not valid JSON objects are returned unchanged.
func injectDefaultStreamFalse(bodyBytes []byte, reqBodyMap map[string]interface{}) []byte {
	if reqBodyMap == nil {
		return bodyBytes
	}
	if _, hasStream := reqBodyMap["stream"]; hasStream {
		return bodyBytes
	}
	if _, isChat := reqBodyMap["messages"]; !isChat {
		return bodyBytes
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(bodyBytes, &raw); err != nil {
		return bodyBytes
	}
	raw["stream"] = json.RawMessage("false")
	normalized, err := json.Marshal(raw)
	if err != nil {
		return bodyBytes
	}
	reqBodyMap["stream"] = false
	return normalized
}

// extractUpstreamError pulls the human-readable error message out of an upstream
// error body — {error:{message}}, {error:"..."}, {message:"..."} or plain text —
// so request logs keep the real cause (quota reset, model error) instead of a
// bare status code. Capped at 300 chars.
func extractUpstreamError(b []byte) string {
	var m struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(b, &m); err == nil {
		if len(m.Error) > 0 {
			var s string
			if json.Unmarshal(m.Error, &s) == nil && s != "" {
				return truncatePayload([]byte(s), 300)
			}
			var inner struct {
				Message string `json:"message"`
			}
			if json.Unmarshal(m.Error, &inner) == nil && inner.Message != "" {
				return truncatePayload([]byte(inner.Message), 300)
			}
		}
		if m.Message != "" {
			return truncatePayload([]byte(m.Message), 300)
		}
	}
	if len(b) == 0 {
		return ""
	}
	return truncatePayload(b, 300)
}

// extractCompletionText pulls the assistant text from a chat-completions
// response body for replay display, capped at 4KB.
func extractCompletionText(respBytes []byte) string {
	var m struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &m); err != nil || len(m.Choices) == 0 {
		return ""
	}
	text := m.Choices[0].Message.Content
	if text == "" {
		text = m.Choices[0].Message.ReasoningContent
	}
	if text == "" {
		text = m.Choices[0].Text
	}
	if len(text) > 4096 {
		return text[:4096]
	}
	return text
}

func (p *GatewayProxy) writeJSONError(w http.ResponseWriter, statusCode int, message, errType string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]interface{}{
			"message": message,
			"type":    errType,
			"code":    statusCode,
		},
	})
}

func extractAPIKey(r *http.Request) string {
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			return strings.TrimSpace(parts[1])
		}
		return strings.TrimSpace(authHeader)
	}
	if xKey := r.Header.Get("x-api-key"); xKey != "" {
		return strings.TrimSpace(xKey)
	}
	return ""
}

// GetClientIP extracts client IP address from various standard HTTP headers.
func GetClientIP(r *http.Request) string {
	if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
		return cfIP
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		ip := strings.TrimSpace(parts[0])
		if ip != "" {
			return ip
		}
	}
	if xrip := strings.TrimSpace(r.Header.Get("X-Real-IP")); xrip != "" {
		return xrip
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// GetClientGeo extracts Cloudflare geo headers. Returns empty struct when
// headers missing/invalid (local/private calls). Never block/geoip-lookup.
func GetClientGeo(r *http.Request) entity.APIKeyRecordGeo {
	country := strings.TrimSpace(r.Header.Get("CF-IPCountry"))
	if country == "" || country == "XX" || country == "T1" {
		return entity.APIKeyRecordGeo{}
	}
	if len(country) != 2 {
		return entity.APIKeyRecordGeo{}
	}
	var b strings.Builder
	for _, c := range country {
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') {
			b.WriteRune(c)
		} else {
			return entity.APIKeyRecordGeo{}
		}
	}
	cityRaw := r.Header.Get("CF-IPCity")
	city, _ := url.PathUnescape(cityRaw)
	city = strings.TrimSpace(city)
	region := strings.TrimSpace(r.Header.Get("CF-Region-Code"))
	return entity.APIKeyRecordGeo{Country: strings.ToUpper(b.String()), City: city, Region: region}
}

// recordKeyUse stamps IP + geo after successful proxy use. Geo only when present.
func (p *GatewayProxy) recordKeyUse(ctx context.Context, keyID string, r *http.Request) {
	_ = p.repo.UpdateKeyLastUsed(ctx, keyID, GetClientIP(r))
	if geo := GetClientGeo(r); geo.Country != "" {
		_ = p.repo.UpdateKeyRecordGeo(ctx, keyID, geo)
	}
}
