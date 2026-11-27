package auctions

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

type durableNotification struct {
	recipient int64
	kind      string
	payload   string
}

func (f *fixture) notificationRows(id int64) []durableNotification {
	f.t.Helper()
	rows, err := f.db.Query(f.t.Context(), `
		SELECT user_id, event_type, payload::text FROM notifications WHERE payload->>'auction_id' = $1 ORDER BY id`,
		httpapi.IDString(id))
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var result []durableNotification
	for rows.Next() {
		var item durableNotification
		if err := rows.Scan(&item.recipient, &item.kind, &item.payload); err != nil {
			f.t.Fatal(err)
		}
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return result
}

func TestOutbidNotificationsFollowAcceptedTransitions(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	auction := f.openBidAuction()
	f.exec("UPDATE listings SET title = 'Edited title' WHERE id = $1", auction.ListingID)

	checkStatus(t, f.bid("first", auction.ID, "first-key", 2500), 201)
	checkStatus(t, f.bid("second", auction.ID, "rejected-key", 2500), 409)
	if rows := f.notificationRows(auction.ID); len(rows) != 0 {
		t.Fatalf("first and rejected bids created notifications: %+v", rows)
	}
	checkStatus(t, f.bid("second", auction.ID, "second-key", 2750), 201)
	checkStatus(t, f.bid("second", auction.ID, "second-key", 2750), 200)
	checkStatus(t, f.bid("first", auction.ID, "third-key", 3000), 201)
	checkStatus(t, f.bid("second", auction.ID, "fourth-key", 3250), 201)

	rows := f.notificationRows(auction.ID)
	if len(rows) != 3 {
		t.Fatalf("expected three outbid notifications, got %+v", rows)
	}
	for i, recipient := range []int64{first.ID, second.ID, first.ID} {
		want := fmt.Sprintf(`{"auction_id": "%d", "listing_title": "Dungeon dice", "amount_cents": %d, "currency": "USD"}`,
			auction.ID, 2750+i*250)
		assertNotification(t, rows[i], recipient, "outbid", want)
	}
}

func assertNotification(t *testing.T, got durableNotification, recipient int64, kind, payload string) {
	t.Helper()
	var gotObject, wantObject map[string]any
	if err := json.Unmarshal([]byte(got.payload), &gotObject); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(payload), &wantObject); err != nil {
		t.Fatal(err)
	}
	if got.recipient != recipient || got.kind != kind || got.payload == "" || len(gotObject) != len(wantObject) {
		t.Fatalf("got %+v, want recipient %d event %s payload %s", got, recipient, kind, payload)
	}
	for field, want := range wantObject {
		if gotObject[field] != want {
			t.Fatalf("field %s: got %v, want %v", field, gotObject[field], want)
		}
	}
}

func TestFinalizationNotificationRecipients(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	creator := f.register("creator", "seller")
	other := f.register("other", "seller")
	f.exec("UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id IN ($2, $3)",
		owner.Seller.StorefrontID, creator.ID, other.ID)
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	third := f.verifiedBuyer("third")
	auction := f.draft("creator", f.listing("creator", "Employee lot", "dice").ID, 2500)
	f.openWithRemainingTime(auction.ID, 2)
	for i, actor := range []string{"first", "second", "first", "third"} {
		checkStatus(t, f.bid(actor, auction.ID, fmt.Sprintf("accept-%d", i), int64(2500+250*i)), 201)
	}
	f.waitUntilDeadline(auction.ID)

	var finalizers sync.WaitGroup
	outcomes := make(chan bool, 3)
	for range 3 {
		finalizers.Go(func() {
			changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID)
			if err != nil {
				t.Error(err)
			}
			outcomes <- changed
		})
	}
	finalizers.Wait()
	close(outcomes)
	var changed int
	for finalized := range outcomes {
		if finalized {
			changed++
		}
	}
	if changed != 1 {
		t.Fatalf("%d successful finalizers", changed)
	}

	wanted := map[int64]string{
		owner.ID: "seller_auction_ended", creator.ID: "seller_auction_ended",
		first.ID: "auction_lost", second.ID: "auction_lost", third.ID: "auction_won",
	}
	for _, item := range f.notificationRows(auction.ID) {
		if item.kind == "outbid" {
			continue
		}
		extra := map[string]string{
			"auction_won":          `, "amount_cents": 3250`,
			"seller_auction_ended": `, "outcome": "winner_selected", "amount_cents": 3250`,
		}[item.kind]
		assertNotification(t, item, item.recipient, wanted[item.recipient],
			fmt.Sprintf(`{"auction_id": "%d", "listing_title": "Employee lot", "currency": "USD"%s}`, auction.ID, extra))
		delete(wanted, item.recipient)
	}
	if len(wanted) != 0 {
		t.Fatalf("missing notifications: %v", wanted)
	}

	unsold := f.shortAuction(0)
	if changed, err := f.auctions.finalizeAuction(t.Context(), unsold.ID); !changed || err != nil {
		t.Fatalf("unsold finalization: %v %v", changed, err)
	}
	rows := f.notificationRows(unsold.ID)
	if len(rows) != 1 {
		t.Fatalf("expected one notification for seller who is both creator and owner: %+v", rows)
	}
	assertNotification(t, rows[0], owner.ID, "seller_auction_ended",
		fmt.Sprintf(`{"auction_id": "%d", "listing_title": "Deadline test lot", "currency": "USD", "outcome": "unsold"}`, unsold.ID))

	disabled := f.draft("creator", f.listing("creator", "Disabled creator lot", "dice").ID, 2500)
	f.expire(disabled.ID)
	f.exec("UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", creator.ID)
	if changed, err := f.auctions.finalizeAuction(t.Context(), disabled.ID); !changed || err != nil {
		t.Fatalf("disabled creator finalization: %v %v", changed, err)
	}
	rows = f.notificationRows(disabled.ID)
	if len(rows) != 1 || rows[0].recipient != owner.ID {
		t.Fatalf("expected only active owner: %+v", rows)
	}

	suspended := f.shortAuction(0)
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	if changed, err := f.auctions.finalizeAuction(t.Context(), suspended.ID); !changed || err != nil {
		t.Fatalf("suspended storefront finalization: %v %v", changed, err)
	}
	if rows := f.notificationRows(suspended.ID); len(rows) != 0 {
		t.Fatalf("suspended storefront generated seller notifications: %+v", rows)
	}
}

func TestNotificationFailureRollsBackAuctionChanges(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	auction := f.shortAuction(3)
	checkStatus(t, f.bid("first", auction.ID, "first-key", 2500), 201)
	var invalidations []int64
	f.auctions.notifyChange = func(id int64) { invalidations = append(invalidations, id) }

	f.exec("ALTER TABLE notifications ADD CONSTRAINT fail_notifications CHECK (false)")
	checkStatus(t, f.bid("second", auction.ID, "higher-key", 2750), 500)
	assertBidState(t, f, auction.ID, first.ID, 2500, 1)
	f.exec("ALTER TABLE notifications DROP CONSTRAINT fail_notifications")

	f.exec(`
		CREATE FUNCTION fail_notification_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'injected notification commit failure';
		END;
		$$;
		CREATE CONSTRAINT TRIGGER fail_notifications AFTER INSERT ON notifications
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_notification_commit()
	`)
	checkStatus(t, f.bid("second", auction.ID, "higher-key", 2750), 503)
	assertBidState(t, f, auction.ID, first.ID, 2500, 1)
	if rows := f.notificationRows(auction.ID); len(rows) != 0 || len(invalidations) != 0 {
		t.Fatalf("failed bid left notifications or invalidations: %+v %v", rows, invalidations)
	}
	f.exec("DROP TRIGGER fail_notifications ON notifications")

	checkStatus(t, f.bid("second", auction.ID, "higher-key", 2750), 201)
	checkStatus(t, f.bid("second", auction.ID, "higher-key", 2750), 200)
	assertBidState(t, f, auction.ID, second.ID, 2750, 2)
	if rows := f.notificationRows(auction.ID); len(rows) != 1 || !slices.Equal(invalidations, []int64{auction.ID}) {
		t.Fatalf("unexpected retry notifications or invalidations: %+v %v", rows, invalidations)
	}

	f.waitUntilDeadline(auction.ID)
	f.exec("ALTER TABLE notifications ADD CONSTRAINT fail_notifications CHECK (event_type = 'outbid')")
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); changed || err == nil {
		t.Fatalf("finalization with failed notification insert: %v %v", changed, err)
	}
	assertFinalizationUnchanged(t, f, auction)
	if rows := f.notificationRows(auction.ID); len(rows) != 1 || len(invalidations) != 1 {
		t.Fatalf("failed finalization left notifications or invalidations: %+v %v", rows, invalidations)
	}
	f.exec("ALTER TABLE notifications DROP CONSTRAINT fail_notifications")
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("finalization retry: %v %v", changed, err)
	}
	if rows := f.notificationRows(auction.ID); len(rows) != 4 || len(invalidations) != 2 {
		t.Fatalf("unexpected finalization retry notifications or invalidations: %+v %v", rows, invalidations)
	}
}

func TestConcurrentBidsWithOverlappingNotificationRecipients(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	left, right := f.openBidAuction(), f.openBidAuction()
	checkStatus(t, f.bid("first", left.ID, "first-left", 2500), 201)
	checkStatus(t, f.bid("second", right.ID, "first-right", 2500), 201)

	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM auctions WHERE id IN ($1, $2) FOR UPDATE", left.ID, right.ID)
	leftBid := f.bidAsync("second", left.ID, "second-left", 2750)
	rightBid := f.bidAsync("first", right.ID, "second-right", 2750)
	blocker := gate.Conn().PgConn().PID()
	waitCtx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	for {
		var waiting int
		if err := f.db.QueryRow(waitCtx, `
			SELECT count(*) FROM pg_stat_activity WHERE application_name = current_setting('application_name')
			AND $1::int = ANY(pg_blocking_pids(pid))`, int32(blocker)).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	commit(t, gate)
	checkStatus(t, awaitResponse(t, leftBid), 201)
	checkStatus(t, awaitResponse(t, rightBid), 201)

	for id, recipient := range map[int64]int64{left.ID: first.ID, right.ID: second.ID} {
		rows := f.notificationRows(id)
		if len(rows) != 1 || rows[0].recipient != recipient || rows[0].kind != "outbid" {
			t.Fatalf("auction %d: expected one outbid for %d, got %+v", id, recipient, rows)
		}
	}
}
