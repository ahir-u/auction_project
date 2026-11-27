package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/realtime"
)

const httpShutdownTimeout = 5 * time.Second

type httpServer struct {
	*http.Server
	cancelRequests context.CancelFunc

	mu      sync.Mutex
	active  int
	drained chan struct{}
}

func newHTTPServer(handler http.Handler) *httpServer {
	requestContext, cancelRequests := context.WithCancel(context.Background())
	server := &httpServer{cancelRequests: cancelRequests}
	server.Server = &http.Server{
		Handler:           server.trackRequests(handler),
		BaseContext:       func(net.Listener) context.Context { return requestContext },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return server
}

func (s *httpServer) trackRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		if s.drained != nil {
			s.mu.Unlock()
			http.Error(w, "Server is shutting down.", http.StatusServiceUnavailable)
			return
		}
		s.active++
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.active--
			if s.active == 0 && s.drained != nil {
				close(s.drained)
			}
			s.mu.Unlock()
		}()

		next.ServeHTTP(w, r)
	})
}

func (s *httpServer) stopAdmission() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drained = make(chan struct{})
	if s.active == 0 {
		close(s.drained)
	}
	return s.drained
}

func (s *httpServer) shutdown(hub *realtime.Hub, workers *sync.WaitGroup, timeout time.Duration) (bool, error) {
	drained := s.stopAdmission()
	var sockets sync.WaitGroup
	sockets.Go(hub.Shutdown)

	grace, cancelGrace := context.WithTimeout(context.Background(), timeout)
	err := s.Shutdown(grace)
	cancelGrace()
	if err != nil {
		err = errors.Join(fmt.Errorf("shut down HTTP server: %w", err), s.Close())
	}
	s.cancelRequests()

	sockets.Wait()
	workers.Wait()

	cleanup := time.NewTimer(timeout)
	defer cleanup.Stop()
	select {
	case <-drained:
		return true, err
	case <-cleanup.C:
		return false, errors.Join(err, errors.New("HTTP handlers did not stop after request cancellation"))
	}
}
