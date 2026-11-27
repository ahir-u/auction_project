package payments

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	create    = "checkout"
	capture   = "capture"
	reconcile = "reconcile"
)

var (
	disabled        = &httpapi.Problem{Status: 503, Code: "payments_disabled", Message: "PayPal Sandbox is unavailable."}
	aboveLimit      = &httpapi.Problem{Status: 409, Code: "payment_limit_exceeded", Message: "This order exceeds the USD 10,000 payment limit."}
	busy            = &httpapi.Problem{Status: 409, Code: "payment_busy", Message: "A payment request is already in progress. Check the order again shortly."}
	throttled       = &httpapi.Problem{Status: 429, Code: "payment_rate_limited", Message: "Wait a few seconds before checking the payment again."}
	review          = &httpapi.Problem{Status: 409, Code: "payment_review_required", Message: "This payment needs manual review before checkout can continue."}
	invalidToken    = &httpapi.Problem{Status: 409, Code: "payment_token_mismatch", Message: "This PayPal return does not match the order’s checkout."}
	noAttempt       = &httpapi.Problem{Status: 409, Code: "no_payment_attempt", Message: "Open PayPal checkout before confirming this order."}
	verifyEmail     = &httpapi.Problem{Status: 403, Code: "email_verification_required", Message: "Verify your email before paying for an order."}
	accountChanged  = &httpapi.Problem{Status: 409, Code: "account_changed", Message: "Your account changed. Reload your orders before continuing."}
	fundingDeclined = &httpapi.Problem{Status: 409, Code: "payment_funding_declined",
		Message: "PayPal declined the funding source. The order is still unpaid. Check its status before continuing."}
	paymentUnavailable = errors.New("payment order or listing is in an inconsistent state")
)

type Result struct {
	Status        string `json:"status"`
	ApprovalURL   string `json:"approval_url,omitempty"`
	ApprovalToken string `json:"approval_token,omitempty"`
}

type Service struct {
	db          *pgxpool.Pool
	provider    Provider
	slots       chan struct{}
	rateMu      sync.Mutex
	rateEntries map[int64]rateEntry
	nextSweep   time.Time
}

func New(db *pgxpool.Pool, provider Provider) *Service {
	slots := 4
	if db.Config().MaxConns <= int32(slots) {
		slots = 1
	}
	return &Service{db: db, provider: provider, slots: make(chan struct{}, slots), rateEntries: make(map[int64]rateEntry)}
}

func (s *Service) withOrder(ctx context.Context, id int64, run func(*pgxpool.Conn) (Result, error)) (Result, error) {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return Result{}, busy
	}
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		return Result{}, err
	}
	var locked, discarded bool
	defer func() {
		if discarded {
			return
		}
		if locked {
			unlockCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			var unlocked bool
			err := conn.QueryRow(unlockCtx, "SELECT pg_advisory_unlock(hashtextextended('midas-payment:' || $1::bigint::text, 0))", id).
				Scan(&unlocked)
			if err != nil || !unlocked {
				raw := conn.Hijack()
				closeCtx, closeCancel := context.WithTimeout(context.Background(), time.Second)
				defer closeCancel()
				_ = raw.Close(closeCtx)
				return
			}
		}
		conn.Release()
	}()
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(hashtextextended('midas-payment:' || $1::bigint::text, 0))", id).
		Scan(&locked); err != nil {
		// A canceled query can leave the acquisition outcome unknown.
		discarded = true
		raw := conn.Hijack()
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = raw.Close(closeCtx)
		return Result{}, err
	}
	if !locked {
		return Result{}, busy
	}
	return run(conn)
}

func (s *Service) execute(ctx context.Context, actor, orderID int64, operation, token string) (Result, error) {
	if s.provider == nil {
		return Result{}, disabled
	}
	return s.withOrder(ctx, orderID, func(conn *pgxpool.Conn) (Result, error) {
		p, err := s.prepare(ctx, conn, actor, orderID, operation, token)
		if err != nil {
			return Result{}, err
		}
		if p.orderStatus == "paid" {
			return Result{Status: "paid"}, nil
		}
		if p.Status == "failed" {
			return Result{Status: "failed"}, nil
		}
		if p.Status == "creating" {
			return s.createCheckout(ctx, conn, p)
		}
		return s.handleExisting(ctx, conn, p, operation)
	})
}

func (s *Service) createCheckout(ctx context.Context, conn *pgxpool.Conn, p attempt) (Result, error) {
	order, err := s.provider.CreateCheckout(ctx, p.Checkout, p.CreateKey)
	if err != nil || !ValidProviderID(order.ID) {
		return Result{Status: "processing"}, nil
	}
	// Bind the identifier even when PayPal omits the redirect or returns unexpected details.
	link := approvalURL(order)
	_, err = conn.Exec(ctx, `
		UPDATE payments SET provider_order_id = $2, approval_url = NULLIF($3, ''),
			status = 'approval_required', updated_at = GREATEST(updated_at, clock_timestamp())
		WHERE id = $1`, p.ID, order.ID, link)
	if err != nil {
		return Result{}, err
	}
	p.ProviderOrderID, p.ApprovalURL, p.Status = order.ID, link, "approval_required"
	if result, ok := checkoutResult(order, p); ok {
		return result, nil
	}
	return s.handleExisting(ctx, conn, p, create)
}

func checkoutResult(order ProviderOrder, p attempt) (Result, bool) {
	unit, valid := verifiedPurchase(order, p.ProviderOrderID, p.Checkout)
	if !valid || len(unit.Payments.Captures) != 0 {
		return Result{}, false
	}
	switch order.Status {
	case "APPROVED":
		return Result{Status: "approval_required", ApprovalToken: p.ProviderOrderID}, true
	case "CREATED", "PAYER_ACTION_REQUIRED", "SAVED":
		link := approvalURL(order)
		if link == "" && validApprovalURL(p.ApprovalURL, p.ProviderOrderID) {
			link = p.ApprovalURL
		}
		if link != "" {
			return Result{Status: "approval_required", ApprovalURL: link}, true
		}
	}
	return Result{}, false
}

func (s *Service) handleExisting(ctx context.Context, conn *pgxpool.Conn, p attempt, operation string) (Result, error) {
	order, err := s.provider.GetPaymentStatus(ctx, p.ProviderOrderID)
	if err != nil {
		return pendingResult(p)
	}
	if found := observe(order, p.ProviderOrderID, p.Checkout); found.status != "" {
		return s.applyObservation(ctx, conn, p, found)
	}
	unit, valid := verifiedPurchase(order, p.ProviderOrderID, p.Checkout)
	if !valid || len(unit.Payments.Captures) > 0 {
		if p.Status == "approval_required" {
			return Result{}, review
		}
		return pendingResult(p)
	}
	if operation == create && !p.captureRetryExpired {
		if result, ok := checkoutResult(order, p); ok && p.Status != "capture_pending" {
			return result, nil
		}
	}
	if operation != capture || order.Status != "APPROVED" || p.Status != "capture_uncertain" {
		return pendingResult(p)
	}
	if err := openCaptureWindow(ctx, conn, p.ID); err != nil {
		return Result{}, err
	}
	response, err := s.provider.CapturePayment(ctx, p.ProviderOrderID, p.CaptureKey)
	if err == nil {
		if found := observe(response, p.ProviderOrderID, p.Checkout); found.status == "completed" || found.status == "capture_pending" {
			return s.applyObservation(ctx, conn, p, found)
		}
	}
	// The order GET also resolves already-captured responses and lost acknowledgements.
	if ctx.Err() == nil {
		if order, err := s.provider.GetPaymentStatus(ctx, p.ProviderOrderID); err == nil {
			if found := observe(order, p.ProviderOrderID, p.Checkout); found.status != "" {
				return s.applyObservation(ctx, conn, p, found)
			}
		}
	}
	if errors.Is(err, ErrFundingDeclined) {
		return Result{}, fundingDeclined
	}
	return pendingResult(p)
}

func pendingResult(p attempt) (Result, error) {
	if p.captureRetryExpired && p.Status == "capture_uncertain" {
		return Result{}, review
	}
	return Result{Status: "processing"}, nil
}

func (s *Service) applyObservation(ctx context.Context, conn *pgxpool.Conn, p attempt, found observation) (Result, error) {
	if found.status == "completed" {
		if p.Status == "approval_required" {
			return Result{}, review
		}
		if err := confirm(ctx, conn, p, found.captureID); err != nil {
			return Result{}, err
		}
		return Result{Status: "paid"}, nil
	}
	if found.status == "capture_pending" && p.Status == "approval_required" {
		return Result{}, review
	}
	_, err := conn.Exec(ctx, `
		UPDATE payments SET status = $2, updated_at = GREATEST(updated_at, clock_timestamp()),
			next_check_at = CASE WHEN $2 = 'failed' THEN NULL ELSE next_check_at END
		WHERE id = $1`, p.ID, found.status)
	if err != nil {
		return Result{}, err
	}
	if found.status == "failed" {
		return Result{Status: "failed"}, nil
	}
	return Result{Status: "processing"}, nil
}

func resultCode(result Result) int {
	if result.Status == "processing" {
		return http.StatusAccepted
	}
	return http.StatusOK
}
