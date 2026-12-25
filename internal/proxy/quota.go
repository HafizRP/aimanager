// Package proxy implements the OpenAI/Anthropic-compatible reverse proxy gateway.
package proxy

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

// quotaExhaustionMarkers are lower-cased substrings that identify an upstream
// provider quota / usage-limit rejection. Upstream providers report this two
// ways: as a bare 429, or wrapped in a 502 (core prefixes the inner status,
// e.g. "[429]: {...FreeUsageLimitError...}").
//
// Such an error is PERMANENT for the current quota window — the limit does not
// reset in the 500 ms the gateway waits before its status retry. Retrying it
// only multiplies the latency the client sits through, so the gateway detects
// it and fails fast instead.
var quotaExhaustionMarkers = []string{
	"freeusagelimiterror",
	"insufficient_quota",
	"quota_exceeded",
	"quota exceeded",
	"usage limit reached",
	"free usage limit",
}

// maxQuotaProbeBytes caps how much of an upstream error body is inspected for
// quota markers. Provider error bodies are small; the cap keeps a pathological
// body from being buffered wholesale.
const maxQuotaProbeBytes = 8 << 10

// IsQuotaExhaustion reports whether an upstream error body signals a provider
// quota / usage limit rather than a transient failure.
func IsQuotaExhaustion(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	lower := strings.ToLower(string(body))
	for _, m := range quotaExhaustionMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

// restoredBody re-serves a consumed prefix followed by the unread remainder of
// the original body, and closes the original on Close.
type restoredBody struct {
	io.Reader
	closers []io.Closer
}

func (r *restoredBody) Close() error {
	var err error
	for _, c := range r.closers {
		if e := c.Close(); e != nil {
			err = e
		}
	}
	return err
}

// peekBody consumes up to maxQuotaProbeBytes from the response body for
// inspection and returns the consumed prefix plus a restore function that
// rebuilds the FULL body (prefix + unread remainder) so the caller can still
// forward it to the client verbatim.
func peekBody(resp *http.Response) ([]byte, func()) {
	if resp == nil || resp.Body == nil {
		return nil, func() {}
	}
	orig := resp.Body
	buf := make([]byte, maxQuotaProbeBytes)
	n, _ := io.ReadFull(orig, buf)
	probe := buf[:n]
	restore := func() {
		resp.Body = &restoredBody{
			Reader:  io.MultiReader(bytes.NewReader(probe), orig),
			closers: []io.Closer{orig},
		}
	}
	return probe, restore
}
