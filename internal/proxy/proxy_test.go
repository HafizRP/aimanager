package proxy

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9router-gateway/internal/config"
	"9router-gateway/internal/entity"
	"9router-gateway/internal/upstream"
)

func TestParseAllowedModels(t *testing.T) {
	// Empty string -> wildcard
	list1 := entity.ParseAllowedModels("")
	if len(list1) != 1 || list1[0] != "*" {
		t.Errorf("expected ['*'], got %v", list1)
	}

	// JSON array
	list2 := entity.ParseAllowedModels(`["ag/gemini-3.8-flash", "main"]`)
	if len(list2) != 2 || list2[0] != "ag/gemini-3.8-flash" || list2[1] != "main" {
		t.Errorf("unexpected json array parse: %v", list2)
	}

	// Comma separated
	list3 := entity.ParseAllowedModels("gpt-4o, claude-3-5-sonnet")
	if len(list3) != 2 || list3[0] != "gpt-4o" || list3[1] != "claude-3-5-sonnet" {
		t.Errorf("unexpected comma-separated parse: %v", list3)
	}
}

func TestGetClientGeo(t *testing.T) {
	// valid CF headers
	r1 := httptest.NewRequest(http.MethodGet, "/v1/chat", nil)
	r1.Header.Set("CF-IPCountry", "id")
	r1.Header.Set("CF-IPCity", "Jakarta")
	r1.Header.Set("CF-Region-Code", "JK")
	g1 := GetClientGeo(r1)
	if g1.Country != "ID" || g1.City != "Jakarta" || g1.Region != "JK" {
		t.Errorf("expected ID/Jakarta/JK, got %+v", g1)
	}
	// XX sentinel -> empty
	r2 := httptest.NewRequest(http.MethodGet, "/v1/chat", nil)
	r2.Header.Set("CF-IPCountry", "XX")
	if g2 := GetClientGeo(r2); g2.Country != "" {
		t.Errorf("expected empty for XX, got %+v", g2)
	}
	// missing headers -> empty
	r3 := httptest.NewRequest(http.MethodGet, "/v1/chat", nil)
	if g3 := GetClientGeo(r3); g3.Country != "" {
		t.Errorf("expected empty for missing, got %+v", g3)
	}
	// invalid country length -> empty
	r4 := httptest.NewRequest(http.MethodGet, "/v1/chat", nil)
	r4.Header.Set("CF-IPCountry", "IDN")
	if g4 := GetClientGeo(r4); g4.Country != "" {
		t.Errorf("expected empty for invalid length, got %+v", g4)
	}
	// URL-encoded city decoded
	r5 := httptest.NewRequest(http.MethodGet, "/v1/chat", nil)
	r5.Header.Set("CF-IPCountry", "US")
	r5.Header.Set("CF-IPCity", "San%20Francisco")
	if g5 := GetClientGeo(r5); g5.City != "San Francisco" {
		t.Errorf("expected decoded city, got %q", g5.City)
	}
}

func TestHasWildcard(t *testing.T) {
	if !entity.HasWildcard([]string{"*"}) {
		t.Error("expected wildcard true for ['*']")
	}
	if !entity.HasWildcard([]string{"model-a", "*", "model-b"}) {
		t.Error("expected wildcard true when '*' is in slice")
	}
	if entity.HasWildcard([]string{"model-a", "model-b"}) {
		t.Error("expected wildcard false when '*' is not in slice")
	}
}

func TestAPIKey_HasEndpointAccess(t *testing.T) {
	// Unrestricted: empty scope allows everything.
	kAll := &entity.APIKey{}
	for _, p := range []string{"/v1/chat/completions", "/v1/models", "/v1/messages", "/v1/embeddings", "/api/v1/chat/completions"} {
		if !kAll.HasEndpointAccess(p) {
			t.Errorf("unrestricted key should allow %s", p)
		}
	}

	// Scoped to chat + models only.
	kScoped := &entity.APIKey{AllowedEndpoints: `["chat","models"]`}
	for _, p := range []string{"/v1/chat/completions", "/v1/models", "/api/v1/models", "chat"} {
		if !kScoped.HasEndpointAccess(p) {
			t.Errorf("chat/models-scoped key should allow %s", p)
		}
	}
	for _, p := range []string{"/v1/messages", "/v1/embeddings", "/v1/responses"} {
		if p != "/v1/responses" && kScoped.HasEndpointAccess(p) {
			t.Errorf("chat/models-scoped key should block %s", p)
		}
	}
	// /responses normalizes to chat.
	if !kScoped.HasEndpointAccess("/v1/responses") {
		t.Error("chat-scoped key should allow /v1/responses (chat scope)")
	}

	// Case-insensitive tokens.
	kUpper := &entity.APIKey{AllowedEndpoints: `["CHAT"]`}
	if !kUpper.HasEndpointAccess("/v1/chat/completions") {
		t.Error("uppercase CHAT scope should allow chat")
	}

	// Normalize + token helpers.
	if got := entity.NormalizeEndpointScope("/api/v1/messages"); got != entity.EndpointMessages {
		t.Errorf("NormalizeEndpointScope messages = %q", got)
	}
	if !entity.IsEndpointScopeToken("embeddings") || entity.IsEndpointScopeToken("bogus") {
		t.Error("IsEndpointScopeToken mismatch")
	}
}

func TestExtractAPIKey(t *testing.T) {
	// 1. Authorization: Bearer
	req1 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req1.Header.Set("Authorization", "Bearer sk-gw-test-12345")
	if key := extractAPIKey(req1); key != "sk-gw-test-12345" {
		t.Errorf("expected 'sk-gw-test-12345', got '%s'", key)
	}

	// 2. Authorization: Raw key
	req2 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req2.Header.Set("Authorization", "sk-gw-raw-key")
	if key := extractAPIKey(req2); key != "sk-gw-raw-key" {
		t.Errorf("expected 'sk-gw-raw-key', got '%s'", key)
	}

	// 3. x-api-key header
	req3 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	req3.Header.Set("x-api-key", "sk-gw-header-key")
	if key := extractAPIKey(req3); key != "sk-gw-header-key" {
		t.Errorf("expected 'sk-gw-header-key', got '%s'", key)
	}

	// 4. Missing
	req4 := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	if key := extractAPIKey(req4); key != "" {
		t.Errorf("expected empty key, got '%s'", key)
	}
}

func TestGetClientIP(t *testing.T) {
	// CF-Connecting-IP priority
	req0 := httptest.NewRequest(http.MethodGet, "/", nil)
	req0.Header.Set("CF-Connecting-IP", "203.0.113.195")
	if ip := GetClientIP(req0); ip != "203.0.113.195" {
		t.Errorf("expected '203.0.113.195', got '%s'", ip)
	}

	// X-Forwarded-For
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	req1.Header.Set("X-Forwarded-For", "203.0.113.195, 70.41.3.18")
	if ip := GetClientIP(req1); ip != "203.0.113.195" {
		t.Errorf("expected '203.0.113.195', got '%s'", ip)
	}

	// X-Real-IP
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("X-Real-IP", "198.51.100.1")
	if ip := GetClientIP(req2); ip != "198.51.100.1" {
		t.Errorf("expected '198.51.100.1', got '%s'", ip)
	}

	// IPv6 Host:Port
	req3 := httptest.NewRequest(http.MethodGet, "/", nil)
	req3.RemoteAddr = "[2001:db8::1]:8080"
	if ip := GetClientIP(req3); ip != "2001:db8::1" {
		t.Errorf("expected '2001:db8::1', got '%s'", ip)
	}
}

func TestRateLimiter(t *testing.T) {
	rl := NewRateLimiter()

	// Limit 3 RPM
	id := "test-client-1"
	for i := 0; i < 3; i++ {
		allowed, _ := rl.Allow(id, 3, 0, 0)
		if !allowed {
			t.Fatalf("expected request %d to be allowed", i+1)
		}
	}

	// 4th request should be rejected
	allowed, msg := rl.Allow(id, 3, 0, 0)
	if allowed {
		t.Fatalf("expected 4th request to exceed RPM limit")
	}
	if msg == "" {
		t.Fatalf("expected rate limit error message")
	}

	// TPM limit test
	idTPM := "test-client-tpm"
	allowed, _ = rl.Allow(idTPM, 0, 1000, 600)
	if !allowed {
		t.Fatalf("expected first request with 600 tokens to be allowed")
	}

	allowed, _ = rl.Allow(idTPM, 0, 1000, 500)
	if allowed {
		t.Fatalf("expected second request with 500 tokens (total 1100) to be rejected by TPM limit")
	}
}

func TestResponseCache(t *testing.T) {
	rc := NewResponseCache()

	key := rc.GenerateKey("model-a", "hello world", 0.7)
	if key == "" {
		t.Fatalf("expected non-empty cache key")
	}

	// Miss
	if _, found := rc.Get(key); found {
		t.Fatalf("expected cache miss initially")
	}

	// Set & Hit
	body := []byte(`{"id":"chatcmpl-123","choices":[{"message":{"content":"Hi"}}]}`)
	rc.Set(key, body, 200, "application/json", 15, "model-a", 100*time.Millisecond)

	cached, found := rc.Get(key)
	if !found {
		t.Fatalf("expected cache hit after Set")
	}
	if string(cached.Body) != string(body) {
		t.Fatalf("cached body mismatch")
	}
	if cached.TotalTokens != 15 {
		t.Fatalf("cached tokens mismatch: %d", cached.TotalTokens)
	}

	// Expiration
	time.Sleep(120 * time.Millisecond)
	if _, found := rc.Get(key); found {
		t.Fatalf("expected cache item to be expired")
	}
}

func TestAPIKey_IsExpired(t *testing.T) {
	now := time.Now()

	// Nil ExpiresAt → never expires
	k1 := &entity.APIKey{}
	if k1.IsExpired() {
		t.Error("expected nil ExpiresAt to not be expired")
	}

	// Future expiry → not expired
	future := now.Add(24 * time.Hour)
	k2 := &entity.APIKey{ExpiresAt: &future}
	if k2.IsExpired() {
		t.Error("expected future expiry to not be expired")
	}

	// Past expiry → expired
	past := now.Add(-1 * time.Hour)
	k3 := &entity.APIKey{ExpiresAt: &past}
	if !k3.IsExpired() {
		t.Error("expected past expiry to be expired")
	}

	// Precisely now (with some buffer) → expired
	justNow := now.Add(-1 * time.Millisecond)
	k4 := &entity.APIKey{ExpiresAt: &justNow}
	if !k4.IsExpired() {
		t.Error("expected past-ish expiry to be expired")
	}
}

func TestGatewayProxy_MockCoreClient_GetModels(t *testing.T) {
	cfg := &config.Config{UpstreamURL: "http://127.0.0.1:20128"}
	p := NewGatewayProxy(cfg, nil)

	mockClient := &upstream.MockCoreClient{
		GetMergedModelsFunc: func(ctx context.Context) (string, []map[string]interface{}, error) {
			return "list", []map[string]interface{}{
				{"id": "ag/gemini-3.8-flash", "object": "model", "owned_by": "antigravity"},
				{"id": "oc/contributor-model", "object": "model", "owned_by": "opencode"},
				{"id": "claude-sonnet-4-6", "object": "model", "owned_by": "anthropic"},
			}, nil
		},
	}
	p.SetCoreClient(mockClient)

	// User only allowed "ag/gemini-3.8-flash"
	user := &entity.User{
		AllowedModels: `["ag/gemini-3.8-flash"]`,
		Role:          "user",
	}
	key := &entity.APIKey{
		Key: "sk-gw-test",
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	w := httptest.NewRecorder()

	p.handleGetModels(w, req, user, key)

	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}

	var resp struct {
		Object string                   `json:"object"`
		Data   []map[string]interface{} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}

	if len(resp.Data) != 1 {
		t.Fatalf("expected 1 filtered model, got %d", len(resp.Data))
	}
	if resp.Data[0]["id"] != "ag/gemini-3.8-flash" {
		t.Errorf("expected model 'ag/gemini-3.8-flash', got '%v'", resp.Data[0]["id"])
	}
}

func TestCopyEndToEndHeaders(t *testing.T) {
	src := http.Header{
		"Content-Type":     {"application/json"},
		"Connection":       {"close"},
		"Keep-Alive":       {"timeout=5"},
		"Transfer-Encoding": {"chunked"},
		"Upgrade":          {"h2c"},
		"Proxy-Connection": {"keep-alive"},
		"Authorization":    {"Bearer test"},
	}
	dst := http.Header{}
	copyEndToEndHeaders(dst, src)

	for _, dropped := range []string{"Connection", "Keep-Alive", "Transfer-Encoding", "Upgrade", "Proxy-Connection"} {
		if got := dst.Get(dropped); got != "" {
			t.Errorf("hop-by-hop header %q leaked upstream: %q", dropped, got)
		}
	}
	for _, kept := range []string{"Content-Type", "Authorization"} {
		if got := dst.Get(kept); got == "" {
			t.Errorf("end-to-end header %q was dropped", kept)
		}
	}
}

func TestAPIKey_IsIPAllowed(t *testing.T) {
	// Nil key -> allowed
	var nilKey *entity.APIKey
	if !nilKey.IsIPAllowed("127.0.0.1") {
		t.Error("nil key should allow all IPs")
	}

	// Empty AllowedIPs -> allows all
	kEmpty := &entity.APIKey{AllowedIPs: ""}
	if !kEmpty.IsIPAllowed("192.168.1.50") {
		t.Error("empty AllowedIPs should allow any IP")
	}

	// Single exact IPv4
	kSingle := &entity.APIKey{AllowedIPs: "192.168.1.10"}
	if !kSingle.IsIPAllowed("192.168.1.10") {
		t.Error("expected exact IP match to be allowed")
	}
	if !kSingle.IsIPAllowed("192.168.1.10:8080") {
		t.Error("expected exact IP with port to be allowed")
	}
	if kSingle.IsIPAllowed("192.168.1.11") {
		t.Error("expected non-matching IP to be blocked")
	}

	// Multiple IPs with comma and whitespace
	kMulti := &entity.APIKey{AllowedIPs: "127.0.0.1, 192.168.1.100, 10.0.0.5"}
	if !kMulti.IsIPAllowed("127.0.0.1") || !kMulti.IsIPAllowed("192.168.1.100") || !kMulti.IsIPAllowed("10.0.0.5") {
		t.Error("expected all listed IPs to be allowed")
	}
	if kMulti.IsIPAllowed("10.0.0.6") {
		t.Error("expected unlisted IP to be blocked")
	}

	// CIDR block (IPv4)
	kCIDR := &entity.APIKey{AllowedIPs: "10.0.0.0/24, 192.168.0.0/16"}
	if !kCIDR.IsIPAllowed("10.0.0.1") || !kCIDR.IsIPAllowed("10.0.0.254") {
		t.Error("expected IP inside 10.0.0.0/24 to be allowed")
	}
	if !kCIDR.IsIPAllowed("192.168.10.20") {
		t.Error("expected IP inside 192.168.0.0/16 to be allowed")
	}
	if kCIDR.IsIPAllowed("10.0.1.1") {
		t.Error("expected IP outside CIDR to be blocked")
	}

	// IPv6 exact & CIDR
	kIPv6 := &entity.APIKey{AllowedIPs: "2001:db8::1, 2001:db8:abcd::/48"}
	if !kIPv6.IsIPAllowed("2001:db8::1") {
		t.Error("expected exact IPv6 match")
	}
	if !kIPv6.IsIPAllowed("[2001:db8::1]:443") {
		t.Error("expected exact IPv6 with port and brackets")
	}
	if !kIPv6.IsIPAllowed("2001:db8:abcd:1234::1") {
		t.Error("expected IPv6 inside CIDR to be allowed")
	}
	if kIPv6.IsIPAllowed("2001:db8:ffff::1") {
		t.Error("expected IPv6 outside CIDR to be blocked")
	}

	// Invalid inputs
	if kCIDR.IsIPAllowed("") {
		t.Error("empty client IP should be blocked when restrictions exist")
	}
	if kCIDR.IsIPAllowed("invalid-ip-string") {
		t.Error("invalid client IP should be blocked")
	}
}

func TestExtractUpstreamError(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"nested message", `{"error":{"message":"[codex/gpt-6-luna] [429]: usage limit reached (reset after 30m)","type":"x"}}`, "[codex/gpt-6-luna] [429]: usage limit reached (reset after 30m)"},
		{"string error", `{"error":"API key required for remote API access"}`, "API key required for remote API access"},
		{"top message", `{"message":"model overloaded"}`, "model overloaded"},
		{"plain text", `upstream unavailable`, "upstream unavailable"},
		{"empty", ``, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractUpstreamError([]byte(tc.body)); got != tc.want {
				t.Errorf("extractUpstreamError(%q) = %q, want %q", tc.body, got, tc.want)
			}
		})
	}
}

func TestExtractUpstreamErrorTruncates(t *testing.T) {
	body := `{"error":{"message":"` + strings.Repeat("x", 1000) + `"}}`
	if got := extractUpstreamError([]byte(body)); len(got) != 300 {
		t.Errorf("expected 300-char cap, got %d", len(got))
	}
}

func TestApiRouteNormalization(t *testing.T) {
	reqPath := "/api/v1/chat/completions?stream=true"
	reqURI := reqPath
	if len(reqURI) >= 8 && reqURI[:8] == "/api/v1/" {
		reqURI = reqURI[4:]
	}
	if reqURI != "/v1/chat/completions?stream=true" {
		t.Errorf("expected normalized URI '/v1/chat/completions?stream=true', got %s", reqURI)
	}

	rawPath := "/api/v1/models"
	cleanPath := rawPath
	if len(cleanPath) >= 4 && cleanPath[:4] == "/api" {
		cleanPath = cleanPath[4:]
	}
	if cleanPath != "/v1/models" {
		t.Errorf("expected cleanPath '/v1/models', got %s", cleanPath)
	}
}
