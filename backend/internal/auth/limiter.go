package auth

import (
	"net"
	"sync"
	"time"
)

const (
	attemptWindow       = 10 * time.Minute
	loginSourceLimit    = 60
	loginEmailLimit     = 10
	registerSourceLimit = 30
	registerEmailLimit  = 5
	maxAttemptKeys      = 8192
)

type attempts struct {
	count   int
	expires time.Time
}

type attemptLimiter struct {
	mu        sync.Mutex
	entries   map[string]attempts
	capacity  int
	window    time.Duration
	nextSweep time.Time
}

func newAttemptLimiter(capacity int, window time.Duration) *attemptLimiter {
	return &attemptLimiter{entries: make(map[string]attempts), capacity: capacity, window: window}
}

func (l *attemptLimiter) allow(key string, limit int, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	if !now.Before(l.nextSweep) {
		for key, entry := range l.entries {
			if !now.Before(entry.expires) {
				delete(l.entries, key)
			}
		}
		l.nextSweep = now.Add(min(l.window, time.Minute))
	}

	entry, exists := l.entries[key]
	if !exists && len(l.entries) == l.capacity {
		return false
	}
	if !now.Before(entry.expires) {
		entry = attempts{expires: now.Add(l.window)}
	}
	if entry.count >= limit {
		return false
	}
	entry.count++
	l.entries[key] = entry
	return true
}

func requestSource(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
