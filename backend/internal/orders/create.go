package orders

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

const PaymentLimitCents = 1_000_000

func CreateForWinner(ctx context.Context, tx pgx.Tx, auctionID int64) error {
	inserted, err := tx.Exec(ctx, `
		INSERT INTO orders (auction_id, buyer_id, storefront_id, amount_cents, currency_code, created_at, updated_at)
		SELECT r.auction_id, b.bidder_id, l.storefront_id, r.final_price_cents, a.currency_code, r.resolved_at, r.resolved_at
		FROM auction_results r
		JOIN auctions a ON a.id = r.auction_id
		JOIN listings l ON l.id = a.listing_id
		JOIN bids b ON b.auction_id = r.auction_id AND b.id = r.winning_bid_id
		WHERE r.auction_id = $1 AND r.outcome = 'winner_selected'`, auctionID)
	if err != nil {
		return err
	}
	if inserted.RowsAffected() != 1 {
		return errors.New("winning auction did not produce an order")
	}
	return nil
}
