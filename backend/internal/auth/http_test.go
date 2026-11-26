package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestValidationAndCrossOriginWithoutDatabase(t *testing.T) {
	service, err := New(nil, Config{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	mux.HandleFunc("POST /api/future", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	handler := ProtectCrossOrigin(mux)

	for _, tc := range []struct {
		name, path, origin, fetchSite, contentType, body string
		want                                             int
	}{
		{"cross-origin register", "register", "http://foreign.test", "cross-site", "application/json", "{}", 403},
		{"cross-origin login fallback", "login", "http://foreign.test", "", "application/json", "{}", 403},
		{"same-site logout", "logout", "http://foreign.test", "same-site", "", "", 403},
		{"cross-origin future mutation", "/api/future", "http://foreign.test", "cross-site", "", "", 403},
		{"same-origin header fallback", "logout", "http://auction.test", "", "", "", 204},
		{"avoid form posts", "login", "", "", "text/plain", "{}", 400},
		{"public admin", "register", "", "", "application/json", `{"email":"admin@example.test","password":"a long passphrase","first_name":"A","last_name":"Z","account_type":"admin"}`, 400},
		{"unknown json field", "register", "", "", "application/json", `{"role":"owner"}`, 400},
		{"unexpected second json value", "login", "", "", "application/json", "{} {}", 400},
		{"oversized body", "login", "", "", "application/json", strings.Repeat(" ", 17*1024), 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path
			if !strings.HasPrefix(path, "/") {
				path = "/api/auth/" + path
			}
			req := httptest.NewRequest(http.MethodPost, "http://auction.test"+path, strings.NewReader(tc.body))
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("Sec-Fetch-Site", tc.fetchSite)
			req.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d headers=%v body=%s", w.Code, w.Header(), w.Body)
			}
		})
	}
}

func TestAttemptLimiterExpiresAndStaysBounded(t *testing.T) {
	limiter := newAttemptLimiter(2, time.Minute)
	start := time.Now()
	if !limiter.allow("a", 1, start) || limiter.allow("a", 1, start) ||
		!limiter.allow("b", 1, start) || limiter.allow("c", 1, start) {
		t.Fatal("limiter failed to enforce attempt or key capacity")
	}
	if !limiter.allow("c", 1, start.Add(time.Minute)) || len(limiter.entries) != 1 {
		t.Fatal("expired keys must release capacity")
	}
}

func TestRateLimitIgnoresClientForwardingHeaders(t *testing.T) {
	service, err := New(nil, Config{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	for i := 0; i <= registerSourceLimit; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/register", strings.NewReader("{}"))
		req.RemoteAddr = "192.0.2.1:54321"
		if i == registerSourceLimit {
			req.Header.Set("X-Forwarded-For", "192.0.2.2")
		}
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		want := http.StatusBadRequest
		if i == registerSourceLimit {
			want = http.StatusTooManyRequests
		}
		if w.Code != want {
			t.Fatalf("attempt %d status=%d want=%d", i+1, w.Code, want)
		}
	}
}
