package marketplace

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type marketFixture struct {
	t         *testing.T
	db        *pgxpool.Pool
	mux       *http.ServeMux
	cookies   map[string]*http.Cookie
	files     *storage.Local
	directory string
}

func isolatedMarketDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("MARKETPLACE_TEST_POSTGRES") != "1" {
		t.Skip("set MARKETPLACE_TEST_POSTGRES=1 and PG* for a disposable PostgreSQL database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "market_test_" + strings.ToLower(rand.Text())
	identifier := pgx.Identifier{schema}.Sanitize()
	execMarketSQL(t, admin, "CREATE SCHEMA "+identifier)
	t.Cleanup(func() { execMarketSQL(t, admin, "DROP SCHEMA "+identifier+" CASCADE") })
	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.ConnConfig.RuntimeParams["application_name"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	paths, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil || len(paths) == 0 {
		t.Fatalf("find migrations: %v %v", paths, err)
	}
	for _, path := range paths {
		script, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		execMarketSQL(t, db, string(script))
	}
	return db
}

func execMarketSQL(t *testing.T, db *pgxpool.Pool, statement string, args ...any) {
	t.Helper()
	if _, err := db.Exec(context.Background(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

func newMarketFixture(t *testing.T) *marketFixture {
	t.Helper()
	db := isolatedMarketDB(t)
	service, err := auth.New(db, auth.Config{InsecureCookies: true})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	directory := t.TempDir()
	files, err := storage.NewLocal(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	New(db, files).RegisterRoutes(mux, service)
	return &marketFixture{t: t, db: db, mux: mux, cookies: make(map[string]*http.Cookie), files: files, directory: directory}
}

func (f *marketFixture) request(actor, method, path string, body any, status int) *httptest.ResponseRecorder {
	f.t.Helper()
	res := f.serve(actor, method, path, body)
	if res.Code != status {
		f.t.Fatalf("%s %s as %q: got %d, want %d (%s)", method, path, actor, res.Code, status, res.Body)
	}
	return res
}

func (f *marketFixture) serve(actor, method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			f.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie := f.cookies[actor]; cookie != nil {
		req.AddCookie(cookie)
	}
	res := httptest.NewRecorder()
	f.mux.ServeHTTP(res, req)
	return res
}

func marketResponse[T any](t *testing.T, res *httptest.ResponseRecorder) T {
	t.Helper()
	var response T
	if err := json.Unmarshal(res.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response %q: %v", res.Body, err)
	}
	return response
}

func (f *marketFixture) register(actor, account string) auth.User {
	f.t.Helper()
	input := map[string]string{
		"email": actor + "@example.test", "password": "a long marketplace test passphrase",
		"first_name": "Dana", "last_name": "Kim", "account_type": account,
	}
	if account == "seller" {
		input["storefront_name"] = actor + " games"
	}
	res := f.request("", "POST", "/api/auth/register", input, 201)
	f.cookies[actor] = res.Result().Cookies()[0]
	return marketResponse[auth.User](f.t, res)
}

func (f *marketFixture) seed() []Category {
	f.t.Helper()
	for range 2 {
		if err := SeedCategories(context.Background(), f.db); err != nil {
			f.t.Fatal(err)
		}
	}
	return marketResponse[[]Category](f.t, f.request("", "GET", "/api/categories", nil, 200))
}

func (f *marketFixture) listingInput() map[string]any {
	return map[string]any{
		"title": "Board game collection", "description": "One lot with two games.",
		"category_id": idString(f.seed()[0].ID), "item_condition": "good", "is_bundle": true, "city": "Astana",
	}
}

func TestCategoriesInitialization(t *testing.T) {
	f := newMarketFixture(t)
	initial := marketResponse[[]Category](t, f.request("", "GET", "/api/categories", nil, 200))
	if initial == nil || len(initial) != 0 {
		t.Fatalf("expected an empty array, got %+v", initial)
	}
	categories := f.seed()
	if len(categories) != 5 {
		t.Fatalf("seed was not repeatable: %+v", categories)
	}
	want := map[string]string{"books": "Books", "figurines": "Figurines", "boardgames": "Board Games", "dice": "Dice", "other": "Other"}
	for _, category := range categories {
		if category.ID <= 0 || want[category.Slug] != category.Name {
			t.Fatalf("unexpected category %+v", category)
		}
		delete(want, category.Slug)
	}
}

func TestListingPermissionsAndEditing(t *testing.T) {
	f := newMarketFixture(t)
	owner := f.register("owner", "seller")
	employee := f.register("employee", "seller")
	f.register("outsider", "seller")
	f.register("buyer", "buyer")
	input := f.listingInput()
	f.request("", "GET", "/api/seller/listings", nil, 401)
	f.request("buyer", "GET", "/api/seller/listings", nil, 403)
	f.request("", "POST", "/api/listings", input, 401)
	f.request("buyer", "POST", "/api/listings", input, 403)

	execMarketSQL(t, f.db, "UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id = $2", owner.Seller.StorefrontID, employee.ID)
	owned := marketResponse[Listing](t, f.request("owner", "POST", "/api/listings", input, 201))
	created := marketResponse[Listing](t, f.request("employee", "POST", "/api/listings", input, 201))
	if created.StorefrontID != owner.Seller.StorefrontID || created.CreatedBySellerID != employee.ID || created.SaleState != "available" || !created.IsBundle {
		t.Fatalf("listing did not use authenticated storefront, creator and defaults: %+v", created)
	}
	var auctionCount int
	if err := f.db.QueryRow(context.Background(), "SELECT count(*) FROM auctions").Scan(&auctionCount); err != nil || auctionCount != 0 {
		t.Fatalf("creating a listing created an auction: count=%d, err=%v", auctionCount, err)
	}
	path := "/api/listings/" + idString(created.ID)
	ownerPath := "/api/listings/" + idString(owned.ID)
	change := map[string]any{"title": "Revised game collection", "city": nil}
	f.request("", "GET", path, nil, 401)
	f.request("buyer", "GET", path, nil, 403)
	f.request("outsider", "GET", path, nil, 404)
	f.request("outsider", "PATCH", path, change, 404)
	f.request("employee", "PATCH", ownerPath, change, 404)
	ownerListings := marketResponse[[]Listing](t, f.request("owner", "GET", "/api/seller/listings", nil, 200))
	employeeListings := marketResponse[[]Listing](t, f.request("employee", "GET", "/api/seller/listings", nil, 200))
	if len(ownerListings) != 2 || len(employeeListings) != 1 || employeeListings[0].ID != created.ID {
		t.Fatalf("listing visibility: owner=%+v employee=%+v", ownerListings, employeeListings)
	}
	f.request("employee", "PATCH", path, map[string]any{"description": "Updated by creator."}, 200)
	updated := marketResponse[Listing](t, f.request("owner", "PATCH", path, change, 200))
	if updated.Title != change["title"] || updated.City != nil || updated.Description != "Updated by creator." {
		t.Fatalf("patch did not preserve omitted fields: %+v", updated)
	}
	execMarketSQL(t, f.db, "UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", employee.ID)
	f.request("employee", "PATCH", path, change, 403)
	execMarketSQL(t, f.db, "UPDATE users SET status = 'suspended' WHERE id = $1", owner.ID)
	f.request("owner", "DELETE", path, nil, 401)
	execMarketSQL(t, f.db, "UPDATE users SET status = 'active' WHERE id = $1", owner.ID)
	execMarketSQL(t, f.db, "UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("owner", "POST", "/api/listings", input, 403)
	execMarketSQL(t, f.db, "UPDATE storefronts SET status = 'active' WHERE id = $1", owner.Seller.StorefrontID)
	execMarketSQL(t, f.db, "INSERT INTO favorites (buyer_id, listing_id) SELECT user_id, $1 FROM buyer_profiles", created.ID)
	f.request("owner", "DELETE", path, nil, 204)
	f.request("owner", "GET", path, nil, 404)
}

func TestListingValidationAndLifecycle(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	input := f.listingInput()
	input["category_id"] = "9223372036854775807"
	f.request("owner", "POST", "/api/listings", input, 400)
	input["category_id"] = idString(f.seed()[0].ID)
	input["sale_state"] = "sold"
	f.request("owner", "POST", "/api/listings", input, 400)
	delete(input, "sale_state")
	created := marketResponse[Listing](t, f.request("owner", "POST", "/api/listings", input, 201))
	path := "/api/listings/" + idString(created.ID)
	for _, invalid := range []map[string]any{{"title": "  "}, {"is_bundle": nil}, {"item_condition": "mint"}, {"category_id": "0"}, {"storefront_id": "1"}, {"description": nil}} {
		f.request("owner", "PATCH", path, invalid, 400)
	}
	for _, state := range []string{"reserved", "sold"} {
		execMarketSQL(t, f.db, "UPDATE listings SET sale_state = $1 WHERE id = $2", state, created.ID)
		f.request("owner", "PATCH", path, map[string]any{"title": "Eligible title"}, 409)
		f.request("owner", "DELETE", path, nil, 409)
	}
	execMarketSQL(t, f.db, "UPDATE listings SET sale_state = 'available' WHERE id = $1", created.ID)
	execMarketSQL(t, f.db, `
		INSERT INTO auctions (listing_id, status, starting_price_cents, minimum_increment_cents, duration_seconds,
			starts_at, ends_at, listing_snapshot)
		VALUES ($1, 'active', 100, 1, 3600, now(), now() + interval '1 hour', '{"version":1}')`, created.ID)
	f.request("owner", "PATCH", path, map[string]any{"title": "Eligible title"}, 409)
	f.request("owner", "DELETE", path, nil, 409)
	execMarketSQL(t, f.db, "UPDATE auctions SET status = 'cancelled', closed_at = now() WHERE listing_id = $1", created.ID)
	f.request("owner", "PATCH", path, map[string]any{"title": "Eligible title"}, 200)
	f.request("owner", "DELETE", path, nil, 409)
}

func TestStorefrontPublicViewAndOwnerEdit(t *testing.T) {
	f := newMarketFixture(t)
	owner := f.register("owner", "seller")
	employee := f.register("employee", "seller")
	execMarketSQL(t, f.db, "UPDATE seller_profiles SET role = 'employee', storefront_id = $1 WHERE user_id = $2", owner.Seller.StorefrontID, employee.ID)
	path := "/api/storefronts/" + idString(owner.Seller.StorefrontID)
	edit := map[string]any{"name": "Tabletop Shop", "description": "Independent shop", "city": "Astana", "address": "123 Example Street", "instagram_url": "https://www.instagram.com/tabletop/"}
	f.request("", "PATCH", path, edit, 401)
	f.request("employee", "PATCH", path, edit, 403)
	f.request("owner", "PATCH", path, map[string]any{"instagram_url": "https://instagram.com.example.org/fake"}, 400)
	f.request("owner", "PATCH", path, map[string]any{"status": "suspended"}, 400)
	f.request("owner", "PATCH", path, edit, 200)
	public := marketResponse[map[string]any](t, f.request("", "GET", path, nil, 200))
	if public["name"] != edit["name"] || public["address"] != edit["address"] || len(public) != 6 {
		t.Fatalf("unexpected public storefront: %+v", public)
	}
	execMarketSQL(t, f.db, "UPDATE storefronts SET status = 'suspended' WHERE id = $1", owner.Seller.StorefrontID)
	f.request("", "GET", path, nil, 404)
	f.request("owner", "PATCH", path, edit, 403)
}

func TestListingEditChecksAuctionAfterLock(t *testing.T) {
	f := newMarketFixture(t)
	f.register("owner", "seller")
	listing, path := f.createTestListing("owner")
	ctx := t.Context()
	publish, err := f.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer publish.Rollback(ctx)
	if _, err := publish.Exec(ctx, "SELECT id FROM listings WHERE id = $1 FOR UPDATE", listing.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := publish.Exec(ctx, `
		INSERT INTO auctions (listing_id, status, starting_price_cents, minimum_increment_cents, duration_seconds,
			starts_at, ends_at, listing_snapshot)
		VALUES ($1, 'active', 100, 1, 3600, now(), now() + interval '1 hour', '{"version":1}')`, listing.ID); err != nil {
		t.Fatal(err)
	}
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response <- f.serve("owner", "PATCH", path, map[string]any{"title": "Should never be saved"})
	}()
	waitForDatabaseLock(t, f.db, "FOR UPDATE OF l")
	if err := publish.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, <-response, 409)
	current := marketResponse[Listing](t, f.request("owner", "GET", path, nil, 200))
	if current.Title != listing.Title {
		t.Fatalf("listing changed after publication: %+v", current)
	}
}

func TestListingCreateRechecksMembershipAfterLockWait(t *testing.T) {
	f := newMarketFixture(t)
	owner := f.register("owner", "seller")
	input := f.listingInput()
	ctx := t.Context()
	revoke, err := f.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke.Rollback(ctx)
	if _, err := revoke.Exec(ctx, "UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", owner.ID); err != nil {
		t.Fatal(err)
	}
	response := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		response <- f.serve("owner", "POST", "/api/listings", input)
	}()
	waitForDatabaseLock(t, f.db, "FOR SHARE OF u, sp, sf")
	if err := revoke.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	requireStatus(t, <-response, 403)
	var created int
	if err := f.db.QueryRow(ctx, "SELECT count(*) FROM listings").Scan(&created); err != nil || created != 0 {
		t.Fatalf("inactive member created listings: count=%d, err=%v", created, err)
	}
}

func waitForDatabaseLock(t *testing.T, db *pgxpool.Pool, fragment string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()
	applicationName := db.Config().ConnConfig.RuntimeParams["application_name"]
	for {
		var waiting bool
		err := db.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_stat_activity
				WHERE application_name = $1 AND wait_event_type = 'Lock' AND strpos(query, $2) > 0)`,
			applicationName, fragment).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("query never waited for lock: %s", fragment)
		case <-ticker.C:
		}
	}
}
