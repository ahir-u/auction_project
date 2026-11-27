package auctions

import (
	"strconv"
	"testing"
	"time"
)

func TestPublicationRequiresCurrentRevision(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	draft := f.draft("owner", f.listing("owner", "Revision lot", "dice").ID, 2500)
	path := auctionPath(draft.ID)
	f.request("owner", "POST", path+"/publish", nil, 400)
	f.request("owner", "POST", path+"/publish", map[string]string{"expected_revision": "invalid"}, 400)
	edited := decode[sellerAuction](t, f.request("owner", "PATCH", path, map[string]int{"starting_price_cents": 3500}, 200))
	if !edited.UpdatedAt.After(draft.UpdatedAt) {
		t.Fatal("editing did not advance the revision")
	}
	errorCode(t, f.request("owner", "POST", path+"/publish", map[string]time.Time{"expected_revision": draft.UpdatedAt}, 409), "stale_draft_revision")
	assertAuctionState(t, f, draft.ID, "draft", 0)
	published := decode[sellerAuction](t, f.request("owner", "POST", path+"/publish",
		map[string]time.Time{"expected_revision": edited.UpdatedAt}, 200))
	if published.Status != "active" || published.StartingPrice != 3500 {
		t.Fatalf("publication ignored fresh terms: %+v", published)
	}
	errorCode(t, f.request("owner", "PATCH", path, map[string]int{"starting_price_cents": 100}, 409), "auction_not_draft")
}

func TestPublicBidHistoryAndBuyerActivity(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	f.verifiedBuyer("second")
	f.register("observer", "buyer")
	auction := f.shortAuction(2)
	path := auctionPath(auction.ID)
	draft := f.draft("owner", auction.ListingID, 2500)
	f.request("", "GET", auctionPath(draft.ID)+"/bids", nil, 404)
	sealed := f.draft("owner", f.listing("owner", "Sealed lot", "dice").ID, 2500)
	f.exec("UPDATE auctions SET format = 'vickrey', minimum_increment_cents = NULL WHERE id = $1", sealed.ID)
	f.expire(sealed.ID)
	f.request("", "GET", auctionPath(sealed.ID)+"/bids", nil, 404)
	f.request("", "GET", path+"/bids?limit=0", nil, 400)
	f.request("", "GET", path+"/bids?limit=1&limit=2", nil, 400)
	f.request("", "GET", "/api/buyer/bids", nil, 401)
	f.request("owner", "GET", "/api/buyer/bids", nil, 403)
	if items := decode[struct{ Items []any }](t, f.request("", "GET", path+"/bids", nil, 200)).Items; items == nil || len(items) != 0 {
		t.Fatalf("invalid empty bid history: %v", items)
	}

	firstResponse := f.bid("first", auction.ID, "private-first-key", 2500)
	checkStatus(t, firstResponse, 201)
	firstBid := decode[acceptedBid](t, firstResponse)
	firstActivity := buyerActivityItem(t, f, "first", "winning")
	if firstActivity["own_highest_bid_cents"] != float64(2500) || firstActivity["current_highest_bid_cents"] != float64(2500) {
		t.Fatalf("unexpected winning activity: %v", firstActivity)
	}
	response := f.bid("second", auction.ID, "private-second-key", 3000)
	checkStatus(t, response, 201)
	secondBid := decode[acceptedBid](t, response)
	f.exec("UPDATE users SET email_verified_at = NULL WHERE id = $1", first.ID)

	for i, id := range []int64{secondBid.ID, firstBid.ID} {
		query := "?limit=1&offset=" + strconv.Itoa(i)
		page := decode[struct {
			Items   []map[string]any `json:"items"`
			HasMore bool             `json:"has_more"`
		}](t, f.request("", "GET", path+"/bids"+query, nil, 200))
		if len(page.Items) != 1 || page.Items[0]["id"] != strconv.FormatInt(id, 10) || len(page.Items[0]) != 4 ||
			page.Items[0]["bidder_label"] != "Anonymous bidder" || page.HasMore != (i == 0) {
			t.Fatalf("invalid history page: %+v", page)
		}
	}
	outbid := buyerActivityItem(t, f, "first", "outbid")
	if outbid["listing_title"] != "Deadline test lot" || outbid["own_highest_bid_cents"] != float64(2500) ||
		outbid["current_highest_bid_cents"] != float64(3000) || outbid["bid_count"] != float64(1) {
		t.Fatalf("invalid buyer activity: %v", outbid)
	}
	if items := decode[struct{ Items []any }](t, f.request("observer", "GET", "/api/buyer/bids", nil, 200)).Items; items == nil || len(items) != 0 {
		t.Fatalf("buyer saw another buyer's activity: %v", items)
	}
	public := decode[map[string]any](t, f.request("", "GET", path, nil, 200))
	seller := decode[map[string]any](t, f.request("owner", "GET", "/api/seller/auctions/"+strconv.FormatInt(auction.ID, 10), nil, 200))
	for _, item := range []map[string]any{public, seller} {
		if item["highest_bid_cents"] != float64(3000) || item["minimum_next_bid_cents"] != float64(3250) || item["bid_count"] != float64(2) {
			t.Fatalf("invalid read-side auction state: %+v", item)
		}
	}
	if seller["can_cancel"] != false {
		t.Fatalf("seller can cancel after a bid: %v", seller)
	}

	f.waitUntilDeadline(auction.ID)
	buyerActivityItem(t, f, "first", "awaiting_finalization")
	buyerActivityItem(t, f, "second", "awaiting_finalization")
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("", "GET", path+"/bids", nil, 404)
	if changed, err := New(f.db, f.files).finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("hidden storefront finalization: %t %v", changed, err)
	}
	for _, item := range []map[string]any{buyerActivityItem(t, f, "second", "won"), buyerActivityItem(t, f, "first", "lost")} {
		if item["final_price_cents"] != float64(3000) || item["publicly_visible"] != false {
			t.Fatalf("invalid private final activity: %v", item)
		}
	}
	f.exec("UPDATE storefronts SET status = 'active' WHERE id = $1", owner.Seller.StorefrontID)
	history := decode[map[string]any](t, f.request("owner", "GET", "/api/seller/auctions/"+strconv.FormatInt(auction.ID, 10), nil, 200))
	result, ok := history["result"].(map[string]any)
	if !ok || result["final_price_cents"] != float64(3000) || result["outcome"] != "winner_selected" {
		t.Fatalf("seller result: %v", history)
	}
}

func buyerActivityItem(t *testing.T, f *fixture, actor, status string) map[string]any {
	t.Helper()
	page := decode[struct{ Items []map[string]any }](t, f.request(actor, "GET", "/api/buyer/bids", nil, 200))
	if len(page.Items) != 1 || page.Items[0]["bidding_status"] != status {
		t.Fatalf("expected %s for %s, got %+v", status, actor, page)
	}
	for _, field := range []string{"bidder_id", "buyer_id", "email", "idempotency_key", "winning_bidder_id"} {
		if _, exists := page.Items[0][field]; exists {
			t.Fatalf("private field %s in activity", field)
		}
	}
	return page.Items[0]
}
