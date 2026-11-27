package auctions

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/jackc/pgx/v5"
)

func (f *fixture) transaction() pgx.Tx {
	f.t.Helper()
	tx, err := f.db.Begin(f.t.Context())
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { tx.Rollback(context.Background()) })
	return tx
}

func execTx(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, tx pgx.Tx) {
	t.Helper()
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) async(actor, method, path string, body any) <-chan *httptest.ResponseRecorder {
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- f.serve(actor, method, path, body) }()
	return result
}

func awaitResponse(t *testing.T, channel <-chan *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	select {
	case response := <-channel:
		return response
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for auction request")
		return nil
	}
}

func (f *fixture) waitBlocked(blocker uint32) uint32 {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 4*time.Second)
	defer cancel()
	for ctx.Err() == nil {
		var waiter uint32
		err := f.db.QueryRow(ctx, `
			SELECT pid FROM pg_stat_activity WHERE application_name = current_setting('application_name')
				AND $1::int = ANY(pg_blocking_pids(pid)) ORDER BY pid LIMIT 1`, int32(blocker)).Scan(&waiter)
		if err == nil {
			return waiter
		}
		if err != pgx.ErrNoRows && ctx.Err() == nil {
			f.t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.t.Fatalf("no auction request blocked on PostgreSQL PID %d", blocker)
	return 0
}

func TestConcurrentPublicationForOneListing(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	listing := f.listing("owner", "Contested listing", "dice")
	first := f.draft("owner", listing.ID, 2500)
	second := f.draft("owner", listing.ID, 2600)
	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM listings WHERE id = $1 FOR UPDATE", listing.ID)
	a := f.async("owner", "POST", auctionPath(first.ID)+"/publish", publication{ExpectedRevision: first.UpdatedAt})
	firstWaiter := f.waitBlocked(gate.Conn().PgConn().PID())
	b := f.async("owner", "POST", auctionPath(second.ID)+"/publish", publication{ExpectedRevision: second.UpdatedAt})
	f.waitBlocked(firstWaiter)
	commit(t, gate)
	resA, resB := awaitResponse(t, a), awaitResponse(t, b)
	if resA.Code == 409 {
		resA, resB = resB, resA
	}
	checkStatus(t, resA, 200)
	checkStatus(t, resB, 409)
	errorCode(t, resB, "listing_already_active")
	var active, published int
	err := f.db.QueryRow(t.Context(), `
		SELECT (SELECT count(*) FROM auctions WHERE status = 'active'),
			(SELECT count(*) FROM auction_events WHERE event_type = 'auction_published')`).Scan(&active, &published)
	if err != nil || active != 1 || published != 1 {
		t.Fatalf("got %d active auction(s) and %d events: %v", active, published, err)
	}
}

func TestPublicationWaitsForListingAndReadsCommittedChanges(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	listing := f.listing("owner", "Original lot", "dice")
	draft := f.draft("owner", listing.ID, 2500)
	gate := f.transaction()
	execTx(t, gate, "UPDATE listings SET title = 'Committed edit' WHERE id = $1", listing.ID)
	execTx(t, gate, `INSERT INTO listing_images (listing_id, storage_key, display_order)
		VALUES ($1, 'second.png', 1), ($1, 'first.png', 0)`, listing.ID)
	request := f.async("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt})
	f.waitBlocked(gate.Conn().PgConn().PID())
	beforeRelease := clock(t, f.db)
	commit(t, gate)
	response := awaitResponse(t, request)
	checkStatus(t, response, 200)
	published := decode[sellerAuction](t, response)
	var snapshot listingSnapshot
	if err := f.db.QueryRow(t.Context(), "SELECT listing_snapshot FROM auctions WHERE id = $1", draft.ID).Scan(&snapshot); err != nil {
		t.Fatal(err)
	}
	if published.StartsAt.Before(beforeRelease) || snapshot.Title != "Committed edit" || snapshot.Version != 1 ||
		len(snapshot.Images) != 2 || snapshot.Images[0] != (snapshotImage{"first.png", 0}) ||
		snapshot.Images[1] != (snapshotImage{"second.png", 1}) {
		t.Fatalf("publication did not use committed listing data and a fresh clock: %+v %+v", published, snapshot)
	}
}

func TestPublicationBlocksConcurrentListingAndImageWrites(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	listing := f.listing("owner", "Original lot", "dice")
	draft := f.draft("owner", listing.ID, 2500)
	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", draft.ID)
	request := f.async("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt})
	publisher := f.waitBlocked(gate.Conn().PgConn().PID())
	listingPath := "/api/listings/" + httpapi.IDString(listing.ID)
	edit := f.async("owner", "PATCH", listingPath, map[string]string{"title": "Racing change"})
	editor := f.waitBlocked(publisher)
	reorder := f.async("owner", "PUT", listingPath+"/images/order", map[string][]string{"image_ids": {}})
	f.waitBlocked(editor)
	commit(t, gate)
	checkStatus(t, awaitResponse(t, request), 200)
	for _, result := range []<-chan *httptest.ResponseRecorder{edit, reorder} {
		response := awaitResponse(t, result)
		checkStatus(t, response, 409)
		errorCode(t, response, "listing_locked")
	}
}

func TestPublicationRechecksMembershipWhileWaiting(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	listing := f.listing("owner", "Revoked lot", "dice")
	draft := f.draft("owner", listing.ID, 2500)
	gate := f.transaction()
	execTx(t, gate, "UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", owner.ID)
	request := f.async("owner", "POST", auctionPath(draft.ID)+"/publish", publication{ExpectedRevision: draft.UpdatedAt})
	f.waitBlocked(gate.Conn().PgConn().PID())
	commit(t, gate)
	response := awaitResponse(t, request)
	checkStatus(t, response, 403)
	errorCode(t, response, "permission_denied")
	assertAuctionState(t, f, draft.ID, "draft", 0)
}

func TestPublicationCancellationRaceDiscardsDraftFirst(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	draft := f.draft("owner", f.listing("owner", "Racing cancellation", "dice").ID, 2500)
	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", draft.ID)
	path := auctionPath(draft.ID)
	cancellation := f.async("owner", "POST", path+"/cancel", nil)
	canceller := f.waitBlocked(gate.Conn().PgConn().PID())
	publication := f.async("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt})
	f.waitBlocked(canceller)
	commit(t, gate)
	checkStatus(t, awaitResponse(t, cancellation), 200)
	response := awaitResponse(t, publication)
	checkStatus(t, response, 409)
	errorCode(t, response, "auction_not_draft")
	assertAuctionState(t, f, draft.ID, "cancelled", 1)
}

func TestPublicationCancellationRacePreservesPublishedSnapshot(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	draft := f.draft("owner", f.listing("owner", "Racing publication", "dice").ID, 2500)
	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", draft.ID)
	path := auctionPath(draft.ID)
	publication := f.async("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt})
	publisher := f.waitBlocked(gate.Conn().PgConn().PID())
	cancellation := f.async("owner", "POST", path+"/cancel", nil)
	f.waitBlocked(publisher)
	commit(t, gate)
	checkStatus(t, awaitResponse(t, publication), 200)
	response := awaitResponse(t, cancellation)
	checkStatus(t, response, 200)
	item := decode[sellerAuction](t, response)
	if item.StartsAt == nil || item.EndsAt == nil || item.CancelReason == nil || *item.CancelReason != "seller_cancelled" {
		t.Fatalf("cancellation lost published state: %+v", item)
	}
	assertAuctionState(t, f, draft.ID, "cancelled", 2)
}

func TestCancellationChecksBidAfterAcquiringAuctionLock(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.register("buyer", "buyer")
	draft := f.draft("owner", f.listing("owner", "Contested bid", "dice").ID, 2500)
	path := auctionPath(draft.ID)
	f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200)
	writer := f.transaction()
	execTx(t, writer, "SELECT id FROM auctions WHERE id = $1 FOR UPDATE", draft.ID)
	execTx(t, writer, `INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
		VALUES ($1, $2, 2500, 'test-bid-key', clock_timestamp())`, draft.ID, buyer.ID)
	cancellation := f.async("owner", "POST", path+"/cancel", nil)
	f.waitBlocked(writer.Conn().PgConn().PID())
	commit(t, writer)
	response := awaitResponse(t, cancellation)
	checkStatus(t, response, 409)
	errorCode(t, response, "auction_has_bids")
	assertAuctionState(t, f, draft.ID, "active", 1)
}

func TestAuctionStateRollsBackWhenEventInsertFails(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	draft := f.draft("owner", f.listing("owner", "Atomic events", "dice").ID, 2500)
	path := auctionPath(draft.ID)
	f.exec("ALTER TABLE auction_events ADD CONSTRAINT reject_events CHECK (false)")
	f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 500)
	assertAuctionState(t, f, draft.ID, "draft", 0)
	f.exec("ALTER TABLE auction_events DROP CONSTRAINT reject_events")
	f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200)
	f.exec("ALTER TABLE auction_events ADD CONSTRAINT reject_cancellation CHECK (event_type <> 'auction_cancelled')")
	f.request("owner", "POST", path+"/cancel", nil, 500)
	assertAuctionState(t, f, draft.ID, "active", 1)
}

func assertAuctionState(t *testing.T, f *fixture, id int64, wantStatus string, wantEvents int) {
	t.Helper()
	var status string
	var events int
	err := f.db.QueryRow(t.Context(), `
		SELECT status, (SELECT count(*) FROM auction_events WHERE auction_id = a.id)
		FROM auctions a WHERE a.id = $1`, id).Scan(&status, &events)
	if err != nil || status != wantStatus || events != wantEvents {
		t.Fatalf("got status %q with %d events, want %q with %d: %v", status, events, wantStatus, wantEvents, err)
	}
}
