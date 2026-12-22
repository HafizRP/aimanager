package proxy

import (
	"sync"
	"testing"
)

func TestConcurrencyLimiterUnlimited(t *testing.T) {
	c := NewConcurrencyLimiter()
	for i := 0; i < 5; i++ {
		release, ok := c.Acquire("k1", 0)
		if !ok {
			t.Fatalf("unlimited acquire %d rejected", i)
		}
		if c.InFlight("k1") != 0 {
			t.Fatalf("unlimited must not track, got %d", c.InFlight("k1"))
		}
		release()
	}
}

func TestConcurrencyLimiterCapAndRelease(t *testing.T) {
	c := NewConcurrencyLimiter()
	r1, ok1 := c.Acquire("k1", 2)
	r2, ok2 := c.Acquire("k1", 2)
	if !ok1 || !ok2 {
		t.Fatalf("first two acquires must pass: %v %v", ok1, ok2)
	}
	if _, ok := c.Acquire("k1", 2); ok {
		t.Fatal("third acquire over cap=2 must be rejected")
	}
	// Other keys unaffected.
	rOther, ok := c.Acquire("k2", 2)
	if !ok {
		t.Fatal("different key must not be blocked")
	}
	r1()
	r1() // idempotent release
	if got := c.InFlight("k1"); got != 1 {
		t.Fatalf("after double-release InFlight=%d want 1", got)
	}
	r3, ok := c.Acquire("k1", 2)
	if !ok {
		t.Fatal("acquire after release must pass")
	}
	r2()
	r3()
	rOther()
	if got := c.InFlight("k1"); got != 0 {
		t.Fatalf("all released InFlight=%d want 0", got)
	}
	if _, present := c.Snapshot()["k1"]; present {
		t.Fatal("empty entries must be removed from snapshot")
	}
}

func TestConcurrencyLimiterConcurrent(t *testing.T) {
	c := NewConcurrencyLimiter()
	const limit = 3
	const goroutines = 30
	var wg sync.WaitGroup
	var mu sync.Mutex
	current := 0
	peak := 0
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, ok := c.Acquire("hot", limit)
			if !ok {
				return
			}
			mu.Lock()
			current++
			if current > peak {
				peak = current
			}
			if current > limit {
				t.Errorf("concurrent holders %d exceeds limit %d", current, limit)
			}
			mu.Unlock()
			release()
			mu.Lock()
			current--
			mu.Unlock()
		}()
	}
	wg.Wait()
	if peak > limit {
		t.Fatalf("peak concurrent holders %d exceeds limit %d", peak, limit)
	}
	if got := c.InFlight("hot"); got != 0 {
		t.Fatalf("after drain InFlight=%d want 0", got)
	}
}
