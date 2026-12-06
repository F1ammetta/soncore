package opensubsonic

import (
	"context"
	"strings"
	"sync"
	"time"
)

// loginLimiter bounds failed web-login attempts per (client IP, username) and
// caps concurrent Argon2id work. Argon2id at 64 MiB per attempt is deliberately
// expensive; without a cap a handful of unauthenticated requests can exhaust
// memory on the N150.
type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]attemptWindow
	max     int
	window  time.Duration
	sem     chan struct{}
	now     func() time.Time
}

type attemptWindow struct {
	fails int
	until time.Time
}

func newLoginLimiter(max int, window time.Duration, concurrency int) *loginLimiter {
	if max <= 0 {
		max = 5
	}
	if window <= 0 {
		window = 15 * time.Minute
	}
	if concurrency <= 0 {
		concurrency = 2
	}
	return &loginLimiter{
		entries: map[string]attemptWindow{},
		max:     max,
		window:  window,
		sem:     make(chan struct{}, concurrency),
		now:     time.Now,
	}
}

// allow reports whether an attempt may proceed and, when blocked, how long the
// caller should wait. The key is (ip, lowercased username).
func (l *loginLimiter) allow(key string) (time.Duration, bool) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return 0, true
	}
	if now.After(e.until) {
		delete(l.entries, key)
		return 0, true
	}
	if e.fails >= l.max {
		return e.until.Sub(now), false
	}
	return 0, true
}

// fail records a failed attempt and starts a fresh window when the previous one
// expired.
func (l *loginLimiter) fail(key string) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok || now.After(e.until) {
		e = attemptWindow{until: now.Add(l.window)}
	}
	e.fails++
	l.entries[key] = e
	// Keep the map from growing without bound on a long-running server.
	if len(l.entries) > 10_000 {
		for k, v := range l.entries {
			if now.After(v.until) {
				delete(l.entries, k)
			}
		}
	}
}

func (l *loginLimiter) reset(key string) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

// acquire takes an Argon2 slot, waiting at most two seconds so a flood cannot
// queue thousands of password hashes. It returns false when the request should
// be rejected as busy.
func (l *loginLimiter) acquire(ctx context.Context) bool {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case l.sem <- struct{}{}:
		return true
	case <-timer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

func (l *loginLimiter) release() { <-l.sem }

// loginKey normalises the limiter key. Usernames are case-insensitive in the
// users table, so "Admin" and "admin" must share a budget.
func loginKey(ip, username string) string {
	return strings.ToLower(strings.TrimSpace(ip)) + "|" + strings.ToLower(strings.TrimSpace(username))
}
