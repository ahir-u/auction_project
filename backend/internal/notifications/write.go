package notifications

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func RecordOutbid(ctx context.Context, tx pgx.Tx, auctionID, previousBidder, amount int64, at time.Time) error {
	payload, err := publishedAuctionPayload(ctx, tx, auctionID)
	if err != nil {
		return err
	}
	payload.Amount = &amount
	_, err = tx.Exec(ctx, `
		INSERT INTO notifications (user_id, event_type, payload, created_at)
		VALUES ($1, 'outbid', $2, $3)`, previousBidder, payload, at)
	return err
}

func RecordAuctionResult(ctx context.Context, tx pgx.Tx, auctionID, listingID int64, outcome string, price *int64, at time.Time) error {
	payload, err := publishedAuctionPayload(ctx, tx, auctionID)
	if err != nil {
		return err
	}
	winnerPayload := payload
	winnerPayload.Amount = price
	sellerPayload := winnerPayload
	sellerPayload.Outcome = outcome

	_, err = tx.Exec(ctx, `
		WITH winner AS (
			SELECT b.bidder_id FROM auction_results r
			JOIN bids b ON b.auction_id = r.auction_id AND b.id = r.winning_bid_id
			WHERE r.auction_id = $1
		), participants AS (
			SELECT DISTINCT bidder_id FROM bids WHERE auction_id = $1
		)
		INSERT INTO notifications (user_id, event_type, payload, created_at)
		SELECT p.bidder_id,
			CASE WHEN w.bidder_id IS NULL THEN 'auction_lost' ELSE 'auction_won' END,
			CASE WHEN w.bidder_id IS NULL THEN $3::jsonb ELSE $4::jsonb END, $6::timestamptz
		FROM participants p LEFT JOIN winner w USING (bidder_id)
		UNION ALL
		SELECT sp.user_id, 'seller_auction_ended', $5::jsonb, $6::timestamptz
		FROM listings l
		JOIN storefronts sf ON sf.id = l.storefront_id
		JOIN seller_profiles sp ON sp.storefront_id = sf.id
		JOIN users u ON u.id = sp.user_id
		WHERE l.id = $2 AND sf.status = 'active' AND sp.membership_status = 'active'
			AND u.status = 'active' AND u.account_type = 'seller'
			AND (sp.role = 'owner' OR sp.user_id = l.created_by_seller_id)`,
		auctionID, listingID, payload, winnerPayload, sellerPayload, at)
	return err
}

func publishedAuctionPayload(ctx context.Context, tx pgx.Tx, id int64) (auctionPayload, error) {
	payload := auctionPayload{AuctionID: id}
	err := tx.QueryRow(ctx, `
		SELECT listing_snapshot->>'title', currency_code FROM auctions WHERE id = $1`, id).
		Scan(&payload.ListingTitle, &payload.Currency)
	return payload, err
}

func RecordPaymentCompleted(ctx context.Context, tx pgx.Tx, orderID, auctionID, listingID, buyerID, amount int64, at time.Time) error {
	payload, err := publishedAuctionPayload(ctx, tx, auctionID)
	if err != nil {
		return err
	}
	payload.Amount = &amount
	payload.OrderID = &orderID
	_, err = tx.Exec(ctx, `
		INSERT INTO notifications (user_id, event_type, payload, created_at)
		SELECT $1::bigint, 'payment_completed', $3::jsonb, $4::timestamptz
		UNION ALL
		SELECT sp.user_id, 'seller_payment_received', $3::jsonb, $4::timestamptz
		FROM listings l
		JOIN seller_profiles sp ON sp.storefront_id = l.storefront_id
		JOIN users u ON u.id = sp.user_id
		WHERE l.id = $2 AND sp.membership_status = 'active'
			AND u.status = 'active' AND u.account_type = 'seller'
			AND (sp.role = 'owner' OR sp.user_id = l.created_by_seller_id)`,
		buyerID, listingID, payload, at)
	return err
}
