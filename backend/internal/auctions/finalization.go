package auctions

import (
	"context"
	"errors"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/notifications"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/jackc/pgx/v5"
)

var nonAvailableListing = errors.New("active auction listing is not available")

func (s *Service) finalizeAuction(ctx context.Context, id int64) (bool, error) {
	var listingID int64
	err := s.db.QueryRow(ctx, "SELECT listing_id FROM auctions WHERE id = $1", id).Scan(&listingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var finalized bool
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var storefrontID int64
		if err := tx.QueryRow(ctx, `
			SELECT sf.id FROM storefronts sf JOIN listings l ON l.storefront_id = sf.id
			WHERE l.id = $1 FOR KEY SHARE OF sf`, listingID).Scan(&storefrontID); err != nil {
			return err
		}
		var saleState string
		if err := tx.QueryRow(ctx, "SELECT sale_state FROM listings WHERE id = $1 AND storefront_id = $2 FOR UPDATE", listingID, storefrontID).
			Scan(&saleState); err != nil {
			return err
		}
		auction, err := lockAuctionRow(ctx, tx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if auction.ListingID != listingID || auction.Status != "active" || auction.Format != "english" {
			return nil
		}
		var resolvedAt time.Time
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&resolvedAt); err != nil {
			return err
		}
		if resolvedAt.Before(*auction.EndsAt) {
			return nil
		}
		if saleState != "available" {
			return nonAvailableListing
		}

		price, err := resolveFinalPrice(ctx, tx, id, auction.HighestBidID)
		if err != nil {
			return err
		}
		outcome := "unsold"
		if auction.HighestBidID != nil {
			outcome = "winner_selected"
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO auction_results (auction_id, outcome, winning_bid_id, final_price_cents, resolved_at)
			VALUES ($1, $2, $3, $4, $5)`, id, outcome, auction.HighestBidID, price, resolvedAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE auctions SET status = 'ended', closed_at = $2, updated_at = $2 WHERE id = $1`, id, resolvedAt); err != nil {
			return err
		}
		details := map[string]string{"outcome": outcome}
		if auction.HighestBidID != nil {
			if _, err := tx.Exec(ctx, `
				UPDATE listings SET sale_state = 'reserved', updated_at = $2 WHERE id = $1`, listingID, resolvedAt); err != nil {
				return err
			}
			if err := orders.CreateForWinner(ctx, tx, id); err != nil {
				return err
			}
			details["winning_bid_id"] = httpapi.IDString(*auction.HighestBidID)
		}
		if err := recordEvent(ctx, tx, id, nil, "auction_finalized", details, resolvedAt); err != nil {
			return err
		}
		if err := notifications.RecordAuctionResult(ctx, tx, id, listingID, outcome, price, resolvedAt); err != nil {
			return err
		}
		finalized = true
		return nil
	})
	if err == nil && finalized {
		s.auctionChanged(id)
	}
	return finalized && err == nil, err
}

func resolveFinalPrice(ctx context.Context, tx pgx.Tx, auctionID int64, highestBidID *int64) (*int64, error) {
	var ledgerID, amount int64
	err := tx.QueryRow(ctx, `
		SELECT id, amount_cents FROM bids WHERE auction_id = $1
		ORDER BY amount_cents DESC, accepted_at ASC, id ASC LIMIT 1`, auctionID).Scan(&ledgerID, &amount)
	if errors.Is(err, pgx.ErrNoRows) {
		if highestBidID != nil {
			return nil, inconsistentLedger
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if highestBidID == nil || ledgerID != *highestBidID || amount < 1 || amount > maxSafeCents {
		return nil, inconsistentLedger
	}
	return &amount, nil
}
