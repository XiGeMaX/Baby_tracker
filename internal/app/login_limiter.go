package app

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	loginMaxFailures   = 5
	loginFailureWindow = 15 * time.Minute
	loginBlockDuration = 15 * time.Minute

	registrationMaxAttempts = 5
	registrationWindow      = 15 * time.Minute
)

type loginRateLimiter struct {
	mu      sync.Mutex
	entries map[string]loginRateEntry
}

type loginRateEntry struct {
	failures     int
	firstFailure time.Time
	lastSeen     time.Time
	blockedUntil time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{entries: make(map[string]loginRateEntry)}
}

func (l *loginRateLimiter) allow(keys []string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)

	var retryAfter time.Duration
	for _, key := range keys {
		entry := l.entries[key]
		if entry.blockedUntil.After(now) {
			wait := entry.blockedUntil.Sub(now)
			if wait > retryAfter {
				retryAfter = wait
			}
		}
	}
	return retryAfter == 0, retryAfter
}

func (l *loginRateLimiter) failure(keys []string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)

	for _, key := range keys {
		entry := l.entries[key]
		if entry.firstFailure.IsZero() || now.Sub(entry.firstFailure) >= loginFailureWindow {
			entry.failures = 0
			entry.firstFailure = now
		}
		entry.failures++
		entry.lastSeen = now
		if entry.failures >= loginMaxFailures {
			entry.blockedUntil = now.Add(loginBlockDuration)
		}
		l.entries[key] = entry
	}
}

func (l *loginRateLimiter) success(usernameKey string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, usernameKey)
}

func (l *loginRateLimiter) cleanup(now time.Time) {
	for key, entry := range l.entries {
		if now.Sub(entry.lastSeen) > loginFailureWindow+loginBlockDuration &&
			!entry.blockedUntil.After(now) {
			delete(l.entries, key)
		}
	}
}

func loginRateKeys(r *http.Request, username string) []string {
	host := requestIP(r)
	username = strings.ToLower(strings.TrimSpace(username))
	return []string{
		"ip:" + host,
		"ip-user:" + host + "\x00" + username,
	}
}

type registrationRateLimiter struct {
	mu      sync.Mutex
	entries map[string]registrationRateEntry
}

type registrationRateEntry struct {
	windowStart time.Time
	attempts    int
	lastSeen    time.Time
}

func newRegistrationRateLimiter() *registrationRateLimiter {
	return &registrationRateLimiter{entries: make(map[string]registrationRateEntry)}
}

func (l *registrationRateLimiter) allow(host string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cleanup(now)

	key := "ip:" + host
	entry := l.entries[key]
	if entry.windowStart.IsZero() || now.Sub(entry.windowStart) >= registrationWindow {
		entry = registrationRateEntry{windowStart: now}
	}
	if entry.attempts >= registrationMaxAttempts {
		return false, entry.windowStart.Add(registrationWindow).Sub(now)
	}
	entry.attempts++
	entry.lastSeen = now
	l.entries[key] = entry
	return true, 0
}

func (l *registrationRateLimiter) cleanup(now time.Time) {
	for key, entry := range l.entries {
		if now.Sub(entry.windowStart) >= registrationWindow {
			delete(l.entries, key)
		}
	}
}

func requestIP(r *http.Request) string {
	host := strings.TrimSpace(r.RemoteAddr)
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	if host == "" {
		return "unknown"
	}
	return host
}
