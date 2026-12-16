package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterWindow(t *testing.T) {
	limiter := New(2, time.Minute)
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	ok, remaining, reset := limiter.Allow("a", now)
	if !ok || remaining != 1 || !reset.Equal(now.Add(time.Minute)) {
		t.Fatalf("first: ok=%v remaining=%d reset=%v", ok, remaining, reset)
	}
	ok, remaining, _ = limiter.Allow("a", now.Add(10*time.Second))
	if !ok || remaining != 0 {
		t.Fatalf("second: ok=%v remaining=%d", ok, remaining)
	}
	ok, remaining, _ = limiter.Allow("a", now.Add(20*time.Second))
	if ok || remaining != 0 {
		t.Fatalf("third should be limited: ok=%v remaining=%d", ok, remaining)
	}
	ok, remaining, _ = limiter.Allow("b", now.Add(20*time.Second))
	if !ok || remaining != 1 {
		t.Fatalf("other key must be independent: ok=%v remaining=%d", ok, remaining)
	}
	ok, remaining, _ = limiter.Allow("a", now.Add(61*time.Second))
	if !ok || remaining != 1 {
		t.Fatalf("window should reset: ok=%v remaining=%d", ok, remaining)
	}
}

func TestLimiterDisabled(t *testing.T) {
	limiter := New(0, time.Minute)
	if ok, _, _ := limiter.Allow("a", time.Now()); !ok {
		t.Fatal("zero limit must not block")
	}
	var nilLimiter *Limiter
	if ok, _, _ := nilLimiter.Allow("a", time.Now()); !ok {
		t.Fatal("nil limiter must not block")
	}
}
