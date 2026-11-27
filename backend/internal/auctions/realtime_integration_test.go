package auctions

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/realtime"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const realtimeTestOrigin = "https://auction.example"

type auctionEvent struct {
	Type      string `json:"type"`
	AuctionID string `json:"auction_id"`
}

func (f *fixture) publicAuctionStatuses(ctx context.Context, ids []int64) (map[int64]string, error) {
	return PublicAuctionStatuses(ctx, f.db, ids)
}

func (f *fixture) serveSubscriptions(hub *realtime.Hub) string {
	f.t.Helper()
	handler, err := hub.Handler(realtimeTestOrigin)
	if err != nil {
		f.t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /api/auctions/{id}/ws", handler)
	mux.Handle("/", f.site)
	server := httptest.NewServer(mux)
	f.t.Cleanup(server.Close)
	f.t.Cleanup(hub.Shutdown)
	return server.URL
}

func (f *fixture) subscribe(base string, id int64, wantStatus int) *websocket.Conn {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), time.Second)
	defer cancel()
	conn, response, err := websocket.Dial(ctx, base+auctionPath(id)+"/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{realtimeTestOrigin}},
	})
	if response == nil || response.StatusCode != wantStatus || (err == nil) != (wantStatus == http.StatusSwitchingProtocols) {
		f.t.Fatalf("expected upgrade status %d, got %v (%v)", wantStatus, response, err)
	}
	if conn != nil {
		f.t.Cleanup(func() { _ = conn.CloseNow() })
		f.expectEvent(conn, id, "subscribed")
	}
	return conn
}

func (f *fixture) expectEvent(conn *websocket.Conn, id int64, kind string) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), time.Second)
	defer cancel()
	var got auctionEvent
	if err := wsjson.Read(ctx, conn, &got); err != nil || got != (auctionEvent{kind, httpapi.IDString(id)}) {
		f.t.Fatalf("expected %s for auction %d, got %+v (%v)", kind, id, got, err)
	}
}

func TestAuctionSubscriptionChecksPublicDatabaseVisibility(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	draft := f.draft("owner", f.listing("owner", "Draft", "dice").ID, 2500)
	public := f.openBidAuction()
	hub := realtime.New(f.publicAuctionStatuses)
	base := f.serveSubscriptions(hub)
	f.subscribe(base, 999999, 404)
	f.subscribe(base, draft.ID, 404)
	conn := f.subscribe(base, public.ID, 101)

	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.subscribe(base, public.ID, 404)
	hub.Notify(public.ID)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, _, err := conn.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hidden auction subscription remained connected or emitted data (%v)", err)
	}
}

func TestAuctionNotificationsFollowSuccessfulCommits(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	buyer := f.verifiedBuyer("buyer")

	hub := realtime.New(f.publicAuctionStatuses)
	base := f.serveSubscriptions(hub)
	var notifications []int64
	f.auctions.notifyChange = func(id int64) {
		notifications = append(notifications, id)
		hub.Notify(id)
	}
	expectNotifications := func(want ...int64) {
		t.Helper()
		if !slices.Equal(notifications, want) {
			t.Fatalf("expected notifications %v, got %v", want, notifications)
		}
		notifications = nil
	}

	auction := f.openBidAuction()
	expectNotifications(auction.ID)
	conn := f.subscribe(base, auction.ID, 101)
	checkStatus(t, f.bid("buyer", auction.ID, "rejected-bid", 2000), 409)

	f.exec(`
		CREATE FUNCTION fail_bid_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.event_type = 'bid_accepted' THEN
				RAISE EXCEPTION 'injected commit failure';
			END IF;
			RETURN NEW;
		END;
		$$;
		CREATE CONSTRAINT TRIGGER fail_bid_commit AFTER INSERT ON auction_events
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_bid_commit()
	`)
	checkStatus(t, f.bid("buyer", auction.ID, "rollback-test", 2500), 503)
	assertBidState(t, f, auction.ID, 0, 0, 0)
	expectNotifications()
	f.exec("DROP TRIGGER fail_bid_commit ON auction_events")

	checkStatus(t, f.bid("buyer", auction.ID, "rollback-test", 2500), 201)
	f.expectEvent(conn, auction.ID, "auction.changed")
	assertBidState(t, f, auction.ID, buyer.ID, 2500, 1)
	checkStatus(t, f.bid("buyer", auction.ID, "rollback-test", 2500), 200)
	expectNotifications(auction.ID)

	cancellable := f.openBidAuction()
	expectNotifications(cancellable.ID)
	cancelConn := f.subscribe(base, cancellable.ID, 101)
	f.request("owner", "POST", auctionPath(cancellable.ID)+"/cancel", nil, 200)
	f.expectEvent(cancelConn, cancellable.ID, "auction.changed")
	f.request("", "GET", auctionPath(cancellable.ID), nil, 200)
	f.subscribe(base, cancellable.ID, 404)
	f.request("owner", "POST", auctionPath(cancellable.ID)+"/cancel", nil, 409)
	expectNotifications(cancellable.ID)

	expiring := f.shortAuction(0)
	expiredConn := f.subscribe(base, expiring.ID, 101)
	if changed, err := f.auctions.finalizeAuction(t.Context(), expiring.ID); !changed || err != nil {
		t.Fatalf("finalization failed: %v %v", changed, err)
	}
	f.expectEvent(expiredConn, expiring.ID, "auction.changed")
	detail := decode[publicDetail](t, f.request("", "GET", auctionPath(expiring.ID), nil, 200))
	if detail.Result == nil || detail.Result.Outcome != "unsold" {
		t.Fatalf("final result was not visible through REST: %+v", detail)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, _, err := expiredConn.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		t.Fatalf("expected terminal subscription to close after invalidation: %v", err)
	}
	if changed, err := f.auctions.finalizeAuction(t.Context(), expiring.ID); changed || err != nil {
		t.Fatalf("finalizer no-op failed: %v %v", changed, err)
	}
	expectNotifications(expiring.ID)
}

func TestBlockedRealtimeDispatchDoesNotDelayCommittedBids(t *testing.T) {
	f := newFixture(t)
	f.register("owner", "seller")
	first := f.verifiedBuyer("first")
	second := f.verifiedBuyer("second")
	auction := f.openBidAuction()

	var fail atomic.Bool
	var started sync.Once
	lookupStarted := make(chan struct{})
	release := make(chan struct{})
	hub := realtime.New(func(ctx context.Context, ids []int64) (map[int64]string, error) {
		if !fail.Load() {
			return f.publicAuctionStatuses(ctx, ids)
		}
		started.Do(func() { close(lookupStarted) })
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil, errors.New("injected visibility lookup failure")
	})
	base := f.serveSubscriptions(hub)
	f.subscribe(base, auction.ID, 101)
	f.auctions.notifyChange = hub.Notify
	fail.Store(true)
	defer close(release)

	accept := func(actor, key string, amount int64) {
		t.Helper()
		select {
		case response := <-f.bidAsync(actor, auction.ID, key, amount):
			checkStatus(t, response, 201)
		case <-time.After(time.Second):
			t.Fatal("bid blocked behind realtime delivery")
		}
	}
	accept("first", "first-accepted", 2500)
	select {
	case <-lookupStarted:
	case <-time.After(time.Second):
		t.Fatal("auction change did not reach the dispatcher")
	}
	assertBidState(t, f, auction.ID, first.ID, 2500, 1)
	accept("second", "second-accepted", 2750)
	assertBidState(t, f, auction.ID, second.ID, 2750, 2)
}
