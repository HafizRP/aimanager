// Package proxy implements the OpenAI/Anthropic-compatible reverse proxy gateway.
package proxy

import "sync"

// ConcurrencyLimiter tracks in-flight requests per API key and enforces an
// optional per-key cap (0 = unlimited). Acquire returns a release func;
// callers MUST invoke it exactly once (defer) after the slot is taken.
type ConcurrencyLimiter struct {
	mu       sync.Mutex
	inflight map[string]int
}

// NewConcurrencyLimiter builds an empty limiter.
func NewConcurrencyLimiter() *ConcurrencyLimiter {
	return &ConcurrencyLimiter{inflight: make(map[string]int)}
}

// Acquire tries to take one slot for keyID under limit (limit <= 0 = unlimited,
// always grants). Returns (release, true) on success; (nil, false) when the
// key already has limit in-flight requests.
func (c *ConcurrencyLimiter) Acquire(keyID string, limit int) (func(), bool) {
	if c == nil || limit <= 0 || keyID == "" {
		return func() {}, true
	}
	c.mu.Lock()
	if c.inflight[keyID] >= limit {
		c.mu.Unlock()
		return nil, false
	}
	c.inflight[keyID]++
	c.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			c.mu.Lock()
			if n := c.inflight[keyID]; n <= 1 {
				delete(c.inflight, keyID)
			} else {
				c.inflight[keyID] = n - 1
			}
			c.mu.Unlock()
		})
	}
	return release, true
}

// InFlight returns the current in-flight count for keyID (observability/tests).
func (c *ConcurrencyLimiter) InFlight(keyID string) int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inflight[keyID]
}

// Snapshot returns a copy of all in-flight counts (observability).
func (c *ConcurrencyLimiter) Snapshot() map[string]int {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.inflight))
	for k, v := range c.inflight {
		out[k] = v
	}
	return out
}
