package auctions

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/notifications"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxSafeCents = 1<<53 - 1

var (
	bidKeyPattern               = regexp.MustCompile(`^[A-Za-z0-9._~-]{8,128}$`)
	emailVerificationRequired   = &httpapi.Problem{Status: 403, Code: "email_verification_required", Message: "Verify your email address before bidding."}
	buyerAuthenticationRequired = &httpapi.Problem{Status: 401, Code: "authentication_required", Message: "Log in to continue."}
	auctionNotActive            = &httpapi.Problem{Status: 409, Code: "auction_not_active", Message: "This auction is not accepting new bids."}
	bidTooLow                   = &httpapi.Problem{Status: 409, Code: "bid_too_low", Message: "This bid is below the minimum. Refresh the auction for the current minimum."}
	bidLimitReached             = &httpapi.Problem{Status: 409, Code: "bid_limit_reached", Message: "The next bid would exceed the supported price range."}
	alreadyHighestBidder        = &httpapi.Problem{Status: 409, Code: "already_highest_bidder", Message: "You already hold the highest bid."}
	idempotencyConflict         = &httpapi.Problem{Status: 409, Code: "idempotency_conflict", Message: "This idempotency key was already accepted with a different amount."}
	bidRetryable                = &httpapi.Problem{Status: 503, Code: "bid_retryable", Message: "Acceptance could not be confirmed. Retry with the same amount and idempotency key."}
	inconsistentLedger          = errors.New("auction highest-bid pointer disagrees with the bid ledger")
)

type acceptedBid struct {
	ID         int64     `json:"id,string"`
	AuctionID  int64     `json:"auction_id,string"`
	Amount     int64     `json:"amount_cents"`
	AcceptedAt time.Time `json:"accepted_at"`
}

func (s *Service) submitBid(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !bidKeyPattern.MatchString(keys[0]) {
		httpapi.WriteFailure(w, r, httpapi.Invalid("Send one Idempotency-Key with 8–128 ASCII letters, digits or . _ ~ -."))
		return
	}
	var input struct {
		Amount int64 `json:"amount_cents"`
	}
	if err := httpapi.ReadJSON(w, r, &input); err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	if input.Amount < 1 || input.Amount > maxSafeCents {
		httpapi.WriteFailure(w, r, httpapi.Invalid("The bid must be an integer between 1 and 9,007,199,254,740,991 cents."))
		return
	}

	user, _ := auth.UserFromContext(r.Context())
	bid, replayed, err := s.placeBid(r.Context(), id, user.ID, keys[0], input.Amount)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	httpapi.WriteJSON(w, status, bid)
}

func lockEligibleBuyer(ctx context.Context, tx pgx.Tx, id int64) error {
	var lockedID int64
	err := tx.QueryRow(ctx, "SELECT id FROM users WHERE id = $1 FOR SHARE", id).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return buyerAuthenticationRequired
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, "SELECT user_id FROM buyer_profiles WHERE user_id = $1 FOR SHARE", id).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpapi.PermissionDenied
	}
	if err != nil {
		return err
	}

	var account, status string
	var verified bool
	err = tx.QueryRow(ctx, "SELECT account_type, status, email_verified_at IS NOT NULL FROM users WHERE id = $1", id).
		Scan(&account, &status, &verified)
	switch {
	case err != nil:
		return err
	case status != "active":
		return buyerAuthenticationRequired
	case account != "buyer":
		return httpapi.PermissionDenied
	case !verified:
		return emailVerificationRequired
	default:
		return nil
	}
}

func lockAuctionStorefront(ctx context.Context, tx pgx.Tx, id int64) (int64, error) {
	var storefrontID int64
	err := tx.QueryRow(ctx, "SELECT sf.id "+publicAuctionSource+" WHERE a.id = $1 FOR SHARE OF sf", id).
		Scan(&storefrontID)
	return storefrontID, err
}

func (s *Service) placeBid(ctx context.Context, id, bidderID int64, key string, amount int64) (acceptedBid, bool, error) {
	bid := acceptedBid{AuctionID: id}
	var replayed, writing bool
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if err := lockEligibleBuyer(ctx, tx, bidderID); err != nil {
			return err
		}
		storefrontID, err := lockAuctionStorefront(ctx, tx, id)
		if err != nil {
			return err
		}
		auction, err := lockAuctionRow(ctx, tx, id)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `
			SELECT id, amount_cents, accepted_at FROM bids
			WHERE auction_id = $1 AND bidder_id = $2 AND idempotency_key = $3`, id, bidderID, key).
			Scan(&bid.ID, &bid.Amount, &bid.AcceptedAt)
		switch {
		case err == nil:
			if bid.Amount != amount {
				return idempotencyConflict
			}
			replayed = true
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if amount > orders.PaymentLimitCents {
			return bidLimitReached
		}
		if auction.Format != "english" {
			return unsupportedFormat
		}
		var visible, available bool
		err = tx.QueryRow(ctx, `
			SELECT sf.status = 'active', l.sale_state = 'available'
			FROM listings l JOIN storefronts sf ON sf.id = l.storefront_id
			WHERE l.id = $1 AND sf.id = $2`, auction.ListingID, storefrontID).Scan(&visible, &available)
		if err != nil {
			return err
		}
		if !visible {
			return httpapi.NotFound
		}
		if auction.Status != "active" || !available {
			return auctionNotActive
		}
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&bid.AcceptedAt); err != nil {
			return err
		}
		if !bid.AcceptedAt.Before(*auction.EndsAt) {
			return auctionExpired
		}
		previousBidder, err := validateBidPrice(ctx, tx, auction, id, bidderID, amount)
		if err != nil {
			return err
		}
		bid.Amount = amount
		err = tx.QueryRow(ctx, `
			INSERT INTO bids (auction_id, bidder_id, idempotency_key, amount_cents, accepted_at)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`, id, bidderID, key, amount, bid.AcceptedAt).Scan(&bid.ID)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE auctions SET current_highest_bid_id = $2, updated_at = $3 WHERE id = $1`,
			id, bid.ID, bid.AcceptedAt); err != nil {
			return err
		}
		if err := recordEvent(ctx, tx, id, &bidderID, "bid_accepted",
			map[string]string{"bid_id": httpapi.IDString(bid.ID)}, bid.AcceptedAt); err != nil {
			return err
		}
		if previousBidder != nil {
			if err := notifications.RecordOutbid(ctx, tx, id, *previousBidder, amount, bid.AcceptedAt); err != nil {
				return err
			}
		}
		writing = true
		return nil
	})
	if err != nil && (writing || retryableBidError(err)) {
		return acceptedBid{}, false, bidRetryable
	}
	if err == nil && writing {
		s.auctionChanged(id)
	}
	return bid, replayed, err
}

func retryableBidError(err error) bool {
	var dbError *pgconn.PgError
	if errors.As(err, &dbError) {
		switch dbError.Code {
		case "40001", "40P01", "55P03", "57014":
			return true
		}
	}
	return errors.Is(err, context.DeadlineExceeded)
}

func validateBidPrice(ctx context.Context, tx pgx.Tx, auction lockedAuction, id, bidderID, amount int64) (*int64, error) {
	var highest, previousBidder *int64
	if auction.HighestBidID != nil {
		var previousAmount int64
		err := tx.QueryRow(ctx, "SELECT bidder_id, amount_cents FROM bids WHERE auction_id = $1 AND id = $2",
			id, *auction.HighestBidID).Scan(&previousBidder, &previousAmount)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, inconsistentLedger
		}
		if err != nil {
			return nil, err
		}
		if *previousBidder == bidderID {
			return nil, alreadyHighestBidder
		}
		highest = &previousAmount
	} else {
		var hasBids bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM bids WHERE auction_id = $1)", id).Scan(&hasBids); err != nil {
			return nil, err
		}
		if hasBids {
			return nil, inconsistentLedger
		}
	}

	minimum := minimumBid(auction.StartingPrice, auction.MinimumIncrement, highest)
	if minimum == nil {
		return nil, bidLimitReached
	}
	if amount < *minimum {
		return nil, bidTooLow
	}
	return previousBidder, nil
}

func minimumBid(start, increment int64, highest *int64) *int64 {
	if highest == nil {
		if start < 1 || start > orders.PaymentLimitCents {
			return nil
		}
		return &start
	}
	if *highest < 1 || *highest > orders.PaymentLimitCents || increment < 1 || increment > orders.PaymentLimitCents-*highest {
		return nil
	}
	minimum := *highest + increment
	return &minimum
}
