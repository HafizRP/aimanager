package proxy

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestUpstreamFailureOutcome(t *testing.T) {
	t.Run("live context is an upstream fault", func(t *testing.T) {
		code, msg := upstreamFailureOutcome(context.Background())
		if code != http.StatusBadGateway {
			t.Fatalf("expected 502, got %d", code)
		}
		if msg != "Upstream 9router connection error after retry" {
			t.Fatalf("unexpected message %q", msg)
		}
	})

	t.Run("client disconnect logs 499 not 502", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		code, msg := upstreamFailureOutcome(ctx)
		if code != 499 {
			t.Fatalf("expected 499, got %d", code)
		}
		if msg != "Client closed request while waiting for upstream" {
			t.Fatalf("unexpected message %q", msg)
		}
	})

	t.Run("deadline exceeded logs 504", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		defer cancel()
		<-ctx.Done()
		code, msg := upstreamFailureOutcome(ctx)
		if code != http.StatusGatewayTimeout {
			t.Fatalf("expected 504, got %d", code)
		}
		if msg == "" || msg[:len("Upstream 9router timeout")] != "Upstream 9router timeout" {
			t.Fatalf("unexpected message %q", msg)
		}
	})
}
