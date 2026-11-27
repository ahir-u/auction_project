package auctions

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (f *fixture) verifiedBuyer(actor string) auth.User {
	user := f.register(actor, "buyer")
	f.exec("UPDATE users SET email_verified_at = clock_timestamp() WHERE id = $1", user.ID)
	return user
}

func (f *fixture) bid(actor string, id int64, key string, amount int64) *httptest.ResponseRecorder {
	return f.bidBody(actor, id, key, map[string]int64{"amount_cents": amount})
}

func (f *fixture) bidBody(actor string, id int64, key string, body any) *httptest.ResponseRecorder {
	data, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	req := httptest.NewRequest("POST", auctionPath(id)+"/bids", bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	if cookie := f.cookies[actor]; cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.site.ServeHTTP(res, req)
	return res
}

func (f *fixture) bidAsync(actor string, id int64, key string, amount int64) <-chan *httptest.ResponseRecorder {
	res := make(chan *httptest.ResponseRecorder, 1)
	go func() { res <- f.bid(actor, id, key, amount) }()
	return res
}

func (f *fixture) openBidAuction() sellerAuction {
	draft := f.draft("owner", f.listing("owner", "Dungeon dice", "dice").ID, 2500)
	return decode[sellerAuction](f.t, f.request("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200))
}

func TestBidAuthorizationAndRules(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	f.register("unverified", "buyer")
	f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	suspended := f.verifiedBuyer("suspended")
	f.exec("UPDATE users SET status = 'suspended' WHERE id = $1", suspended.ID)
	missing := f.verifiedBuyer("missing-profile")
	f.exec("DELETE FROM buyer_profiles WHERE user_id = $1", missing.ID)
	f.verifiedBuyer("admin")
	f.exec("DELETE FROM buyer_profiles WHERE user_id = (SELECT id FROM users WHERE email = 'admin@example.test')")
	f.exec("UPDATE users SET account_type = 'admin' WHERE email = 'admin@example.test'")
	auction := f.openBidAuction()

	for _, tc := range []struct {
		actor  string
		status int
		code   string
	}{
		{"", 401, "authentication_required"},
		{"owner", 403, "permission_denied"},
		{"admin", 403, "permission_denied"},
		{"suspended", 401, "authentication_required"},
		{"missing-profile", 401, "authentication_required"},
		{"unverified", 403, "email_verification_required"},
	} {
		t.Run(tc.actor, func(t *testing.T) {
			res := f.bid(tc.actor, auction.ID, "original-key", 2500)
			checkStatus(t, res, tc.status)
			errorCode(t, res, tc.code)
		})
	}
	for _, invalid := range []any{
		map[string]any{"amount_cents": 2500, "bidder_id": "123"},
		map[string]any{"amount_cents": 2500, "accepted_at": time.Now()},
		map[string]any{"amount_cents": 2500.5},
		map[string]any{"amount_cents": 9_007_199_254_740_992},
	} {
		checkStatus(t, f.bidBody("first", auction.ID, "original-key", invalid), 400)
	}
	for _, key := range []string{"", "short", "invalid key", "invalid,key"} {
		checkStatus(t, f.bid("first", auction.ID, key, 2500), 400)
	}
	draft := f.draft("owner", auction.ListingID, 2500)
	errorCode(t, f.bid("first", draft.ID, "original-key", 2500), "auction_not_active")
	errorCode(t, f.bid("first", auction.ID, "original-key", 2499), "bid_too_low")
	accepted := f.bid("first", auction.ID, "original-key", 2500)
	checkStatus(t, accepted, 201)
	errorCode(t, f.bid("first", auction.ID, "other-key", 2750), "already_highest_bidder")
	errorCode(t, f.bid("second", auction.ID, "second-key", 2749), "bid_too_low")
	checkStatus(t, f.bid("second", auction.ID, "second-key", 2750), 201)
	replayed := f.bid("first", auction.ID, "original-key", 2500)
	checkStatus(t, replayed, 200)
	if replayed.Body.String() != accepted.Body.String() {
		t.Fatalf("replay changed the accepted response: %s", replayed.Body)
	}
	errorCode(t, f.bid("first", auction.ID, "original-key", 3000), "idempotency_conflict")
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	checkStatus(t, f.bid("unverified", auction.ID, "another-key", 3000), 403)
	checkStatus(t, f.bid("first", auction.ID, "another-key", 3000), 404)
	checkStatus(t, f.bid("first", auction.ID, "original-key", 2500), 200)
	assertBidState(t, f, auction.ID, second.ID, 2750, 2)
}

func assertBidState(t *testing.T, f *fixture, auctionID, bidderID, amount int64, count int) {
	t.Helper()
	var bidder, highest int64
	var bids, events int
	err := f.db.QueryRow(t.Context(), `
		SELECT COALESCE(b.bidder_id, 0), COALESCE(b.amount_cents, 0),
			(SELECT count(*) FROM bids WHERE auction_id = a.id),
			(SELECT count(*) FROM auction_events WHERE auction_id = a.id AND event_type = 'bid_accepted')
		FROM auctions a LEFT JOIN bids b ON b.auction_id = a.id AND b.id = a.current_highest_bid_id
		WHERE a.id = $1`, auctionID).Scan(&bidder, &highest, &bids, &events)
	if err != nil || bidder != bidderID || highest != amount || bids != count || events != count {
		t.Fatalf("bid state bidder=%d highest=%d ledger=%d events=%d: %v", bidder, highest, bids, events, err)
	}
}

func TestBidWaitsForBuyerEligibilityChange(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.openBidAuction()
	gate := f.transaction()
	execTx(t, gate, "UPDATE users SET email_verified_at = NULL WHERE id = $1", buyer.ID)
	res := f.bidAsync("buyer", auction.ID, "waiting-key", 2500)
	f.waitBlocked(gate.Conn().PgConn().PID())
	commit(t, gate)
	errorCode(t, awaitResponse(t, res), "email_verification_required")
	assertBidState(t, f, auction.ID, 0, 0, 0)
}

func TestBidEventFailureRollsBackLedgerAndPointer(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.openBidAuction()
	f.exec("ALTER TABLE auction_events ADD CONSTRAINT reject_bid_event CHECK (event_type <> 'bid_accepted')")
	checkStatus(t, f.bid("buyer", auction.ID, "rollback-key", 2500), 500)
	assertBidState(t, f, auction.ID, 0, 0, 0)
	f.exec("ALTER TABLE auction_events DROP CONSTRAINT reject_bid_event")
	checkStatus(t, f.bid("buyer", auction.ID, "rollback-key", 2500), 201)
	assertBidState(t, f, auction.ID, buyer.ID, 2500, 1)
}

func TestConcurrentBidAcceptance(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	for _, tc := range []struct {
		name     string
		actor    string
		key      string
		amount   int64
		status   int
		code     string
		bidderID int64
		winner   int64
		count    int
	}{
		{"equal", "second", "second-key", 2500, 409, "bid_too_low", first.ID, 2500, 1},
		{"higher", "second", "second-key", 2750, 201, "", second.ID, 2750, 2},
		{"duplicate", "first", "initial-key", 2500, 200, "", first.ID, 2500, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auction := f.openBidAuction()
			gate := f.transaction()
			execTx(t, gate, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", auction.ID)
			one := f.bidAsync("first", auction.ID, "initial-key", 2500)
			firstPID := f.waitBlocked(gate.Conn().PgConn().PID())
			two := f.bidAsync(tc.actor, auction.ID, tc.key, tc.amount)
			f.waitBlocked(firstPID)
			commit(t, gate)
			checkStatus(t, awaitResponse(t, one), 201)
			reply := awaitResponse(t, two)
			checkStatus(t, reply, tc.status)
			if tc.code != "" {
				errorCode(t, reply, tc.code)
			}
			assertBidState(t, f, auction.ID, tc.bidderID, tc.winner, tc.count)
		})
	}
}

func TestBidAndCancellationSerialize(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	for _, bidFirst := range []bool{true, false} {
		auction := f.openBidAuction()
		gate := f.transaction()
		execTx(t, gate, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", auction.ID)
		bid := func() <-chan *httptest.ResponseRecorder { return f.bidAsync("buyer", auction.ID, "waiting-key", 2500) }
		cancel := func() <-chan *httptest.ResponseRecorder {
			return f.async("owner", "POST", auctionPath(auction.ID)+"/cancel", nil)
		}
		first, second := bid, cancel
		if !bidFirst {
			first, second = cancel, bid
		}
		one := first()
		firstPID := f.waitBlocked(gate.Conn().PgConn().PID())
		two := second()
		f.waitBlocked(firstPID)
		commit(t, gate)
		won, lost := awaitResponse(t, one), awaitResponse(t, two)
		checkStatus(t, lost, 409)
		if bidFirst {
			checkStatus(t, won, 201)
			errorCode(t, lost, "auction_has_bids")
			assertBidState(t, f, auction.ID, buyer.ID, 2500, 1)
		} else {
			checkStatus(t, won, 200)
			errorCode(t, lost, "auction_not_active")
			assertBidState(t, f, auction.ID, 0, 0, 0)
		}
	}
}

func TestBidWaitingForAuctionLockExpires(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	f.verifiedBuyer("buyer")
	auction := f.draft("owner", f.listing("owner", "Short test lot", "dice").ID, 2500)
	f.openWithRemainingTime(auction.ID, 1.5)
	gate := f.transaction()
	var endsAt time.Time
	if err := gate.QueryRow(t.Context(), "SELECT ends_at FROM auctions WHERE id = $1 FOR UPDATE", auction.ID).Scan(&endsAt); err != nil {
		t.Fatal(err)
	}
	res := f.bidAsync("buyer", auction.ID, "waiting-key", 2500)
	f.waitBlocked(gate.Conn().PgConn().PID())
	if !clock(t, f.db).Before(endsAt) {
		t.Fatal("request did not reach the lock before deadline")
	}
	f.exec("SELECT pg_sleep_until($1)", endsAt)
	commit(t, gate)
	errorCode(t, awaitResponse(t, res), "auction_expired")
	assertBidState(t, f, auction.ID, 0, 0, 0)
}

func TestBidAtExactDatabaseDeadline(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.shortAuction(0)
	f.exec(`CREATE FUNCTION clock_timestamp() RETURNS timestamptz LANGUAGE sql VOLATILE
		AS 'SELECT ends_at FROM auctions'`)

	config := f.db.Config()
	config.ConnConfig.RuntimeParams["search_path"] += ", pg_catalog"
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var atDeadline bool
	if err := pool.QueryRow(t.Context(), "SELECT clock_timestamp() = ends_at FROM auctions WHERE id = $1", auction.ID).
		Scan(&atDeadline); err != nil || !atDeadline {
		t.Fatalf("exact deadline fixture: at deadline=%t, err=%v", atDeadline, err)
	}

	service := New(pool, f.files, nil)
	if _, _, err := service.placeBid(t.Context(), auction.ID, buyer.ID, "boundary-key", 2500); err != auctionExpired {
		t.Fatalf("at exact deadline: %v", err)
	}
	assertBidState(t, f, auction.ID, 0, 0, 0)
	if changed, err := service.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("finalizing at exact deadline: changed=%t, err=%v", changed, err)
	}
	assertFinalResult(t, f, auction, "unsold", "available", nil, nil)
}

func TestBidWaitsForStorefrontSuspension(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	f.verifiedBuyer("buyer")
	auction := f.openBidAuction()
	gate := f.transaction()
	execTx(t, gate, "UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	reply := f.bidAsync("buyer", auction.ID, "waiting-key", 2500)
	f.waitBlocked(gate.Conn().PgConn().PID())
	commit(t, gate)
	checkStatus(t, awaitResponse(t, reply), 404)
	assertBidState(t, f, auction.ID, 0, 0, 0)
}

func TestBidRequiresSameOrigin(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	f.verifiedBuyer("buyer")
	auction := f.openBidAuction()
	req := httptest.NewRequest("POST", auctionPath(auction.ID)+"/bids",
		bytes.NewBufferString(`{"amount_cents":2500}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "origin-check")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.AddCookie(f.cookies["buyer"])
	res := httptest.NewRecorder()
	f.site.ServeHTTP(res, req)
	checkStatus(t, res, 403)
	errorCode(t, res, "cross_origin_denied")
	assertBidState(t, f, auction.ID, 0, 0, 0)
}
