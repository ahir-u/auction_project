package realtime

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	heartbeatInterval = 25 * time.Second
	writeTimeout      = 5 * time.Second
)

type event struct {
	Type      string `json:"type"`
	AuctionID string `json:"auction_id"`
}

func (h *Hub) Handler(appOrigin string) (http.Handler, error) {
	origins := map[string]bool{
		"http://localhost:5173": true, "http://127.0.0.1:5173": true, "http://[::1]:5173": true,
	}
	if appOrigin != "" {
		configured, err := url.Parse(appOrigin)
		if err != nil || configured.Hostname() == "" || configured.User != nil ||
			configured.ForceQuery || configured.RawQuery != "" || strings.Contains(appOrigin, "#") ||
			(configured.EscapedPath() != "" && configured.EscapedPath() != "/") ||
			strings.HasSuffix(configured.Host, ":") ||
			(configured.Scheme != "https" && !(configured.Scheme == "http" && loopback(strings.ToLower(configured.Hostname())))) {
			return nil, fmt.Errorf("APP_BASE_URL must be an HTTPS origin or a loopback HTTP origin")
		}
		host := strings.ToLower(configured.Host)
		if port := configured.Port(); port != "" {
			number, err := strconv.Atoi(port)
			if err != nil || number < 1 || number > 65535 {
				return nil, fmt.Errorf("APP_BASE_URL has an invalid port")
			}
			if (configured.Scheme == "https" && number == 443) || (configured.Scheme == "http" && number == 80) {
				host = strings.TrimSuffix(host, ":"+port)
			} else {
				host = strings.TrimSuffix(host, ":"+port) + ":" + strconv.Itoa(number)
			}
		}
		origins = map[string]bool{configured.Scheme + "://" + host: true}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		origin := r.Header.Values("Origin")
		if len(origin) != 1 || !origins[origin[0]] {
			httpapi.WriteFailure(w, r, httpapi.PermissionDenied)
			return
		}
		h.subscribe(w, r)
	}), nil
}

func loopback(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (h *Hub) subscribe(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	s, ok := h.join(id)
	if !ok {
		httpapi.WriteFailure(w, r, &httpapi.Problem{
			Status: http.StatusServiceUnavailable, Code: "live_unavailable", Message: "Live updates are temporarily unavailable.",
		})
		return
	}
	defer h.leave(s)

	ctx, cancel := context.WithTimeout(s.ctx, lookupTimeout)
	stop := context.AfterFunc(r.Context(), cancel)
	states, err := h.lookup(ctx, []int64{id})
	stop()
	cancel()
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	if states[id] != "active" || s.ctx.Err() != nil {
		httpapi.WriteFailure(w, r, httpapi.NotFound)
		return
	}

	// Origin was checked against the public application origin, independent of proxy headers.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	conn.SetReadLimit(1024)
	serveSubscription(conn, s, heartbeatInterval)
}

func serveSubscription(conn *websocket.Conn, s *subscriber, heartbeat time.Duration) {
	ctx, cancel := context.WithCancel(s.ctx)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		defer cancel()
		if _, _, err := conn.Reader(ctx); err == nil {
			_ = conn.Close(websocket.StatusPolicyViolation, "unexpected data message")
		}
	}()
	defer func() {
		cancel()
		_ = conn.CloseNow()
		<-readerDone
	}()

	id := httpapi.IDString(s.room.id)
	if !send(ctx, conn, event{Type: "subscribed", AuctionID: id}) {
		return
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-s.changed:
			terminal := s.terminal.Load()
			if !send(ctx, conn, event{Type: "auction.changed", AuctionID: id}) {
				return
			}
			if terminal {
				_ = conn.Close(websocket.StatusNormalClosure, "auction closed")
				return
			}
		case <-ticker.C:
			if err := withWriteTimeout(ctx, conn.Ping); err != nil {
				return
			}
		}
	}
}

func send(ctx context.Context, conn *websocket.Conn, message event) bool {
	return withWriteTimeout(ctx, func(ctx context.Context) error {
		return wsjson.Write(ctx, conn, message)
	}) == nil
}

func withWriteTimeout(ctx context.Context, operation func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return operation(ctx)
}
