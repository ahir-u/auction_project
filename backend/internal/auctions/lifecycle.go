package auctions

import (
	"context"
	"errors"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	staleDraftRevision    = &httpapi.Problem{Status: 409, Code: "stale_draft_revision", Message: "This draft changed. Refresh and review its terms before publishing."}
	auctionNotDraft       = &httpapi.Problem{Status: 409, Code: "auction_not_draft", Message: "Only draft auctions can be edited or published."}
	listingUnavailable    = &httpapi.Problem{Status: 409, Code: "listing_unavailable", Message: "This listing is reserved or sold."}
	listingAlreadyActive  = &httpapi.Problem{Status: 409, Code: "listing_already_active", Message: "This listing already has an active auction."}
	auctionNotCancellable = &httpapi.Problem{Status: 409, Code: "auction_not_cancellable", Message: "This auction cannot be cancelled in its current state."}
	auctionExpired        = &httpapi.Problem{Status: 409, Code: "auction_expired", Message: "This auction has reached its deadline."}
	auctionHasBids        = &httpapi.Problem{Status: 409, Code: "auction_has_bids", Message: "An auction with accepted bids cannot be cancelled."}
)

type lockedAuction struct {
	Status string
	terms
	EndsAt       *time.Time
	ListingID    int64
	HighestBidID *int64
	UpdatedAt    time.Time
}

func lockAuction(ctx context.Context, tx pgx.Tx, user auth.User, id int64) (marketplace.Listing, lockedAuction, error) {
	var listingID int64
	var auction lockedAuction
	if err := tx.QueryRow(ctx, "SELECT listing_id FROM auctions WHERE id = $1", id).Scan(&listingID); err != nil {
		return marketplace.Listing{}, auction, err
	}
	listing, err := marketplace.LockSellerListing(ctx, tx, user, listingID)
	if err != nil {
		return listing, auction, err
	}
	auction, err = lockAuctionRow(ctx, tx, id)
	if err == nil && auction.ListingID != listing.ID {
		err = pgx.ErrNoRows
	}
	return listing, auction, err
}

func lockAuctionRow(ctx context.Context, tx pgx.Tx, id int64) (lockedAuction, error) {
	var auction lockedAuction
	err := tx.QueryRow(ctx, `
		SELECT status, format, starting_price_cents, COALESCE(minimum_increment_cents, 0),
			duration_seconds, ends_at, listing_id, current_highest_bid_id, updated_at
		FROM auctions WHERE id = $1 FOR UPDATE`, id).
		Scan(&auction.Status, &auction.Format, &auction.StartingPrice, &auction.MinimumIncrement,
			&auction.Duration, &auction.EndsAt, &auction.ListingID, &auction.HighestBidID, &auction.UpdatedAt)
	return auction, err
}

func (s *Service) createDraft(ctx context.Context, user auth.User, listingID int64, input terms) (sellerAuction, error) {
	var created sellerAuction
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := marketplace.LockSellerListing(ctx, tx, user, listingID); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `
			INSERT INTO auctions (listing_id, format, starting_price_cents, minimum_increment_cents, duration_seconds)
			VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			listingID, input.Format, input.StartingPrice, input.MinimumIncrement, input.Duration).Scan(&id)
		if err != nil {
			return err
		}
		created, err = scanSellerAuction(tx.QueryRow(ctx, sellerAuctionQuery+" WHERE a.id = $1", id))
		return err
	})
	return created, err
}

func (s *Service) updateAuction(ctx context.Context, user auth.User, id int64, change auctionChange) (sellerAuction, error) {
	var updated sellerAuction
	var statusChanged bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		listing, auction, err := lockAuction(ctx, tx, user, id)
		if err != nil {
			return err
		}
		if err := change(ctx, tx, user.ID, id, listing, auction); err != nil {
			return err
		}
		updated, err = scanSellerAuction(tx.QueryRow(ctx, sellerAuctionQuery+" WHERE a.id = $1", id))
		statusChanged = updated.Status != auction.Status
		return err
	})
	if err == nil && statusChanged {
		s.auctionChanged(id)
	}
	return updated, err
}

type auctionChange func(context.Context, pgx.Tx, int64, int64, marketplace.Listing, lockedAuction) error

func (p termsPatch) update(ctx context.Context, tx pgx.Tx, _ int64, id int64, _ marketplace.Listing, auction lockedAuction) error {
	if auction.Status != "draft" {
		return auctionNotDraft
	}
	if err := p.apply(&auction.terms); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		UPDATE auctions SET format = $2, starting_price_cents = $3, minimum_increment_cents = $4,
			duration_seconds = $5, updated_at = GREATEST(clock_timestamp(), updated_at + INTERVAL '1 microsecond')
		WHERE id = $1`, id, auction.Format, auction.StartingPrice, auction.MinimumIncrement, auction.Duration)
	return err
}

type publication struct {
	ExpectedRevision time.Time `json:"expected_revision"`
}

func (p publication) publish(ctx context.Context, tx pgx.Tx, actor, id int64, listing marketplace.Listing, auction lockedAuction) error {
	switch {
	case auction.Status != "draft":
		return auctionNotDraft
	case !p.ExpectedRevision.Equal(auction.UpdatedAt):
		return staleDraftRevision
	case auction.Format != "english":
		return unsupportedFormat
	case auction.StartingPrice > orders.PaymentLimitCents || auction.MinimumIncrement > orders.PaymentLimitCents-auction.StartingPrice:
		return httpapi.Invalid("The starting price plus one minimum increment must fit within the USD 10,000 auction limit.")
	case listing.SaleState != "available":
		return listingUnavailable
	}
	var active bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM auctions WHERE listing_id = $1 AND status = 'active')",
		listing.ID).Scan(&active); err != nil {
		return err
	}
	if active {
		return listingAlreadyActive
	}
	snapshot, err := captureSnapshot(ctx, tx, listing.ID)
	if err != nil {
		return err
	}
	var startedAt time.Time
	err = tx.QueryRow(ctx, `
		WITH publication AS MATERIALIZED (SELECT clock_timestamp() AS at)
		UPDATE auctions a SET status = 'active', starts_at = p.at, updated_at = p.at,
			ends_at = p.at + make_interval(secs => a.duration_seconds), listing_snapshot = $2
		FROM publication p WHERE a.id = $1
		RETURNING a.starts_at`, id, snapshot).Scan(&startedAt)
	var dbError *pgconn.PgError
	if errors.As(err, &dbError) && dbError.Code == "23505" && dbError.ConstraintName == "auctions_one_active_per_listing_uq" {
		return listingAlreadyActive
	}
	if err != nil {
		return err
	}
	return recordEvent(ctx, tx, id, &actor, "auction_published", map[string]string{"from_status": "draft"}, startedAt)
}

func cancel(ctx context.Context, tx pgx.Tx, actor, id int64, _ marketplace.Listing, auction lockedAuction) error {
	if auction.Status != "draft" && auction.Status != "active" {
		return auctionNotCancellable
	}
	var closedAt time.Time
	var hasBids bool
	err := tx.QueryRow(ctx, `
		SELECT clock_timestamp(), $2 = 'active' AND EXISTS (SELECT 1 FROM bids WHERE auction_id = $1)`,
		id, auction.Status).Scan(&closedAt, &hasBids)
	if err != nil {
		return err
	}
	reason := "draft_discarded"
	if auction.Status == "active" {
		if !closedAt.Before(*auction.EndsAt) {
			return auctionExpired
		}
		if hasBids {
			return auctionHasBids
		}
		reason = "seller_cancelled"
	}
	_, err = tx.Exec(ctx, `
		UPDATE auctions SET status = 'cancelled', closed_at = $2, updated_at = $2, cancellation_reason = $3
		WHERE id = $1`, id, closedAt, reason)
	if err != nil {
		return err
	}
	return recordEvent(ctx, tx, id, &actor, "auction_cancelled",
		map[string]string{"from_status": auction.Status, "reason": reason}, closedAt)
}

func recordEvent(ctx context.Context, tx pgx.Tx, id int64, actor *int64, eventType string, details map[string]string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO auction_events (auction_id, actor_user_id, event_type, details, created_at)
		VALUES ($1, $2, $3, $4, $5)`, id, actor, eventType, details, at)
	return err
}
