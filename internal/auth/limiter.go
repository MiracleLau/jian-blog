package auth

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type attempt struct {
	count int
	reset time.Time
}

// Limiter is an in-memory brute-force guard. It is intentionally simple:
// a restart resets counters, which is acceptable for a single-admin blog.
type Limiter struct {
	mu          sync.Mutex
	entries     map[string]attempt
	max         int
	window      time.Duration
	lastCleanup time.Time
	now         func() time.Time
}

func NewLimiter(max int, window time.Duration) *Limiter {
	return &Limiter{
		entries: make(map[string]attempt),
		max:     max,
		window:  window,
		now:     time.Now,
	}
}

// Allowed reports whether another attempt is permitted. It does not count.
func (l *Limiter) Allowed(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.cleanupLocked(now)
	entry, ok := l.entries[key]
	if !ok {
		return true
	}
	if now.After(entry.reset) {
		delete(l.entries, key)
		return true
	}
	return entry.count < l.max
}

// Fail records a failed attempt.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	entry := l.entries[key]
	if now.After(entry.reset) {
		entry = attempt{}
	}
	entry.count++
	entry.reset = now.Add(l.window)
	l.entries[key] = entry
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *Limiter) cleanupLocked(now time.Time) {
	if now.Sub(l.lastCleanup) < l.window {
		return
	}
	for key, entry := range l.entries {
		if now.After(entry.reset) {
			delete(l.entries, key)
		}
	}
	l.lastCleanup = now
}

func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil && host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

func LimitKey(r *http.Request, username string) string {
	return ClientIP(r) + "|" + strings.ToLower(strings.TrimSpace(username))
}
