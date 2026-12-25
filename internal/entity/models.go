// Package entity defines the core domain entities of the gateway.
//
// These are the structures the business logic (internal/usecase) operates on.
// They hold no infrastructure concerns (no SQL, no HTTP) and can be
// serialized to JSON for the dashboard and API responses.
package entity

import (
	"encoding/json"
	"net"
	"strings"
	"time"
)

// User is an application account that can own API keys and consume tokens.
//
// TokenQuota of 0 means unlimited. AllowedModels is a JSON array string
// (or comma separated) of model IDs, "*" grants access to all models.
type User struct {
	ID              string     `json:"id"`
	Username        string     `json:"username"`
	Name            string     `json:"name"`
	PasswordHash    string     `json:"-"`
	Role            string     `json:"role"`        // "admin" or "user"
	TokenQuota      int64      `json:"token_quota"` // 0 = unlimited
	TokensUsed      int64      `json:"tokens_used"`
	DailyTokenQuota int64      `json:"daily_token_quota"` // WIB-day budget; 0 = unlimited
	AllowedModels   string     `json:"allowed_models"`    // JSON array string e.g. ["*"] or ["ag/gemini-3.8-flash-low"]
	RateLimitRPM    int        `json:"rate_limit_rpm"`
	RateLimitTPM    int64      `json:"rate_limit_tpm"`
	IsActive        bool       `json:"is_active"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	LastLoginAt     *time.Time `json:"last_login_at,omitempty"`

	// Virtual fields for UI
	KeyCount int `json:"key_count,omitempty"`
}

// IsAdmin reports whether the user has the admin role.
func (u *User) IsAdmin() bool {
	return u.Role == "admin" || u.Role == "superadmin"
}

// QuotaPercent returns the used quota ratio (0-100), clamped at 100.
func (u *User) QuotaPercent() float64 {
	if u.TokenQuota <= 0 {
		return 0
	}
	p := float64(u.TokensUsed) / float64(u.TokenQuota) * 100
	if p > 100 {
		return 100
	}
	return p
}

// GetAllowedModels returns the parsed allowed model list.
func (u *User) GetAllowedModels() []string {
	return ParseAllowedModels(u.AllowedModels)
}

// HasModelAccess reports whether a model is allowed for this user.
func (u *User) HasModelAccess(model string) bool {
	return IsModelAllowed(model, u.GetAllowedModels())
}

// APIKeyRecordGeo captures Cloudflare geo headers for a request.
type APIKeyRecordGeo struct {
	Country string
	City    string
	Region  string
}

// APIKey is a credential used to call the gateway proxy endpoints.
// It belongs to a single user and may be scoped to a subset of models
// and expire after ExpiresAt.
type APIKey struct {
	ID               string     `json:"id"`
	UserID           string     `json:"user_id"`
	Key              string     `json:"key"`
	Name             string     `json:"name"`
	AllowedModels    string     `json:"allowed_models"`    // Optional model scope
	AllowedEndpoints string     `json:"allowed_endpoints"` // Optional endpoint scope: JSON array of chat|models|messages|embeddings; empty = all
	AllowedIPs       string     `json:"allowed_ips"`       // Optional IP/CIDR whitelist (comma/newline-separated)
	RateLimitRPM     int        `json:"rate_limit_rpm"`
	MaxTokensLimit   int        `json:"max_tokens_limit"`        // Lifetime token budget; 0 = unlimited
	DailyTokenQuota  int        `json:"daily_token_quota"`       // WIB-day budget; 0 = unlimited
	MaxConcurrent    int        `json:"max_concurrent_requests"` // In-flight request cap; 0 = unlimited
	IsActive         bool       `json:"is_active"`
	CreatedAt        time.Time  `json:"created_at"`
	LastUsedAt       *time.Time `json:"last_used_at,omitempty"`
	LastUsedIP       string     `json:"last_used_ip,omitempty"`
	LastUsedCountry  string     `json:"last_used_country,omitempty"`
	LastUsedCity     string     `json:"last_used_city,omitempty"`
	LastUsedRegion   string     `json:"last_used_region,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`

	// Virtual fields for UI
	UserName   string `json:"user_name,omitempty"`
	TokenUsage int64  `json:"token_usage,omitempty"`
}

// IsExpired reports whether the key has passed its expiry.
func (k *APIKey) IsExpired() bool {
	if k == nil || k.ExpiresAt == nil {
		return false
	}
	return !k.ExpiresAt.IsZero() && time.Now().After(*k.ExpiresAt)
}

// IsIPAllowed checks if a client IP is permitted to use this key.
// Returns true if AllowedIPs is empty/unrestricted or if clientIP matches any allowed IP or CIDR subnet.
func (k *APIKey) IsIPAllowed(clientIP string) bool {
	if k == nil {
		return true
	}
	allowedList := strings.TrimSpace(k.AllowedIPs)
	if allowedList == "" {
		return true
	}
	rawIP := strings.TrimSpace(clientIP)
	if rawIP == "" {
		return false
	}
	// Strip port if present (e.g. "192.168.1.1:8080" or "[2001:db8::1]:8080")
	if host, _, err := net.SplitHostPort(rawIP); err == nil {
		rawIP = host
	}
	// Clean brackets from IPv6 (e.g. "[2001:db8::1]")
	rawIP = strings.Trim(rawIP, "[]")
	ip := net.ParseIP(rawIP)
	if ip == nil {
		return false
	}

	entries := strings.FieldsFunc(allowedList, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r' || r == ' ' || r == '	'
	})
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.Contains(entry, "/") {
			_, cidrNet, err := net.ParseCIDR(entry)
			if err == nil && cidrNet.Contains(ip) {
				return true
			}
		} else {
			allowedIP := net.ParseIP(strings.Trim(entry, "[]"))
			if allowedIP != nil && allowedIP.Equal(ip) {
				return true
			}
		}
	}
	return false
}

// GetAllowedModels returns the parsed allowed model list; nil means unrestricted.
func (k *APIKey) GetAllowedModels() []string {
	if strings.TrimSpace(k.AllowedModels) == "" {
		return nil
	}
	return ParseAllowedModels(k.AllowedModels)
}

// HasModelAccess reports whether a model is allowed for this key.
func (k *APIKey) HasModelAccess(model string) bool {
	allowed := k.GetAllowedModels()
	if len(allowed) == 0 {
		return true
	}
	return IsModelAllowed(model, allowed)
}

// Endpoint scope tokens used by AllowedEndpoints.
const (
	EndpointChat       = "chat"
	EndpointModels     = "models"
	EndpointMessages   = "messages"
	EndpointEmbeddings = "embeddings"
)

// GetAllowedEndpoints returns the parsed endpoint scope; nil/empty means unrestricted.
func (k *APIKey) GetAllowedEndpoints() []string {
	if k == nil || strings.TrimSpace(k.AllowedEndpoints) == "" {
		return nil
	}
	return ParseAllowedModels(k.AllowedEndpoints)
}

// HasEndpointAccess reports whether this key may call the given endpoint scope.
// endpoint is one of EndpointChat/EndpointModels/EndpointMessages/EndpointEmbeddings
// (or a raw request path, normalized via NormalizeEndpointScope).
func (k *APIKey) HasEndpointAccess(endpoint string) bool {
	if k == nil {
		return true
	}
	allowed := k.GetAllowedEndpoints()
	if len(allowed) == 0 {
		return true
	}
	return IsModelAllowed(NormalizeEndpointScope(endpoint), allowed)
}

// NormalizeEndpointScope maps a request path to its endpoint scope token.
// Unknown paths return "" (unrestricted callers of HasEndpointAccess treat
// empty scope input as allowed only when the key is unrestricted).
func NormalizeEndpointScope(path string) string {
	p := strings.TrimPrefix(strings.TrimSpace(path), "/api")
	switch {
	case strings.Contains(p, "/chat/completions"), strings.Contains(p, "/completions"), strings.Contains(p, "/responses"):
		return EndpointChat
	case strings.Contains(p, "/messages"):
		return EndpointMessages
	case strings.Contains(p, "/embeddings"):
		return EndpointEmbeddings
	case strings.Contains(p, "/models"):
		return EndpointModels
	default:
		return strings.TrimSpace(path)
	}
}

// IsEndpointScopeToken reports whether s is a recognized endpoint scope token.
func IsEndpointScopeToken(s string) bool {
	switch strings.TrimSpace(s) {
	case EndpointChat, EndpointModels, EndpointMessages, EndpointEmbeddings, "*":
		return true
	}
	return false
}

// RequestLog records a single proxied LLM request for usage tracking.
type RequestLog struct {
	ID               int64     `json:"id"`
	UserID           string    `json:"user_id"`
	APIKeyID         string    `json:"api_key_id"`
	Path             string    `json:"path"`
	Method           string    `json:"method"`
	Model            string    `json:"model"`
	IsStream         bool      `json:"is_stream"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	StatusCode       int       `json:"status_code"`
	DurationMs       int64     `json:"duration_ms"`
	ClientIP         string    `json:"client_ip"`
	UserAgent        string    `json:"user_agent,omitempty"`
	ErrorMessage     string    `json:"error_message,omitempty"`
	RequestID        string    `json:"request_id,omitempty"`
	RequestBody      string    `json:"request_body,omitempty"`
	ResponseText     string    `json:"response_text,omitempty"`
	CreatedAt        time.Time `json:"created_at"`

	// Virtual fields for UI
	UserName string `json:"user_name,omitempty"`
	KeyName  string `json:"key_name,omitempty"`
}

// DailyUsage aggregates token and request totals for one day.
type DailyUsage struct {
	Date        string `json:"date"`
	TotalTokens int64  `json:"total_tokens"`
	Requests    int64  `json:"requests"`
}

// TopUserStat ranks a user by token usage over a timeframe.
type TopUserStat struct {
	UserID     string `json:"user_id"`
	UserName   string `json:"user_name"`
	TokensUsed int64  `json:"tokens_used"`
	Requests   int64  `json:"requests"`
}

// TopModelStat ranks a model by request and token counts.
type TopModelStat struct {
	Model       string `json:"model"`
	Requests    int64  `json:"requests"`
	TotalTokens int64  `json:"total_tokens"`
}

// DashboardStats is the aggregate statistics payload for the dashboard.
type DashboardStats struct {
	TotalRequests  int64          `json:"total_requests"`
	TotalTokens    int64          `json:"total_tokens"`
	CostSavedUSD   float64        `json:"cost_saved_usd"`
	CostSavedIDR   int64          `json:"cost_saved_idr"`
	RTKTokensSaved int64          `json:"rtk_tokens_saved"`
	ActiveUsers    int64          `json:"active_users"`
	TotalUsers     int64          `json:"total_users"`
	ActiveKeys     int64          `json:"active_keys"`
	Timeframe      string         `json:"timeframe"`
	TimeframeVol   int64          `json:"timeframe_vol"`
	TimeframeReqs  int64          `json:"timeframe_reqs"`
	PeakTokens     int64          `json:"peak_tokens"`
	CandleSize     string         `json:"candle_size"`
	DailyUsage     []DailyUsage   `json:"daily_usage"`
	TopUsers       []TopUserStat  `json:"top_users"`
	TopModels      []TopModelStat `json:"top_models"`
	RecentLogs     []RequestLog   `json:"recent_logs"`

	// Latency SLO: overall p50/p95/p99 across all successful requests in the
	// window plus a per-model percentile breakdown (nearest-rank).
	LatencyP50Ms   int64              `json:"latency_p50_ms"`
	LatencyP95Ms   int64              `json:"latency_p95_ms"`
	LatencyP99Ms   int64              `json:"latency_p99_ms"`
	LatencySample  int64              `json:"latency_sample"`
	LatencyByModel []ModelLatencyStat `json:"latency_by_model"`
}

// CursorPageInfo carries pagination metadata for cursor-based log queries.
type CursorPageInfo struct {
	HasNext    bool   `json:"has_next"`
	HasPrev    bool   `json:"has_prev"`
	NextCursor string `json:"next_cursor"`
	PrevCursor string `json:"prev_cursor"`
	Limit      int    `json:"limit"`
	TotalCount int    `json:"total_count"`
}

// TokenPackage is a purchasable token bundle sold via Midtrans.
type TokenPackage struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Tokens      int64     `json:"tokens"`
	PriceIDR    int64     `json:"price_idr"`
	Description string    `json:"description"`
	IsPopular   bool      `json:"is_popular"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
}

// Transaction is a Midtrans payment record (order) for a token package.
type Transaction struct {
	ID           string     `json:"id"` // order_id
	UserID       string     `json:"user_id"`
	PackageID    string     `json:"package_id"`
	Tokens       int64      `json:"tokens"`
	AmountIDR    int64      `json:"amount_idr"`
	Status       string     `json:"status"` // "pending", "settlement", "expire", "cancel"
	PaymentType  string     `json:"payment_type"`
	SnapToken    string     `json:"snap_token"`
	SnapURL      string     `json:"snap_url"`
	MidtransTxID string     `json:"midtrans_tx_id"`
	CreatedAt    time.Time  `json:"created_at"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`

	// Virtual UI fields
	UserName string `json:"user_name,omitempty"`
}

// ParseAllowedModels parses a JSON array or comma-separated string of allowed entity.
func ParseAllowedModels(raw string) []string {
	var list []string
	if strings.TrimSpace(raw) == "" {
		return []string{"*"}
	}
	if err := json.Unmarshal([]byte(raw), &list); err == nil {
		return list
	}
	parts := strings.Split(raw, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return []string{"*"}
	}
	return list
}

// HasWildcard returns true if the list of allowed models contains "*".
func HasWildcard(list []string) bool {
	for _, m := range list {
		if strings.TrimSpace(m) == "*" {
			return true
		}
	}
	return false
}

// IsModelAllowed checks whether a requested model matches the allowed models list.
func IsModelAllowed(requested string, allowedList []string) bool {
	for _, a := range allowedList {
		if a == "*" || strings.EqualFold(a, requested) {
			return true
		}
	}
	return false
}

// SecurityEvent is one anomaly/self-heal/budget finding for the radar page.
type SecurityEvent struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"` // error_spike | usage_spike | new_ip | budget_cutoff | self_heal
	UserID    string    `json:"user_id"`
	APIKeyID  string    `json:"api_key_id"`
	Detail    string    `json:"detail"`
	Action    string    `json:"action"`
	CreatedAt time.Time `json:"created_at"`
}

// LoginAudit records a login attempt (success, failure, suspended, rate-limited) for audit trails.
type LoginAudit struct {
	ID        int64     `json:"id"`
	UserID    *string   `json:"user_id,omitempty"`
	Username  string    `json:"username"`
	IP        string    `json:"ip"`
	UserAgent string    `json:"user_agent,omitempty"`
	Status    string    `json:"status"` // "success", "failed", "suspended", "rate_limited"
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`

	// Virtual fields for UI
	UserName string `json:"user_name,omitempty"`
}

// Session is a server-side web UI session row. ID is an opaque hash of the
// session token (the raw token is never exposed to templates or APIs).
type Session struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id,omitempty"`
	IP         string     `json:"ip"`
	UserAgent  string     `json:"user_agent,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastSeenAt *time.Time `json:"last_seen_at,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	IsCurrent  bool       `json:"is_current"`
}

// KeyStatsSummary aggregates high-level performance and usage metrics for an API key.
type KeyStatsSummary struct {
	TotalRequests         int     `json:"total_requests"`
	SuccessRequests       int     `json:"success_requests"`
	FailedRequests        int     `json:"failed_requests"`
	SuccessRate           float64 `json:"success_rate"`
	TotalPromptTokens     int64   `json:"total_prompt_tokens"`
	TotalCompletionTokens int64   `json:"total_completion_tokens"`
	TotalTokens           int64   `json:"total_tokens"`
	AvgLatencyMs          float64 `json:"avg_latency_ms"`
	EstimatedCostUSD      float64 `json:"estimated_cost_usd"`
}

// HourlyUsagePoint represents token and request volume in a specific 1-hour window.
type HourlyUsagePoint struct {
	HourLabel string `json:"hour_label"` // e.g. "14:00"
	Tokens    int64  `json:"tokens"`
	Requests  int    `json:"requests"`
	Errors    int    `json:"errors"`
}

// KeyModelUsage represents usage metrics for a specific model called by a key.
type KeyModelUsage struct {
	Model      string  `json:"model"`
	Requests   int     `json:"requests"`
	Tokens     int64   `json:"tokens"`
	Percentage float64 `json:"percentage"`
}

// ModelLatencyStat holds latency percentiles for one model over the active window.
// Percentiles are computed with nearest-rank over successful (status < 400) requests
// that recorded a non-zero duration, so slow failures never inflate the SLO numbers.
type ModelLatencyStat struct {
	Model    string `json:"model"`
	Requests int64  `json:"requests"`
	P50Ms    int64  `json:"p50_ms"`
	P95Ms    int64  `json:"p95_ms"`
	P99Ms    int64  `json:"p99_ms"`
	MaxMs    int64  `json:"max_ms"`
}

// SLOGrade maps the p95 latency onto a coarse reliability grade:
// fast (< 5s), ok (< 15s), slow (< 30s), bad (>= 30s).
func (m ModelLatencyStat) SLOGrade() string {
	switch {
	case m.P95Ms == 0:
		return "unknown"
	case m.P95Ms < 5000:
		return "fast"
	case m.P95Ms < 15000:
		return "ok"
	case m.P95Ms < 30000:
		return "slow"
	default:
		return "bad"
	}
}

// KeyRecentRequest captures recent request entries for key detail inspection.
type KeyRecentRequest struct {
	ID           int64  `json:"id"`
	Path         string `json:"path"`
	Method       string `json:"method"`
	Model        string `json:"model"`
	IsStream     bool   `json:"is_stream"`
	TotalTokens  int    `json:"total_tokens"`
	StatusCode   int    `json:"status_code"`
	DurationMs   int64  `json:"duration_ms"`
	ClientIP     string `json:"client_ip"`
	ErrorMessage string `json:"error_message,omitempty"`
	CreatedAt    string `json:"created_at"`
}

// Skill represents a reusable agent skill stored in the registry.
// The Content field holds the raw SKILL.md file body.
type Skill struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Tags        string    `json:"tags"`    // comma-separated
	Content     string    `json:"content"` // raw SKILL.md text
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// TagList returns the tags split into a slice.
func (s *Skill) TagList() []string {
	if s.Tags == "" {
		return nil
	}
	parts := strings.Split(s.Tags, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// KeyStatsResponse encapsulates full analytics and breakdown data for a single API key.
type KeyStatsResponse struct {
	Key            APIKey             `json:"key"`
	Summary        KeyStatsSummary    `json:"summary"`
	HourlyUsage    []HourlyUsagePoint `json:"hourly_usage"`
	TopModels      []KeyModelUsage    `json:"top_models"`
	RecentRequests []KeyRecentRequest `json:"recent_requests"`
}

// MaxStoredRequestBody caps request_body stored per log. System prompts are ~8KB,
// so a small cap drops the user message and makes the stored prompt unreadable.
const MaxStoredRequestBody = 65536
