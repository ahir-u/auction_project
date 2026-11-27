package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const testOrigin = "https://auction.example"

func TestSubscriptionVisibilityAndShutdown(t *testing.T) {
	var mu sync.Mutex
	states := map[int64]string{42: "active", 43: "ended"}
	h := testHub(t, func(_ context.Context, ids []int64) (map[int64]string, error) {
		mu.Lock()
		defer mu.Unlock()
		found := make(map[int64]string)
		for _, id := range ids {
			if status, ok := states[id]; ok {
				found[id] = status
			}
		}
		return found, nil
	})
	server := subscriptionServer(t, h)
	for _, test := range []struct {
		id, origin string
		want       int
	}{
		{"42", "", http.StatusForbidden},
		{"42", "https://auction.example.evil.test", http.StatusForbidden},
		{"42", "http://auction.example", http.StatusForbidden},
		{"00042", testOrigin, http.StatusNotFound},
		{"99", testOrigin, http.StatusNotFound},
		{"43", testOrigin, http.StatusNotFound},
	} {
		t.Run(test.id+"/"+test.origin, func(t *testing.T) {
			_, res, err := dialSubscription(t, server.URL, test.id, test.origin)
			if err == nil || res == nil || res.StatusCode != test.want {
				t.Fatalf("expected HTTP %d, got %v (%v)", test.want, res, err)
			}
		})
	}

	first, _, err := dialSubscription(t, server.URL, "42", testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.CloseNow() })
	requireEvent(t, first, "subscribed")
	h.Notify(42)
	requireEvent(t, first, "auction.changed")
	mu.Lock()
	delete(states, 42)
	mu.Unlock()
	h.Notify(42)
	requireDisconnected(t, first)

	mu.Lock()
	states[42] = "active"
	mu.Unlock()
	second, _, err := dialSubscription(t, server.URL, "42", testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.CloseNow() })
	requireEvent(t, second, "subscribed")
	h.Shutdown()
	requireDisconnected(t, second)
	_, res, err := dialSubscription(t, server.URL, "42", testOrigin)
	if err == nil || res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected shutdown to reject subscriptions, got %v (%v)", res, err)
	}
}

func TestUnsupportedMessagesAndHeartbeat(t *testing.T) {
	h := testHub(t, func(context.Context, []int64) (map[int64]string, error) {
		return map[int64]string{42: "active"}, nil
	})
	server := subscriptionServer(t, h)
	conn, _, err := dialSubscription(t, server.URL, "42", testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.CloseNow() })
	requireEvent(t, conn, "subscribed")
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, conn, map[string]string{"type": "subscribe", "auction_id": "900"}); err != nil {
		t.Fatal(err)
	}
	_, _, err = conn.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("unexpected close for application message: %v", err)
	}

	finished := make(chan struct{})
	pingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		s, ok := h.join(42)
		if !ok {
			return
		}
		defer h.leave(s)
		serveSubscription(conn, s, 10*time.Millisecond)
	}))
	defer pingServer.Close()
	unresponsive, _, err := websocket.Dial(t.Context(), pingServer.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer unresponsive.CloseNow()
	requireEvent(t, unresponsive, "subscribed")
	// Leaving the connection unread prevents the client library from replying to pings.
	select {
	case <-finished:
	case <-time.After(writeTimeout + time.Second):
		t.Fatal("heartbeat failed to disconnect an unresponsive connection")
	}
}

func subscriptionServer(t *testing.T, h *Hub) *httptest.Server {
	t.Helper()
	handler, err := h.Handler(testOrigin)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/auctions/{id}/ws", handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func dialSubscription(t *testing.T, base, id, origin string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	return websocket.Dial(ctx, base+"/api/auctions/"+id+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{origin}},
	})
}

func requireEvent(t *testing.T, conn *websocket.Conn, eventType string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	var message event
	if err := wsjson.Read(ctx, conn, &message); err != nil || message != (event{Type: eventType, AuctionID: "42"}) {
		t.Fatalf("expected %s for auction 42, got %+v (%v)", eventType, message, err)
	}
}

func requireDisconnected(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected prompt disconnect, got %v", err)
	}
}

func TestConfiguredOriginValidation(t *testing.T) {
	h := testHub(t, nil)
	for _, origin := range []string{"https://example.org/auctions", "http://example.org", "https://example.org?x=1", "https://example.org:65536", "null"} {
		if _, err := h.Handler(origin); err == nil || !strings.Contains(err.Error(), "APP_BASE_URL") {
			t.Fatalf("accepted invalid configuration %q (%v)", origin, err)
		}
	}
}

func TestConfiguredOriginUsesBrowserSerialization(t *testing.T) {
	h := testHub(t, nil)
	handler, err := h.Handler("https://Auction.Example:443/")
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("GET", "http://internal/api/auctions/0/ws", nil)
	request.Header.Set("Origin", testOrigin)
	request.Header.Set("X-Forwarded-Host", "untrusted.example")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("valid origin should reach ID validation, got HTTP %d", recorder.Code)
	}
}
