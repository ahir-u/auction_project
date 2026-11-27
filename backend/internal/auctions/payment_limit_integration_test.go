package auctions

import (
	"testing"

	"github.com/ahir-u/auction_project/backend/internal/orders"
)

func TestPublishCapAndHistoricalBidReplay(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	f.verifiedBuyer("second")

	draft := f.draft("owner", f.listing("owner", "High starting price", "dice").ID, orders.PaymentLimitCents)
	f.request("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 400)

	auction := f.openBidAuction()
	reply := f.bid("first", auction.ID, "above-limit-key", orders.PaymentLimitCents+1)
	checkStatus(t, reply, 409)
	errorCode(t, reply, "bid_limit_reached")
	checkStatus(t, f.bid("first", auction.ID, "at-limit-key", orders.PaymentLimitCents), 201)
	reply = f.bid("second", auction.ID, "after-limit-key", orders.PaymentLimitCents)
	checkStatus(t, reply, 409)
	errorCode(t, reply, "bid_limit_reached")

	legacy := f.openBidAuction()
	const legacyAmount = orders.PaymentLimitCents + 1
	f.exec(`WITH accepted AS (
		INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
		VALUES ($1, $2, $3, 'legacy-price-key', clock_timestamp()) RETURNING id
	) UPDATE auctions SET current_highest_bid_id = accepted.id FROM accepted WHERE auctions.id = $1`,
		legacy.ID, first.ID, legacyAmount)

	replayed := f.bid("first", legacy.ID, "legacy-price-key", legacyAmount)
	checkStatus(t, replayed, 200)
	if got := decode[acceptedBid](t, replayed).Amount; got != legacyAmount {
		t.Fatalf("historical replay changed price to %d", got)
	}
}
