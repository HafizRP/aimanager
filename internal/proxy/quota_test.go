package proxy

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"9router-gateway/internal/config"
)

// recordingReader is a minimal in-memory reader used to verify that peekBody
// reconstructs the original body byte-for-byte.
type recordingReader struct {
	data []byte
	pos  int
}

func (r *recordingReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func TestIsQuotaExhaustion(t *testing.T) {
	cases := []struct {
		name string
		body string
		want bool
	}{
		{
			name: "core wrapped 502 free usage limit",
			body: `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`,
			want: true,
		},
		{
			name: "bare 429 quota body",
			body: `{"error":{"message":"[429]: Free usage limit reached. Free models work in OpenCode"}}`,
			want: true,
		},
		{
			name: "insufficient quota",
			body: `{"error":{"type":"insufficient_quota","message":"You exceeded your current quota"}}`,
			want: true,
		},
		{
			name: "quota exceeded plain text",
			body: "quota exceeded for this account",
			want: true,
		},
		{
			name: "usage limit reached",
			body: "usage limit reached, try again later",
			want: true,
		},
		{
			name: "ordinary upstream error",
			body: `{"error":{"message":"model not found"}}`,
			want: false,
		},
		{
			name: "transient bad gateway",
			body: "upstream connection reset",
			want: false,
		},
		{
			name: "empty body",
			body: "",
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsQuotaExhaustion([]byte(tc.body)); got != tc.want {
				t.Fatalf("IsQuotaExhaustion(%q) = %v, want %v", tc.body, got, tc.want)
			}
		})
	}
}

// A provider quota rejection is permanent for the current quota window, so the
// gateway must NOT spend another full upstream round-trip retrying it.
func TestDoUpstreamWithRetry_SkipsRetryOnQuotaExhaustion(t *testing.T) {
	fastRetries(t)
	var hits int
	addr, stop := flakyListener(t, 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`)
	}))
	defer stop()

	p := NewGatewayProxy(&config.Config{}, nil)
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/chat/completions", nil)
	resp, attempts := p.doUpstreamWithRetry(req, []byte(`{}`), nil)
	if resp == nil {
		t.Fatal("expected a response for the quota rejection")
	}
	defer resp.Body.Close()
	if attempts != 1 {
		t.Fatalf("expected no retry on quota exhaustion, got %d attempts", attempts)
	}
	if hits != 1 {
		t.Fatalf("expected exactly 1 upstream hit, got %d", hits)
	}
}

// The upstream body must survive the peek/restore cycle intact so the client
// still receives the provider's original error message.
func TestDoUpstreamWithRetry_QuotaBodyPreserved(t *testing.T) {
	fastRetries(t)
	const payload = `{"type":"error","error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`
	addr, stop := flakyListener(t, 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, payload)
	}))
	defer stop()

	p := NewGatewayProxy(&config.Config{}, nil)
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/chat/completions", nil)
	resp, _ := p.doUpstreamWithRetry(req, []byte(`{}`), nil)
	if resp == nil {
		t.Fatal("expected a response")
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(got) != payload {
		t.Fatalf("body not preserved: got %q want %q", string(got), payload)
	}
}

// A non-quota retryable status must still be retried exactly once.
func TestDoUpstreamWithRetry_RetriesNonQuotaStatus(t *testing.T) {
	fastRetries(t)
	var hits int
	addr, stop := flakyListener(t, 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "booting")
	}))
	defer stop()

	p := NewGatewayProxy(&config.Config{}, nil)
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/chat/completions", nil)
	resp, attempts := p.doUpstreamWithRetry(req, []byte(`{}`), nil)
	if resp == nil {
		t.Fatal("expected a response")
	}
	defer resp.Body.Close()
	if attempts != 2 {
		t.Fatalf("expected 2 attempts for a non-quota 503, got %d", attempts)
	}
	if hits != 2 {
		t.Fatalf("expected 2 upstream hits, got %d", hits)
	}
}

// A quota rejection still counts as one upstream failure for the breaker so
// repeated quota exhaustion eventually trips it and fails requests fast.
func TestDoUpstreamWithRetry_QuotaRecordsOneBreakerFailure(t *testing.T) {
	fastRetries(t)
	addr, stop := flakyListener(t, 0, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, `{"error":{"type":"FreeUsageLimitError","message":"Free usage limit reached."}}`)
	}))
	defer stop()

	cb := NewCircuitBreaker(CircuitBreakerSettings{Name: "quota-breaker", FailureThreshold: 3})
	p := NewGatewayProxy(&config.Config{}, nil)
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/v1/chat/completions", nil)
	resp, _ := p.doUpstreamWithRetry(req, []byte(`{}`), cb)
	if resp == nil {
		t.Fatal("expected a response")
	}
	defer resp.Body.Close()
	if cb.Snapshot().ConsecutiveFailures != 1 {
		t.Fatalf("expected exactly 1 recorded failure, got %d", cb.Snapshot().ConsecutiveFailures)
	}
	if cb.State() != StateClosed {
		t.Fatalf("a single quota failure must not trip a threshold-3 breaker, got %s", cb.State())
	}
}

// peekBody must not lose bytes: the prefix plus the unread remainder has to
// reconstruct the original body exactly.
func TestPeekBody_RestoresFullBody(t *testing.T) {
	original := strings.Repeat("x", maxQuotaProbeBytes+512)
	rec := &recordingReader{data: []byte(original)}
	resp := &http.Response{Body: io.NopCloser(rec)}

	probe, restore := peekBody(resp)
	if len(probe) != maxQuotaProbeBytes {
		t.Fatalf("expected probe of %d bytes, got %d", maxQuotaProbeBytes, len(probe))
	}
	if IsQuotaExhaustion(probe) {
		t.Fatal("probe of a body with no quota markers must not be flagged")
	}
	restore()
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read restored body: %v", err)
	}
	if string(got) != original {
		t.Fatalf("restored body mismatch: got %d bytes want %d", len(got), len(original))
	}
}
