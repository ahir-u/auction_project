package auctions

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/ahir-u/auction_project/backend/internal/notifications"
	"github.com/ahir-u/auction_project/backend/internal/orders"
	"github.com/ahir-u/auction_project/backend/internal/payments"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type fixture struct {
	t        *testing.T
	db       *pgxpool.Pool
	auctions *Service
	site     http.Handler
	files    *storage.Local
	cookies  map[string]*http.Cookie
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWithPayments(t, nil)
}

func newFixtureWithPayments(t *testing.T, provider payments.Provider) *fixture {
	t.Helper()
	if os.Getenv("AUCTIONS_TEST_POSTGRES") != "1" {
		t.Skip("set AUCTIONS_TEST_POSTGRES=1 and PG* for a disposable PostgreSQL database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "auctions_test_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.RuntimeParams["application_name"] = schema
	config.MaxConns = max(6, config.MaxConns)
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	paths, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(paths) != 4 {
		t.Fatalf("find migrations: %v %v", paths, err)
	}
	f := &fixture{t: t, db: db, cookies: make(map[string]*http.Cookie)}
	for _, path := range paths {
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f.exec(string(script))
	}
	if err := marketplace.SeedCategories(ctx, db); err != nil {
		t.Fatal(err)
	}
	sessions, err := auth.New(db, auth.Config{InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	f.files, err = storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.files.Close() })
	mux := http.NewServeMux()
	sessions.RegisterRoutes(mux)
	notifications.New(db).RegisterRoutes(mux, sessions)
	var merchant string
	if provider != nil {
		merchant = provider.MerchantID()
	}
	orders.New(db, merchant).RegisterRoutes(mux, sessions)
	payments.New(db, provider).RegisterRoutes(mux, sessions)
	marketplace.New(db, f.files).RegisterRoutes(mux, sessions)
	f.auctions = New(db, f.files, nil)
	f.auctions.RegisterRoutes(mux, sessions)
	f.site = auth.ProtectCrossOrigin(mux)
	return f
}

func (f *fixture) exec(sql string, values ...any) {
	f.t.Helper()
	if _, err := f.db.Exec(context.Background(), sql, values...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) serve(actor, method, path string, value any) *httptest.ResponseRecorder {
	var body []byte
	if value != nil {
		var err error
		body, err = json.Marshal(value)
		if err != nil {
			panic(err)
		}
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(body))
	if method == "POST" && path == "/api/auth/register" {
		request.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", len(f.cookies)+1)
	}
	if value != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie := f.cookies[actor]; cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	f.site.ServeHTTP(response, request)
	return response
}

func (f *fixture) request(actor, method, path string, body any, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	response := f.serve(actor, method, path, body)
	checkStatus(f.t, response, status)
	return response
}

func checkStatus(t *testing.T, response *httptest.ResponseRecorder, status int) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("got HTTP %d, want %d: %s", response.Code, status, response.Body)
	}
}

func decode[T any](t *testing.T, response *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(response.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode %s: %v", response.Body, err)
	}
	return value
}

func (f *fixture) register(actor, account string) auth.User {
	f.t.Helper()
	input := map[string]string{
		"email": actor + "@example.test", "password": "a long auction test passphrase",
		"first_name": "Dana", "last_name": "Kim", "account_type": account,
	}
	if account == "seller" {
		input["storefront_name"] = actor + " games"
	}
	response := f.request("", "POST", "/api/auth/register", input, 201)
	f.cookies[actor] = response.Result().Cookies()[0]
	return decode[auth.User](f.t, response)
}

func (f *fixture) listing(actor, title, category string) marketplace.Listing {
	f.t.Helper()
	var id int64
	if err := f.db.QueryRow(context.Background(), "SELECT id FROM categories WHERE slug = $1", category).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return decode[marketplace.Listing](f.t, f.request(actor, "POST", "/api/listings", map[string]any{
		"title": title, "category_id": httpapi.IDString(id), "description": "Original description.",
		"item_condition": "good", "is_bundle": true, "city": "Astana",
	}, 201))
}

func draftInput(listingID, cents int64) map[string]any {
	return map[string]any{
		"listing_id": httpapi.IDString(listingID), "format": "english",
		"starting_price_cents": cents, "minimum_increment_cents": 250, "duration_seconds": 86400,
	}
}

func (f *fixture) draft(actor string, listingID, cents int64) sellerAuction {
	f.t.Helper()
	return decode[sellerAuction](f.t, f.request(actor, "POST", "/api/auctions", draftInput(listingID, cents), 201))
}

func auctionPath(id int64) string { return "/api/auctions/" + httpapi.IDString(id) }

func clock(t *testing.T, db *pgxpool.Pool) time.Time {
	t.Helper()
	var now time.Time
	if err := db.QueryRow(context.Background(), "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

func errorCode(t *testing.T, response *httptest.ResponseRecorder, want string) {
	t.Helper()
	value := decode[struct {
		Error httpapi.Problem `json:"error"`
	}](t, response)
	if value.Error.Code != want {
		t.Fatalf("got %q, want %q", value.Error.Code, want)
	}
}

func TestSellerAuctionPermissionsAndDraftEditing(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	employee := f.register("employee", "seller")
	f.register("other", "seller")
	f.register("buyer", "buyer")
	f.exec("UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id = $2",
		owner.Seller.StorefrontID, employee.ID)
	ownListing := f.listing("owner", "Owner lot", "dice")
	employeeListing := f.listing("employee", "Employee lot", "dice")
	input := draftInput(employeeListing.ID, 2500)
	f.request("", "POST", "/api/auctions", input, 401)
	f.request("buyer", "POST", "/api/auctions", input, 403)
	f.request("other", "POST", "/api/auctions", input, 404)
	f.request("employee", "POST", "/api/auctions", draftInput(ownListing.ID, 2500), 404)
	draft := f.draft("employee", employeeListing.ID, 2500)
	ownerDraft := f.draft("owner", ownListing.ID, 2500)
	path := auctionPath(draft.ID)
	sellerPath := "/api/seller/auctions/" + httpapi.IDString(draft.ID)
	if draft.Status != "draft" || draft.StartsAt != nil || draft.EndsAt != nil || draft.Currency != "USD" {
		t.Fatalf("draft has published fields: %+v", draft)
	}
	f.request("", "GET", sellerPath, nil, 401)
	f.request("buyer", "GET", sellerPath, nil, 403)
	f.request("other", "GET", sellerPath, nil, 404)
	f.request("employee", "GET", "/api/seller/auctions/"+httpapi.IDString(ownerDraft.ID), nil, 404)
	f.request("owner", "GET", sellerPath, nil, 200)
	f.request("", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 401)
	f.request("buyer", "POST", path+"/cancel", nil, 403)
	f.request("other", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 404)
	f.request("other", "POST", path+"/cancel", nil, 404)

	ours := decode[[]sellerAuction](t, f.request("owner", "GET", "/api/seller/auctions", nil, 200))
	theirs := decode[[]sellerAuction](t, f.request("employee", "GET", "/api/seller/auctions", nil, 200))
	if len(ours) != 2 || len(theirs) != 1 || theirs[0].ID != draft.ID {
		t.Fatalf("unexpected visibility: %+v %+v", ours, theirs)
	}
	errorCode(t, f.request("owner", "PATCH", path, map[string]any{"format": "vickrey"}, 400), "unsupported_format")
	f.request("owner", "PATCH", path, map[string]any{"duration_seconds": nil}, 400)
	f.request("owner", "PATCH", path, map[string]any{"starting_price_cents": 23.56}, 400)
	f.request("owner", "PATCH", path, map[string]any{"listing_id": "1"}, 400)
	f.request("owner", "PATCH", path, map[string]any{}, 400)
	update := map[string]any{"starting_price_cents": 3000, "duration_seconds": 259200}
	edited := decode[sellerAuction](t, f.request("owner", "PATCH", path, update, 200))
	if edited.StartingPrice != 3000 || edited.Duration != 259200 || *edited.MinimumIncrement != 250 {
		t.Fatalf("patch lost terms: %+v", edited)
	}

	f.exec("UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", employee.ID)
	f.request("employee", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 403)
	f.exec("UPDATE users SET status = 'suspended' WHERE id = $1", owner.ID)
	f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 401)
}

func TestPublicationAndCancellationLifecycle(t *testing.T) {
	f := newFixture(t)
	owner := f.register("owner", "seller")
	buyer := f.register("buyer", "buyer")
	listing := f.listing("owner", "English lot", "dice")
	draft := f.draft("owner", listing.ID, 2500)
	path := auctionPath(draft.ID)

	for _, state := range []string{"reserved", "sold"} {
		f.exec("UPDATE listings SET sale_state = $2 WHERE id = $1", listing.ID, state)
		errorCode(t, f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 409), "listing_unavailable")
	}
	f.exec("UPDATE listings SET sale_state = 'available' WHERE id = $1", listing.ID)
	before := clock(t, f.db)
	active := decode[sellerAuction](t, f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 200))
	after := clock(t, f.db)
	if active.Status != "active" || active.StartsAt.Before(before) || active.StartsAt.After(after) ||
		active.EndsAt.Sub(*active.StartsAt) != 24*time.Hour || !active.UpdatedAt.Equal(*active.StartsAt) {
		t.Fatalf("invalid publication clocks: %+v", active)
	}
	errorCode(t, f.request("owner", "POST", path+"/publish", publication{ExpectedRevision: draft.UpdatedAt}, 409), "auction_not_draft")
	errorCode(t, f.request("owner", "PATCH", path, map[string]int{"duration_seconds": 3600}, 409), "auction_not_draft")
	draft2 := f.draft("owner", listing.ID, 2500)
	errorCode(t, f.request("owner", "POST", auctionPath(draft2.ID)+"/publish", publication{ExpectedRevision: draft2.UpdatedAt}, 409), "listing_already_active")
	dropped := decode[sellerAuction](t, f.request("owner", "POST", auctionPath(draft2.ID)+"/cancel", nil, 200))
	if dropped.Status != "cancelled" || dropped.ClosedAt == nil || *dropped.CancelReason != "draft_discarded" || dropped.StartsAt != nil {
		t.Fatalf("invalid discarded draft: %+v", dropped)
	}
	closed := decode[sellerAuction](t, f.request("owner", "POST", path+"/cancel", nil, 200))
	if closed.Status != "cancelled" || closed.ClosedAt.Before(*active.StartsAt) ||
		*closed.CancelReason != "seller_cancelled" || !closed.EndsAt.Equal(*active.EndsAt) {
		t.Fatalf("invalid cancellation: %+v", closed)
	}
	f.request("owner", "POST", path+"/cancel", nil, 409)

	rows, err := f.db.Query(context.Background(), `
		SELECT event_type, created_at FROM auction_events WHERE auction_id = $1 AND actor_user_id = $2 ORDER BY id`,
		draft.ID, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	type event struct {
		Type string
		At   time.Time
	}
	events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[event])
	if err != nil || len(events) != 2 || events[0].Type != "auction_published" || !events[0].At.Equal(*active.StartsAt) ||
		events[1].Type != "auction_cancelled" || !events[1].At.Equal(*closed.ClosedAt) {
		t.Fatalf("unexpected audit events: %+v (%v)", events, err)
	}
	var state string
	var results int
	if err := f.db.QueryRow(context.Background(), `
		SELECT sale_state, (SELECT count(*) FROM auction_results) FROM listings WHERE id = $1`, listing.ID).Scan(&state, &results); err != nil ||
		state != "available" || results != 0 {
		t.Fatalf("publication or cancellation modified sale state/results: %q %d %v", state, results, err)
	}

	withBid := f.draft("owner", listing.ID, 3000)
	withBidPath := auctionPath(withBid.ID)
	f.request("owner", "POST", withBidPath+"/publish", publication{ExpectedRevision: withBid.UpdatedAt}, 200)
	f.addBid(withBid.ID, buyer.ID, 3200)
	errorCode(t, f.request("owner", "POST", withBidPath+"/cancel", nil, 409), "auction_has_bids")

	expiring := f.draft("owner", f.listing("owner", "Expiring lot", "dice").ID, 2000)
	f.expire(expiring.ID)
	expiredPath := auctionPath(expiring.ID)
	errorCode(t, f.request("owner", "POST", expiredPath+"/cancel", nil, 409), "auction_expired")
	f.exec("UPDATE auctions SET status = 'ended', closed_at = clock_timestamp() WHERE id = $1", expiring.ID)
	errorCode(t, f.request("owner", "POST", expiredPath+"/cancel", nil, 409), "auction_not_cancellable")
}

func (f *fixture) addBid(auctionID, buyerID, amount int64) {
	f.t.Helper()
	f.exec(`INSERT INTO bids (auction_id, bidder_id, amount_cents, idempotency_key, accepted_at)
		SELECT id, $2, $3, $4, LEAST(clock_timestamp(), ends_at - interval '1 microsecond')
		FROM auctions WHERE id = $1`, auctionID, buyerID, amount, rand.Text())
}

func (f *fixture) expire(id int64) {
	f.t.Helper()
	f.openWithRemainingTime(id, 0)
}

func (f *fixture) openWithRemainingTime(id int64, seconds float64) {
	f.t.Helper()
	f.exec(`
		WITH instant AS MATERIALIZED (SELECT clock_timestamp() + make_interval(secs => $2) AS at)
		UPDATE auctions a SET status = 'active', starts_at = at - make_interval(secs => a.duration_seconds),
			ends_at = at, listing_snapshot = jsonb_build_object('version', 1, 'title', l.title,
				'description', l.description, 'item_condition', l.item_condition, 'category_id', c.id,
				'category_name', c.name, 'is_bundle', l.is_bundle, 'city', l.city, 'images', '[]'::jsonb)
		FROM instant, listings l JOIN categories c ON c.id = l.category_id
		WHERE a.id = $1 AND a.listing_id = l.id`, id, seconds)
}
