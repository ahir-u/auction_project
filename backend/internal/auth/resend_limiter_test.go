package auth

import (
	"testing"
	"time"
)

func TestResendLimiterUsesRollingHour(t *testing.T) {
	limiter := newResendLimiter()
	start := time.Now()
	for minute := range 5 {
		if wait := limiter.retryAfter(1, start.Add(time.Duration(minute)*10*time.Minute)); wait != 0 {
			t.Fatalf("expected available resend slot, wait %v", wait)
		}
	}
	if wait := limiter.retryAfter(1, start.Add(time.Hour)); wait != 0 {
		t.Fatalf("expected the first slot to expire after an hour, wait %v", wait)
	}
	if wait := limiter.retryAfter(1, start.Add(61*time.Minute)); wait != 9*time.Minute {
		t.Fatalf("expected the next slot in nine minutes, got %v", wait)
	}
	if wait := limiter.retryAfter(2, start.Add(61*time.Minute)); wait != 0 {
		t.Fatalf("another user should have an independent limit, wait %v", wait)
	}
}
