package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthRoute(t *testing.T) {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	newHandler(func(context.Context) error {
		t.Fatal("liveness must not ping PostgreSQL")
		return nil
	}).ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := response.Body.String(); got != `{"status":"ok"}` {
		t.Errorf("body = %q, want a healthy status", got)
	}
}

func TestReadyRoute(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code int
		body string
	}{
		{"reachable", nil, http.StatusOK, `{"status":"ready"}`},
		{"unavailable", errors.New("private database error"), http.StatusServiceUnavailable, `{"status":"not_ready"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newHandler(func(ctx context.Context) error {
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > time.Second {
					t.Error("readiness ping must have a deadline within one second")
				}
				return tt.err
			})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/ready", nil))

			if response.Code != tt.code {
				t.Errorf("status = %d, want %d", response.Code, tt.code)
			}
			if got := response.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if got := response.Body.String(); got != tt.body {
				t.Errorf("body = %q, want %q", got, tt.body)
			}
		})
	}
}

func TestReadyPingInheritsRequestCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	handler := newHandler(func(ctx context.Context) error { return ctx.Err() })
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/ready", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503 when the request is canceled", response.Code)
	}
}

func TestUnsupportedRoutes(t *testing.T) {
	handler := newHandler(func(context.Context) error { return nil })
	tests := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"unsupported method", http.MethodPost, "/api/health", http.StatusMethodNotAllowed},
		{"unsupported readiness method", http.MethodPost, "/api/ready", http.StatusMethodNotAllowed},
		{"unknown route", http.MethodGet, "/api/missing", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tt.method, tt.path, nil))
			if response.Code != tt.want {
				t.Errorf("status = %d, want %d", response.Code, tt.want)
			}
		})
	}
}
