// Package ratelimit provides a small in-memory fixed-window limiter.
package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	start time.Time
	count int
}

// Limiter counts requests per key inside a fixed window.
type Limiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]*bucket
}

// New creates a limiter. A non-positive limit disables limiting.
func New(limit int, window time.Duration) *Limiter {
	if window <= 0 {
		window = time.Minute
	}
	return &Limiter{limit: limit, window: window, buckets: make(map[string]*bucket)}
}

// Allow records a hit and reports whether it is inside the limit.
func (l *Limiter) Allow(key string, now time.Time) (bool, int, time.Time) {
	if l == nil {
		return true, 0, now
	}
	if l.limit <= 0 {
		return true, 0, now.Add(l.window)
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 10000 {
		for k, b := range l.buckets {
			if now.Sub(b.start) >= l.window {
				delete(l.buckets, k)
			}
		}
	}
	b, ok := l.buckets[key]
	if !ok || now.Sub(b.start) >= l.window {
		b = &bucket{start: now}
		l.buckets[key] = b
	}
	b.count++
	remaining := l.limit - b.count
	if remaining < 0 {
		remaining = 0
	}
	return b.count <= l.limit, remaining, b.start.Add(l.window)
}
