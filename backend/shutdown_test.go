package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/realtime"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

func TestHTTPShutdownDrainsRequestAndClosesWebSocket(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	finishRequest := sync.OnceFunc(func() { close(release) })
	defer finishRequest()
	server, hub, base := shutdownTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-release:
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
			w.WriteHeader(http.StatusRequestTimeout)
		}
	})

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	socketOptions := &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}},
	}
	socket, _, err := websocket.Dial(ctx, base+"/api/auctions/42/ws", socketOptions)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.CloseNow()
	var message struct {
		Type string `json:"type"`
	}
	if err := wsjson.Read(ctx, socket, &message); err != nil || message.Type != "subscribed" {
		t.Fatalf("expected a connected subscriber, got %+v (%v)", message, err)
	}

	request := startShutdownTestRequest(base)
	waitForRequestStart(t, started)
	shutdown := shutdownInBackground(server, hub, 2*time.Second)

	if _, _, err := socket.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected socket disconnection while the HTTP request was still active, got %v", err)
	}
	if late, _, err := websocket.Dial(ctx, base+"/api/auctions/42/ws", socketOptions); err == nil {
		_ = late.CloseNow()
		t.Fatal("new subscription accepted during shutdown")
	}
	finishRequest()
	if response := <-request; response.err != nil || response.status != http.StatusNoContent {
		t.Fatalf("HTTP request did not finish gracefully: %+v", response)
	}
	result := waitForShutdown(t, shutdown)
	if result.err != nil || !result.drained {
		t.Fatalf("graceful shutdown did not drain: %+v", result)
	}
}

func TestHTTPShutdownForceClosesStalledRequest(t *testing.T) {
	for _, obeysCancellation := range []bool{true, false} {
		name := "handler observes cancellation"
		if !obeysCancellation {
			name = "handler stays blocked"
		}
		t.Run(name, func(t *testing.T) {
			started := make(chan struct{})
			cancelled := make(chan struct{})
			release := make(chan struct{})
			defer close(release)
			server, hub, base := shutdownTestServer(t, func(_ http.ResponseWriter, r *http.Request) {
				close(started)
				<-r.Context().Done()
				close(cancelled)
				if !obeysCancellation {
					<-release
				}
			})

			request := startShutdownTestRequest(base)
			waitForRequestStart(t, started)
			result := waitForShutdown(t, shutdownInBackground(server, hub, 100*time.Millisecond))
			if !errors.Is(result.err, context.DeadlineExceeded) || result.drained != obeysCancellation {
				t.Fatalf("unexpected result after the shutdown deadline: %+v", result)
			}
			select {
			case <-cancelled:
			default:
				t.Fatal("force close did not cancel the request context")
			}
			if response := <-request; response.err == nil {
				t.Fatal("stalled HTTP connection was left open")
			}
		})
	}
}

func shutdownTestServer(t *testing.T, request http.HandlerFunc) (*httpServer, *realtime.Hub, string) {
	t.Helper()
	hub := realtime.New(func(context.Context, []int64) (map[int64]string, error) {
		return map[int64]string{42: "active"}, nil
	})
	t.Cleanup(hub.Shutdown)
	ws, err := hub.Handler("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /stall", request)
	mux.Handle("GET /api/auctions/{id}/ws", ws)
	server := newHTTPServer(mux)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		server.cancelRequests()
		_ = server.Close()
	})
	go func() { _ = server.Serve(listener) }()
	return server, hub, "http://" + listener.Addr().String()
}

type shutdownTestResponse struct {
	status int
	err    error
}

func startShutdownTestRequest(base string) <-chan shutdownTestResponse {
	result := make(chan shutdownTestResponse, 1)
	go func() {
		client := http.Client{Timeout: 3 * time.Second}
		response, err := client.Get(base + "/stall")
		if err != nil {
			result <- shutdownTestResponse{err: err}
			return
		}
		_ = response.Body.Close()
		result <- shutdownTestResponse{status: response.StatusCode}
	}()
	return result
}

func waitForRequestStart(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("request did not reach the handler")
	}
}

type shutdownResult struct {
	drained bool
	err     error
}

func shutdownInBackground(server *httpServer, hub *realtime.Hub, timeout time.Duration) <-chan shutdownResult {
	result := make(chan shutdownResult, 1)
	go func() {
		drained, err := server.shutdown(hub, new(sync.WaitGroup), timeout)
		result <- shutdownResult{drained, err}
	}()
	return result
}

func waitForShutdown(t *testing.T, result <-chan shutdownResult) shutdownResult {
	t.Helper()
	select {
	case stopped := <-result:
		return stopped
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not return within the test deadline")
		return shutdownResult{}
	}
}
