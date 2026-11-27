package auctions

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func (f *fixture) shortAuction(seconds float64) sellerAuction {
	draft := f.draft("owner", f.listing("owner", "Deadline test lot", "dice").ID, 2500)
	f.openWithRemainingTime(draft.ID, seconds)
	return draft
}

func assertFinalResult(t *testing.T, f *fixture, auction sellerAuction, outcome, saleState string, winningBid, price *int64) {
	t.Helper()
	var gotOutcome, gotState, status string
	var bid, amount *int64
	var resolved, closed, updated time.Time
	var eventCount, orderCount int
	var validTime bool
	err := f.db.QueryRow(t.Context(), `
		SELECT r.outcome, l.sale_state, a.status, r.winning_bid_id, r.final_price_cents, r.resolved_at, a.closed_at, a.updated_at,
			(SELECT count(*) FROM auction_events WHERE auction_id = a.id AND event_type = 'auction_finalized'
				AND actor_user_id IS NULL AND created_at = r.resolved_at), r.resolved_at >= a.ends_at,
			(SELECT count(*) FROM orders o WHERE o.auction_id = a.id AND o.status = 'awaiting_payment'
				AND o.amount_cents = r.final_price_cents AND o.created_at = r.resolved_at
				AND o.storefront_id = l.storefront_id AND o.buyer_id = (SELECT bidder_id FROM bids WHERE id = r.winning_bid_id))
		FROM auctions a JOIN auction_results r ON r.auction_id = a.id JOIN listings l ON l.id = a.listing_id
		WHERE a.id = $1`, auction.ID).
		Scan(&gotOutcome, &gotState, &status, &bid, &amount, &resolved, &closed, &updated, &eventCount, &validTime, &orderCount)
	if err != nil || gotOutcome != outcome || gotState != saleState || status != "ended" ||
		!equalOptionalInt(bid, winningBid) || !equalOptionalInt(amount, price) || !resolved.Equal(closed) ||
		!resolved.Equal(updated) || eventCount != 1 || !validTime || (orderCount == 1) != (winningBid != nil) {
		t.Fatalf("final auction outcome=%q listing=%q lifecycle=%q bid=%v price=%v timestamps=%v/%v/%v events=%d validTime=%t orders=%d: %v",
			gotOutcome, gotState, status, bid, amount, resolved, closed, updated, eventCount, validTime, orderCount, err)
	}
}

func equalOptionalInt(got, want *int64) bool {
	return got == nil && want == nil || got != nil && want != nil && *got == *want
}

func (f *fixture) waitUntilDeadline(id int64) {
	f.t.Helper()
	f.exec("SELECT pg_sleep_until(ends_at) FROM auctions WHERE id = $1", id)
}

func TestFinalizeUnsoldAndRelist(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	auction := f.shortAuction(0)
	service := f.auctions
	for i := 0; i < 2; i++ {
		changed, err := service.finalizeAuction(t.Context(), auction.ID)
		if err != nil || changed != (i == 0) {
			t.Fatalf("finalization %d changed=%t, err=%v", i, changed, err)
		}
	}
	assertFinalResult(t, f, auction, "unsold", "available", nil, nil)
	f.request("owner", "PATCH", "/api/listings/"+fmt.Sprint(auction.ListingID), map[string]string{"title": "Relisted dice"}, 200)
	draft := f.draft("owner", auction.ListingID, 3000)
	f.request("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200)
}

func TestFinalizerSkipsUnexpiredAndCancelled(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	auction := f.openBidAuction()
	service := f.auctions
	for _, status := range []string{"active", "cancelled"} {
		changed, err := service.finalizeAuction(t.Context(), auction.ID)
		if changed || err != nil {
			t.Fatalf("finalizing %s auction: changed=%t, err=%v", status, changed, err)
		}
		if status == "active" {
			f.request("owner", "POST", auctionPath(auction.ID)+"/cancel", nil, 200)
		}
	}
}

func TestFinalizationRollbackAndLedgerInvariant(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.shortAuction(1)
	response := f.bid("buyer", auction.ID, "winning-key", 2500)
	checkStatus(t, response, 201)
	bid := decode[acceptedBid](t, response)
	f.waitUntilDeadline(auction.ID)

	service := f.auctions
	for _, constraint := range []struct{ table, predicate string }{
		{"auction_results", "outcome <> 'winner_selected'"},
		{"auction_events", "event_type <> 'auction_finalized'"},
	} {
		f.exec("ALTER TABLE " + constraint.table + " ADD CONSTRAINT reject_finalization CHECK (" + constraint.predicate + ")")
		if changed, err := service.finalizeAuction(t.Context(), auction.ID); changed || err == nil {
			t.Fatalf("injected insert failure changed=%t, err=%v", changed, err)
		}
		f.exec("ALTER TABLE " + constraint.table + " DROP CONSTRAINT reject_finalization")
		assertFinalizationUnchanged(t, f, auction)
	}

	f.exec("UPDATE auctions SET current_highest_bid_id = NULL WHERE id = $1", auction.ID)
	if changed, err := service.finalizeAuction(t.Context(), auction.ID); changed || !errors.Is(err, inconsistentLedger) {
		t.Fatalf("missing highest pointer changed=%t, err=%v", changed, err)
	}
	assertFinalizationUnchanged(t, f, auction)
	f.exec("UPDATE auctions SET current_highest_bid_id = $2 WHERE id = $1", auction.ID, bid.ID)
	if changed, err := service.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("finalization after restoring pointer changed=%t, err=%v", changed, err)
	}
	assertFinalResult(t, f, auction, "winner_selected", "reserved", &bid.ID, &bid.Amount)
	assertBidState(t, f, auction.ID, buyer.ID, 2500, 1)
}

func assertFinalizationUnchanged(t *testing.T, f *fixture, auction sellerAuction) {
	t.Helper()
	var status, state string
	var effects int
	err := f.db.QueryRow(t.Context(), `
		SELECT a.status, l.sale_state, (SELECT count(*) FROM auction_results WHERE auction_id = a.id)
			+ (SELECT count(*) FROM auction_events WHERE auction_id = a.id AND event_type = 'auction_finalized')
		FROM auctions a JOIN listings l ON l.id = a.listing_id WHERE a.id = $1`, auction.ID).Scan(&status, &state, &effects)
	if err != nil || status != "active" || state != "available" || effects != 0 {
		t.Fatalf("partial finalization: auction=%q listing=%q result/event rows=%d err=%v", status, state, effects, err)
	}
}

func TestFinalizationWaitsForBidAndOnlyResolvesOnce(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	auction := f.shortAuction(2)

	gate := f.transaction()
	execTx(t, gate, "LOCK TABLE auction_events IN SHARE MODE")
	bidReply := f.bidAsync("buyer", auction.ID, "winning-key", 2500)
	bidPID := f.waitBlocked(gate.Conn().PgConn().PID())
	f.waitUntilDeadline(auction.ID)

	service := f.auctions
	type result struct {
		changed bool
		err     error
	}
	finished := make(chan result, 2)
	finalize := func() {
		changed, err := service.finalizeAuction(t.Context(), auction.ID)
		finished <- result{changed, err}
	}
	go finalize()
	finalizerPID := f.waitBlocked(bidPID)
	go finalize()
	f.waitBlocked(finalizerPID)
	commit(t, gate)
	reply := awaitResponse(t, bidReply)
	checkStatus(t, reply, 201)
	bid := decode[acceptedBid](t, reply)
	one, two := <-finished, <-finished
	if one.err != nil || two.err != nil || one.changed == two.changed {
		t.Fatalf("competing finalizers: %+v / %+v", one, two)
	}
	assertFinalResult(t, f, auction, "winner_selected", "reserved", &bid.ID, &bid.Amount)

	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	checkStatus(t, f.bid("buyer", auction.ID, "winning-key", 2500), 200)
	f.exec("UPDATE users SET status = 'suspended' WHERE id = $1", buyer.ID)
	checkStatus(t, f.bid("buyer", auction.ID, "winning-key", 2500), 401)
}

func TestFinalizationWorkerRecoversAndSkipsPoisonedCandidates(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	for i := 0; i < 16; i++ {
		poisoned := f.shortAuction(0)
		f.addBid(poisoned.ID, buyer.ID, 2500)
	}
	recovered := f.shortAuction(0)
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.exec("UPDATE users SET status = 'suspended' WHERE id = $1", buyer.ID)

	var unavailable atomic.Bool
	unavailable.Store(true)
	config := f.db.Config()
	config.BeforeConnect = func(_ context.Context, _ *pgx.ConnConfig) error {
		if unavailable.Load() {
			return errors.New("test database outage")
		}
		return nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		New(pool, f.files, nil).RunFinalizer(ctx)
	}()
	defer cancel()
	assertFinalizationUnchanged(t, f, recovered)
	time.Sleep(50 * time.Millisecond)
	unavailable.Store(false)

	deadline := time.Now().Add(9 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		err := f.db.QueryRow(t.Context(), "SELECT status FROM auctions WHERE id = $1", recovered.ID).Scan(&status)
		if err != nil {
			t.Fatal(err)
		}
		if status == "ended" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	assertFinalResult(t, f, recovered, "unsold", "available", nil, nil)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("finalization worker did not stop after context cancellation")
	}
}

func TestEnglishAuctionStress(t *testing.T) {
	const submissions = 50
	f := newFixture(t)
	f.register("owner", "seller")
	var version string
	if err := f.db.QueryRow(t.Context(), "SHOW server_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < submissions; i++ {
		f.verifiedBuyer(fmt.Sprintf("buyer-%02d", i))
	}
	auction := f.shortAuction(4)

	start := make(chan struct{})
	var ready, complete sync.WaitGroup
	ready.Add(submissions)
	complete.Add(submissions)
	var responses [submissions]*httptest.ResponseRecorder
	var latencies [submissions]time.Duration
	for i := range submissions {
		go func() {
			defer complete.Done()
			ready.Done()
			<-start
			at := time.Now()
			responses[i] = f.bid(fmt.Sprintf("buyer-%02d", i), auction.ID, fmt.Sprintf("stress-%02d", i), 2500+250*int64(i))
			latencies[i] = time.Since(at)
		}()
	}
	ready.Wait()
	close(start)
	complete.Wait()
	accepted := make(map[int64]acceptedBid)
	rejected := 0
	for i, res := range responses {
		switch res.Code {
		case 201:
			bid := decode[acceptedBid](t, res)
			if bid.Amount != 2500+250*int64(i) || bid.AuctionID != auction.ID {
				t.Fatalf("mismatched response: %+v", bid)
			}
			accepted[bid.ID] = bid
		case 409:
			errorCode(t, res, "bid_too_low")
			rejected++
		default:
			t.Fatalf("system failure for submission %d: HTTP %d %s", i, res.Code, res.Body)
		}
	}
	rows, err := f.db.Query(t.Context(), `
		SELECT b.id, b.amount_cents, b.accepted_at, b.bidder_id, a.current_highest_bid_id, a.ends_at
		FROM bids b JOIN auctions a ON a.id = b.auction_id WHERE b.auction_id = $1 ORDER BY b.id`, auction.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var winningID, winningAmount, previousBidder, pointer, ledgerCount int64
	for rows.Next() {
		var id, amount, bidder int64
		var at, endsAt time.Time
		if err := rows.Scan(&id, &amount, &at, &bidder, &pointer, &endsAt); err != nil {
			t.Fatal(err)
		}
		if bid, ok := accepted[id]; !ok || bid.Amount != amount || !bid.AcceptedAt.Equal(at) ||
			amount < max(2500, winningAmount+250) || bidder == previousBidder || !at.Before(endsAt) {
			t.Fatalf("unexpected ledger entry: id=%d amount=%d bidder=%d at=%s", id, amount, bidder, at)
		}
		winningID, winningAmount, previousBidder = id, amount, bidder
		ledgerCount++
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if ledgerCount != int64(len(accepted)) || winningAmount != 14_750 || winningID != pointer {
		t.Fatalf("ledger=%d accepted=%d highest bid=%d/%d pointer=%d", ledgerCount, len(accepted), winningID, winningAmount, pointer)
	}
	assertBidState(t, f, auction.ID, previousBidder, winningAmount, len(accepted))

	var unmatched int
	err = f.db.QueryRow(t.Context(), `
		WITH transitions AS (
			SELECT bidder_id, lead(amount_cents) OVER (ORDER BY id) AS amount FROM bids WHERE auction_id = $1
		), expected AS (
			SELECT bidder_id, amount FROM transitions WHERE amount IS NOT NULL
		), actual AS (
			SELECT user_id, (payload->>'amount_cents')::bigint FROM notifications
			WHERE event_type = 'outbid' AND payload->>'auction_id' = $1::bigint::text
		)
		SELECT count(*) FROM (
			(SELECT * FROM expected EXCEPT ALL SELECT * FROM actual)
			UNION ALL
			(SELECT * FROM actual EXCEPT ALL SELECT * FROM expected)
		) differences`, auction.ID).Scan(&unmatched)
	if err != nil || unmatched != 0 {
		t.Fatalf("outbid notifications disagreed with %d ledger transitions: %v", unmatched, err)
	}
	f.waitUntilDeadline(auction.ID)
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("stress finalization changed=%t, err=%v", changed, err)
	}
	assertFinalResult(t, f, auction, "winner_selected", "reserved", &winningID, &winningAmount)
	slices.Sort(latencies[:])
	t.Logf("PostgreSQL %s | Go %s | %s/%s | pool max=%d | submitted=%d accepted=%d price conflicts=%d system failures=0 | latency p50=%s p95=%s max=%s",
		version, runtime.Version(), runtime.GOOS, runtime.GOARCH, f.db.Config().MaxConns,
		submissions, len(accepted), rejected, latencies[24], latencies[47], latencies[49])
}

func TestFinalizationSweepRevisitsEarlierFailureWithNewBacklog(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")
	recovered := f.shortAuction(0)
	f.addBid(recovered.ID, buyer.ID, 2500)
	for i := 1; i < finalizerBatch; i++ {
		f.shortAuction(0)
	}

	service := f.auctions
	cursor := service.finalizeOverdue(t.Context(), finalizationCandidate{})
	if cursor.through == nil {
		t.Fatal("a full sweep page lost its cutoff")
	}
	f.exec("UPDATE auctions SET current_highest_bid_id = (SELECT id FROM bids WHERE auction_id = $1) WHERE id = $1",
		recovered.ID)
	for i := 0; i < finalizerBatch; i++ {
		f.shortAuction(0)
	}

	if tail := service.finalizeOverdue(t.Context(), cursor); tail.through != nil {
		t.Fatal("new expirations extended the already-started sweep")
	}
	service.finalizeOverdue(t.Context(), finalizationCandidate{})
	var bidID int64
	if err := f.db.QueryRow(t.Context(), "SELECT id FROM bids WHERE auction_id = $1", recovered.ID).Scan(&bidID); err != nil {
		t.Fatal(err)
	}
	price := int64(2500)
	assertFinalResult(t, f, recovered, "winner_selected", "reserved", &bidID, &price)
}
