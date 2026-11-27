package payments

import (
	"context"
	"errors"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/notifications"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type attempt struct {
	Checkout
	ID, listingID, auctionID, buyerID int64
	Status, orderStatus               string
	ProviderOrderID, ApprovalURL      string
	CreateKey, CaptureKey             string
	retryAfter, createRetryUntil, now time.Time
	nextCheck                         *time.Time
	captureRetryExpired               bool
	checkCount                        int
}

func lockBuyer(ctx context.Context, tx pgx.Tx, id int64) error {
	var verified bool
	err := tx.QueryRow(ctx, `
		SELECT email_verified_at IS NOT NULL FROM users
		WHERE id = $1 AND account_type = 'buyer' AND status = 'active' FOR SHARE`, id).Scan(&verified)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.PermissionDenied
	}
	if err != nil {
		return err
	}
	var buyerID int64
	if err := tx.QueryRow(ctx, "SELECT user_id FROM buyer_profiles WHERE user_id = $1 FOR SHARE", id).Scan(&buyerID); err != nil {
		return err
	}
	if !verified {
		return verifyEmail
	}
	return nil
}

func lockOrder(ctx context.Context, tx pgx.Tx, id, actor int64, p *attempt) (string, error) {
	err := tx.QueryRow(ctx, `
		SELECT a.listing_id FROM orders o JOIN auctions a ON a.id = o.auction_id
		WHERE o.id = $1 AND ($2::bigint = 0 OR o.buyer_id = $2)`, id, actor).Scan(&p.listingID)
	if err != nil {
		return "", err
	}
	var saleState string
	if err := tx.QueryRow(ctx, "SELECT sale_state FROM listings WHERE id = $1 FOR NO KEY UPDATE", p.listingID).Scan(&saleState); err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `
		SELECT status, auction_id, buyer_id, amount_cents, currency_code
		FROM orders WHERE id = $1 FOR NO KEY UPDATE`, id).
		Scan(&p.orderStatus, &p.auctionID, &p.buyerID, &p.AmountCents, &p.Currency)
	return saleState, err
}

func (s *Service) prepare(ctx context.Context, conn *pgxpool.Conn, actor, id int64, operation, token string) (attempt, error) {
	p := attempt{Checkout: Checkout{OrderID: id}}
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if actor != 0 {
			if err := lockBuyer(ctx, tx, actor); err != nil {
				return err
			}
		}
		saleState, err := lockOrder(ctx, tx, id, actor, &p)
		if err != nil {
			return err
		}
		if p.orderStatus == "paid" {
			if operation == capture {
				var matches bool
				err = tx.QueryRow(ctx, `SELECT provider_order_id = $2 FROM payments
					WHERE order_id = $1 AND status = 'completed'`, id, token).Scan(&matches)
				if err != nil {
					return err
				}
				if !matches {
					return invalidToken
				}
			}
			return nil
		}
		if saleState != "reserved" {
			return paymentUnavailable
		}
		if p.AmountCents > orders.PaymentLimitCents {
			return aboveLimit
		}
		err = tx.QueryRow(ctx, `
			SELECT id, status, merchant_id, COALESCE(provider_order_id, ''), COALESCE(approval_url, ''),
				create_request_id::text, capture_request_id::text, retry_after, create_retry_until,
				next_check_at, check_count, clock_timestamp(),
				COALESCE(capture_retry_until <= clock_timestamp(), false)
			FROM payments WHERE order_id = $1 ORDER BY id DESC LIMIT 1 FOR NO KEY UPDATE`, id).
			Scan(&p.ID, &p.Status, &p.MerchantID, &p.ProviderOrderID, &p.ApprovalURL, &p.CreateKey, &p.CaptureKey,
				&p.retryAfter, &p.createRetryUntil, &p.nextCheck, &p.checkCount, &p.now, &p.captureRetryExpired)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.Status == "failed") {
			if operation == create {
				p.MerchantID = s.provider.MerchantID()
				return insertAttempt(ctx, tx, &p)
			}
			if p.Status == "failed" && operation == reconcile {
				return nil
			}
			return noAttempt
		}
		if err != nil {
			return err
		}
		if p.MerchantID != s.provider.MerchantID() {
			return review
		}
		if operation == capture && (p.ProviderOrderID == "" || token != p.ProviderOrderID) {
			return invalidToken
		}
		if p.Status == "creating" && !p.now.Before(p.createRetryUntil) {
			return review
		}
		if operation == reconcile && p.Status == "creating" {
			return noAttempt
		}
		if actor == 0 && (p.nextCheck == nil || p.now.Before(*p.nextCheck)) {
			return noAttempt
		}
		if p.now.Before(p.retryAfter) {
			return throttled
		}
		if operation == capture && p.Status == "approval_required" {
			p.Status = "capture_uncertain"
			_, err := tx.Exec(ctx, `
				WITH instant AS MATERIALIZED (SELECT GREATEST(clock_timestamp(), updated_at) AS at FROM payments WHERE id = $1)
				UPDATE payments SET status = $2, updated_at = instant.at, capture_started_at = instant.at,
					next_check_at = instant.at + INTERVAL '5 seconds'
				FROM instant WHERE id = $1`, p.ID, p.Status)
			if err != nil {
				return err
			}
			next := p.now.Add(5 * time.Second)
			p.nextCheck = &next
		}
		return scheduleCheck(ctx, tx, p)
	})
	return p, err
}

func insertAttempt(ctx context.Context, tx pgx.Tx, p *attempt) error {
	p.Status, p.ProviderOrderID, p.ApprovalURL = "creating", "", ""
	return tx.QueryRow(ctx, `
		WITH instant AS MATERIALIZED (SELECT GREATEST(clock_timestamp(), created_at) AS at FROM orders WHERE id = $1)
		INSERT INTO payments (order_id, provider, merchant_id, create_request_id, capture_request_id,
			create_retry_until, retry_after, amount_cents, currency_code, status, created_at, updated_at)
		SELECT $1, 'paypal', $2, gen_random_uuid(), gen_random_uuid(), instant.at + INTERVAL '5 hours 50 minutes',
			instant.at + INTERVAL '2 seconds', $3, $4, 'creating', instant.at, instant.at FROM instant
		RETURNING id, create_request_id::text, capture_request_id::text`,
		p.OrderID, p.MerchantID, p.AmountCents, p.Currency).Scan(&p.ID, &p.CreateKey, &p.CaptureKey)
}

func scheduleCheck(ctx context.Context, tx pgx.Tx, p attempt) error {
	if p.nextCheck != nil && !p.now.Before(*p.nextCheck) {
		count := min(p.checkCount+1, 10)
		delaySeconds := min(5<<count, 300)
		_, err := tx.Exec(ctx, `
			UPDATE payments SET retry_after = GREATEST(created_at, clock_timestamp()) + INTERVAL '2 seconds',
				next_check_at = GREATEST(created_at, clock_timestamp()) + make_interval(secs => $2),
				check_count = $3 WHERE id = $1`, p.ID, float64(delaySeconds), count)
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE payments SET retry_after = GREATEST(created_at, clock_timestamp()) + INTERVAL '2 seconds' WHERE id = $1`, p.ID)
	return err
}

func openCaptureWindow(ctx context.Context, conn *pgxpool.Conn, attemptID int64) error {
	updated, err := conn.Exec(ctx, `
		UPDATE payments SET capture_retry_until = COALESCE(capture_retry_until,
			GREATEST(capture_started_at, clock_timestamp()) + INTERVAL '5 hours 50 minutes')
		WHERE id = $1 AND status = 'capture_uncertain'
			AND (capture_retry_until IS NULL OR clock_timestamp() < capture_retry_until)`, attemptID)
	if err != nil {
		return err
	}
	if updated.RowsAffected() == 0 {
		return review
	}
	return nil
}

func confirm(ctx context.Context, conn *pgxpool.Conn, p attempt, captureID string) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		var target attempt
		listingStatus, err := lockOrder(ctx, tx, p.OrderID, 0, &target)
		if err != nil {
			return err
		}
		var status, providerID string
		var savedCapture *string
		var at time.Time
		err = tx.QueryRow(ctx, `
			SELECT status, provider_order_id, provider_capture_id, GREATEST(updated_at, clock_timestamp())
			FROM payments WHERE id = $1 AND order_id = $2 FOR NO KEY UPDATE`, p.ID, p.OrderID).
			Scan(&status, &providerID, &savedCapture, &at)
		if err != nil {
			return err
		}
		if target.orderStatus == "paid" && status == "completed" && savedCapture != nil && *savedCapture == captureID {
			return nil
		}
		if target.orderStatus != "awaiting_payment" || listingStatus != "reserved" || providerID != p.ProviderOrderID ||
			(status != "capture_uncertain" && status != "capture_pending") {
			return paymentUnavailable
		}
		if _, err := tx.Exec(ctx, `
			UPDATE payments SET status = 'completed', provider_capture_id = $2, completed_at = $3,
				updated_at = $3, next_check_at = NULL, approval_url = NULL WHERE id = $1`, p.ID, captureID, at); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE orders SET status = 'paid', paid_at = $2, updated_at = $2 WHERE id = $1", p.OrderID, at); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE listings SET sale_state = 'sold', updated_at = GREATEST(updated_at, $2) WHERE id = $1",
			target.listingID, at); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auction_events (auction_id, event_type, details, created_at)
			VALUES ($1, 'payment_completed', jsonb_build_object('order_id', $2::text, 'payment_id', $3::text), $4)`,
			target.auctionID, httpapi.IDString(p.OrderID), httpapi.IDString(p.ID), at); err != nil {
			return err
		}
		return notifications.RecordPaymentCompleted(ctx, tx, p.OrderID, target.auctionID, target.listingID,
			target.buyerID, target.AmountCents, at)
	})
}
