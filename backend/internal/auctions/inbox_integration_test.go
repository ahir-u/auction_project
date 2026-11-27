package auctions

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

type inboxItem struct {
	ID        string         `json:"id"`
	EventType string         `json:"event_type"`
	Payload   map[string]any `json:"payload"`
	CreatedAt time.Time      `json:"created_at"`
	ReadAt    *time.Time     `json:"read_at"`
}

type inboxPage struct {
	Items      []inboxItem `json:"notifications"`
	NextCursor *string     `json:"next_cursor"`
}

func (f *fixture) seedNotification(userID int64, at time.Time) string {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(f.t.Context(), `
		INSERT INTO notifications (user_id, event_type, created_at) VALUES ($1, 'future_event', $2) RETURNING id`,
		userID, at).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return httpapi.IDString(id)
}

func (f *fixture) assertUnread(actor string, count int) {
	f.t.Helper()
	type unread struct {
		Count int `json:"unread_count"`
	}
	if got := decode[unread](f.t, f.request(actor, "GET", "/api/notifications/unread-count", nil, 200)); got.Count != count {
		f.t.Fatalf("%s has %d unread, want %d", actor, got.Count, count)
	}
}

func TestPrivateNotificationInbox(t *testing.T) {
	f := newFixture(t)
	const path = "/api/notifications"
	for _, endpoint := range [][2]string{
		{"GET", path}, {"GET", path + "/unread-count"}, {"PATCH", path + "/1/read"}, {"PATCH", path + "/read-all"},
	} {
		res := f.request("", endpoint[0], endpoint[1], nil, 401)
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("guest response lacks no-store")
		}
	}

	buyer := f.register("buyer", "buyer")
	seller := f.register("seller", "seller")
	empty := decode[inboxPage](t, f.request("buyer", "GET", path, nil, 200))
	if empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatalf("unexpected empty inbox: %+v", empty)
	}
	at := clock(t, f.db).Add(time.Hour)
	first := f.seedNotification(buyer.ID, at)
	second := f.seedNotification(buyer.ID, at)
	third := f.seedNotification(buyer.ID, at)
	other := f.seedNotification(seller.ID, at)
	f.assertUnread("buyer", 3)
	f.assertUnread("seller", 1)
	f.request("buyer", "GET", path+"?user_id="+httpapi.IDString(seller.ID), nil, 400)
	cross := f.request("buyer", "PATCH", path+"/"+other+"/read", nil, 404)
	missing := f.request("buyer", "PATCH", path+"/999999/read", nil, 404)
	if cross.Body.String() != missing.Body.String() {
		t.Fatal("reading another user's notification discloses existence")
	}
	req := httptest.NewRequest("PATCH", path+"/"+second+"/read", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Header.Set("Origin", "https://elsewhere.example")
	req.AddCookie(f.cookies["buyer"])
	res := httptest.NewRecorder()
	f.site.ServeHTTP(res, req)
	checkStatus(t, res, 403)

	response := f.request("buyer", "GET", path+"?limit=2", nil, 200)
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("successful inbox response lacks no-store")
	}
	page := decode[inboxPage](t, response)
	if len(page.Items) != 2 || page.Items[0].ID != third || page.Items[1].ID != second || page.NextCursor == nil {
		t.Fatalf("unexpected newest page: %+v", page)
	}
	f.seedNotification(buyer.ID, at.Add(time.Microsecond))
	older := decode[inboxPage](t, f.request("buyer", "GET", path+"?limit=2&cursor="+*page.NextCursor, nil, 200))
	if len(older.Items) != 1 || older.Items[0].ID != first || older.NextCursor != nil {
		t.Fatalf("unexpected second page: %+v", older)
	}

	readPath := path + "/" + third + "/read"
	marked := decode[inboxItem](t, f.request("buyer", "PATCH", readPath, nil, 200))
	repeated := decode[inboxItem](t, f.request("buyer", "PATCH", readPath, nil, 200))
	if marked.ID != third || marked.ReadAt == nil || !marked.ReadAt.Equal(at.Truncate(time.Microsecond)) ||
		repeated.ReadAt == nil || !repeated.ReadAt.Equal(*marked.ReadAt) {
		t.Fatalf("mark/read repeat changed timestamp or ignored clock adjustment: %+v %+v", marked, repeated)
	}
	f.assertUnread("buyer", 3)
	unreadPage := decode[inboxPage](t, f.request("buyer", "GET", path+"?unread=true", nil, 200))
	if len(unreadPage.Items) != 3 {
		t.Fatalf("unexpected unread page: %+v", unreadPage)
	}
	for _, item := range unreadPage.Items {
		if item.ReadAt != nil || item.ID == third {
			t.Fatalf("read item in unread page: %+v", item)
		}
	}

	type markedAll struct {
		Updated int `json:"updated_count"`
	}
	for _, count := range []int{3, 0} {
		result := decode[markedAll](t, f.request("buyer", "PATCH", path+"/read-all", nil, 200))
		if result.Updated != count {
			t.Fatalf("updated %d rows, want %d", result.Updated, count)
		}
	}
	f.assertUnread("buyer", 0)
	f.assertUnread("seller", 1)
	f.exec("UPDATE users SET status = 'suspended' WHERE id = $1", seller.ID)
	f.request("seller", "GET", path, nil, 401)
}

func TestReadAllDoesNotMarkAnInFlightInsert(t *testing.T) {
	f := newFixture(t)
	buyer := f.register("buyer", "buyer")
	at := clock(t, f.db)
	existing := f.seedNotification(buyer.ID, at)
	id, _ := httpapi.ParseID(existing)
	gate := f.transaction()
	execTx(t, gate, "SELECT id FROM notifications WHERE id = $1 FOR UPDATE", id)
	pending := f.async("buyer", http.MethodPatch, "/api/notifications/read-all", nil)
	f.waitBlocked(gate.Conn().PgConn().PID())
	concurrent := f.seedNotification(buyer.ID, at)
	commit(t, gate)
	checkStatus(t, awaitResponse(t, pending), 200)

	f.assertUnread("buyer", 1)
	inbox := decode[inboxPage](t, f.request("buyer", "GET", "/api/notifications?unread=true", nil, 200))
	if len(inbox.Items) != 1 || inbox.Items[0].ID != concurrent {
		t.Fatalf("unexpected inbox after concurrent read-all: %+v", inbox)
	}
}

func TestHistoricalNotificationRemainsWhenAuctionIsHidden(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	auction := f.shortAuction(0)
	if changed, err := f.auctions.finalizeAuction(t.Context(), auction.ID); !changed || err != nil {
		t.Fatalf("finalization: %v %v", changed, err)
	}
	f.exec("UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("owner", "GET", auctionPath(auction.ID), nil, 404)
	inbox := decode[inboxPage](t, f.request("owner", "GET", "/api/notifications", nil, 200))
	if len(inbox.Items) != 1 || inbox.Items[0].Payload["auction_id"] != httpapi.IDString(auction.ID) {
		t.Fatalf("historical inbox: %+v", inbox)
	}
}
