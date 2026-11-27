package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auctions"
	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/mailer"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/ahir-u/auction_project/backend/internal/notifications"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/ahir-u/auction_project/backend/internal/payments"
	"github.com/ahir-u/auction_project/backend/internal/payments/paypal"
	"github.com/ahir-u/auction_project/backend/internal/realtime"
	"github.com/ahir-u/auction_project/backend/internal/storage"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return serve(ctx)
	}
	if len(args) != 1 || args[0] != "seed-categories" {
		return errors.New("usage: auction-backend [seed-categories]")
	}
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := marketplace.SeedCategories(ctx, pool); err != nil {
		return fmt.Errorf("seed categories: %w", err)
	}
	return nil
}

func serve(ctx context.Context) error {
	pool, err := openDatabase(ctx)
	if err != nil {
		return err
	}
	canCloseResources := true
	defer func() {
		if canCloseResources {
			pool.Close()
		}
	}()

	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}

	insecureCookies := os.Getenv("AUTH_ALLOW_INSECURE_COOKIE")
	if insecureCookies != "" && insecureCookies != "0" && insecureCookies != "1" {
		return errors.New("AUTH_ALLOW_INSECURE_COOKIE must be 0 or 1")
	}
	allowLocalMail := os.Getenv("MAIL_ALLOW_INSECURE_LOCAL")
	if allowLocalMail != "" && allowLocalMail != "0" && allowLocalMail != "1" {
		return errors.New("MAIL_ALLOW_INSECURE_LOCAL must be 0 or 1")
	}
	smtp, err := mailer.FromEnvironment(allowLocalMail == "1")
	if err != nil {
		return err
	}
	authConfig := auth.Config{
		InsecureCookies: insecureCookies == "1",
		AppBaseURL:      os.Getenv("APP_BASE_URL"),
		AllowLocalHTTP:  allowLocalMail == "1",
	}
	if smtp != nil {
		authConfig.Mailer = smtp
	}
	authService, err := auth.New(pool, authConfig)
	if err != nil {
		return err
	}
	provider, err := paypal.FromEnvironment(insecureCookies == "1")
	if err != nil {
		return err
	}
	var merchantID string
	if provider != nil {
		merchantID = provider.MerchantID()
	}
	paymentService := payments.New(pool, provider)
	mux := newHandler(pool.Ping)
	orders.New(pool, merchantID).RegisterRoutes(mux, authService)
	paymentService.RegisterRoutes(mux, authService)
	authService.RegisterRoutes(mux)
	notifications.New(pool).RegisterRoutes(mux, authService)
	storageDirectory := os.Getenv("LISTING_IMAGE_STORAGE_DIR")
	if storageDirectory == "" {
		storageDirectory = "./var/listing-images"
	}
	imageFiles, err := storage.NewLocal(storageDirectory)
	if err != nil {
		return fmt.Errorf("open listing image storage: %w", err)
	}
	defer func() {
		if canCloseResources {
			imageFiles.Close()
		}
	}()
	marketplace.New(pool, imageFiles).RegisterRoutes(mux, authService)
	hub := realtime.New(func(ctx context.Context, ids []int64) (map[int64]string, error) {
		return auctions.PublicAuctionStatuses(ctx, pool, ids)
	})
	auctionService := auctions.New(pool, imageFiles, hub.Notify)
	auctionService.RegisterRoutes(mux, authService)
	defer hub.Shutdown()
	subscriptions, err := hub.Handler(os.Getenv("APP_BASE_URL"))
	if err != nil {
		return err
	}
	mux.Handle("GET /api/auctions/{id}/ws", subscriptions)

	server := newHTTPServer(auth.ProtectCrossOrigin(mux))
	defer server.cancelRequests()

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	log.Printf("HTTP server listening on %s", listener.Addr())

	workerCtx, stopWorkers := context.WithCancel(ctx)
	var workers sync.WaitGroup
	workers.Go(func() { authService.RunAuthCleanup(workerCtx) })
	workers.Go(func() { auctionService.RunFinalizer(workerCtx) })
	workers.Go(func() { paymentService.RunReconciliation(workerCtx) })

	serveError := make(chan error, 1)
	go func() {
		serveError <- server.Serve(listener)
	}()

	var runErr error
	select {
	case err := <-serveError:
		runErr = fmt.Errorf("serve HTTP: %w", err)
	case <-ctx.Done():
	}
	stopWorkers()
	canCloseResources, shutdownErr := server.shutdown(hub, &workers, httpShutdownTimeout)
	log.Print("HTTP server stopped")
	return errors.Join(runErr, shutdownErr)
}

func newHandler(ping func(context.Context) error) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, `{"status":"ok"}`)
	})
	mux.HandleFunc("GET /api/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()

		if err := ping(ctx); err != nil {
			writeStatus(w, http.StatusServiceUnavailable, `{"status":"not_ready"}`)
			return
		}
		writeStatus(w, http.StatusOK, `{"status":"ready"}`)
	})
	return mux
}

func writeStatus(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if _, err := io.WriteString(w, body); err != nil {
		log.Printf("write status response: %v", err)
	}
}
