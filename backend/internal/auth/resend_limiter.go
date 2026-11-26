package auth

import (
	"slices"
	"sync"
	"time"
)

type resendLimiter struct {
	mu        sync.Mutex
	entries   map[int64][]time.Time
	nextSweep time.Time
}

func newResendLimiter() *resendLimiter {
	return &resendLimiter{entries: make(map[int64][]time.Time)}
}

func (l *resendLimiter) retryAfter(userID int64, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-time.Hour)
	if !now.Before(l.nextSweep) {
		for id, sent := range l.entries {
			if !sent[len(sent)-1].After(cutoff) {
				delete(l.entries, id)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}

	sent, exists := l.entries[userID]
	if !exists && len(l.entries) >= maxAttemptKeys {
		return time.Minute
	}
	expired := 0
	for expired < len(sent) && !sent[expired].After(cutoff) {
		expired++
	}
	sent = slices.Delete(sent, 0, expired)
	if len(sent) >= resendHourlyLimit {
		return sent[0].Add(time.Hour).Sub(now)
	}
	l.entries[userID] = append(sent, now)
	return 0
}
