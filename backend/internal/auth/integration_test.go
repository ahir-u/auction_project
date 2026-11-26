package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const testPassword = "a long café passphrase "

func isolatedDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	if os.Getenv("AUTH_TEST_POSTGRES") != "1" {
		t.Skip("set AUTH_TEST_POSTGRES=1 and PG* for a disposable PostgreSQL database")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	schema := "auth_test_" + strings.ToLower(rand.Text())
	schemaIdentifier := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schemaIdentifier); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+schemaIdentifier+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config := admin.Config()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	for _, migration := range []string{"000001_initial_schema.up.sql", "000002_sessions.up.sql", "000003_email_verification_tokens.up.sql"} {
		sql, err := os.ReadFile(filepath.Join("..", "..", "migrations", migration))
		if err != nil {
			t.Fatal(err)
		}
		execSQL(t, pool, string(sql))
	}
	return pool
}

func execSQL(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func testService(t *testing.T, pool *pgxpool.Pool, insecureCookies bool) (*Service, *http.ServeMux) {
	t.Helper()
	service, err := New(pool, Config{InsecureCookies: insecureCookies})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return service, mux
}

func authRequest(handler http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			panic(err)
		}
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func requestStatus(t *testing.T, handler http.Handler, method, path string, body any, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
	t.Helper()
	response := authRequest(handler, method, path, body, cookie)
	if response.Code != want || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s = %d, want %d. Body %s", method, path, response.Code, want, response.Body)
	}
	return response
}

func registrationBody(email, accountType string) map[string]string {
	return map[string]string{
		"email": email, "password": testPassword, "first_name": "Test",
		"last_name": "Person", "account_type": accountType,
	}
}

func responseCookie(t *testing.T, response *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != cookieName {
		t.Fatal("expected one auction session cookie")
	}
	return cookies[0]
}

func responseUser(t *testing.T, response *httptest.ResponseRecorder) User {
	t.Helper()
	var user User
	if err := json.Unmarshal(response.Body.Bytes(), &user); err != nil || user.ID <= 0 {
		t.Fatalf("invalid user DTO: %v", err)
	}
	for _, secret := range []string{"password", "token", "session", "expires_at"} {
		if strings.Contains(response.Body.String(), secret) {
			t.Fatalf("unexpected %s field in user DTO", secret)
		}
	}
	return user
}

func TestBuyerSessionLifecycle(t *testing.T) {
	pool := isolatedDatabase(t)
	_, mux := testService(t, pool, false)
	handler := ProtectCrossOrigin(mux)
	buyer := registrationBody("  Buyer@Example.Test ", "buyer")
	buyer["nickname"] = " Tabletop "
	buyer["phone"] = " +7 123 "

	registered := requestStatus(t, handler, "POST", "/api/auth/register", buyer, nil, 201)
	user := responseUser(t, registered)
	if user.Email != "buyer@example.test" || user.EmailVerified || user.AccountType != Buyer ||
		user.Buyer == nil || user.Buyer.Nickname == nil || *user.Buyer.Nickname != "Tabletop" || user.Seller != nil {
		t.Fatalf("unexpected buyer %+v", user)
	}
	first := responseCookie(t, registered)
	if !first.Secure || !first.HttpOnly || first.SameSite != http.SameSiteLaxMode || first.Path != "/" || first.Domain != "" {
		t.Fatal("unexpected production cookie attributes")
	}
	digest := tokenDigest(first.Value)
	var expires time.Time
	var durationSeconds int
	var phone string
	err := pool.QueryRow(context.Background(), `
		SELECT expires_at, extract(epoch FROM expires_at - sessions.created_at)::int, phone
		FROM sessions JOIN users ON users.id = sessions.user_id WHERE token_hash = $1`, digest).
		Scan(&expires, &durationSeconds, &phone)
	if err != nil || !expires.Equal(first.Expires) || durationSeconds != 86400 || phone != "+7 123" {
		t.Fatalf("unexpected stored session or user data: %v", err)
	}
	me := requestStatus(t, handler, "GET", "/api/auth/me", nil, first, 200)
	if !reflect.DeepEqual(responseUser(t, me), user) {
		t.Fatal("register and me produced different user DTOs")
	}

	login := map[string]string{"email": " Buyer@example.test ", "password": testPassword}
	wrong := map[string]string{"email": login["email"], "password": strings.TrimSpace(testPassword)}
	unknown := map[string]string{"email": "absent@example.test", "password": testPassword}
	badPassword := requestStatus(t, handler, "POST", "/api/auth/login", wrong, first, 401)
	absent := requestStatus(t, handler, "POST", "/api/auth/login", unknown, nil, 401)
	if badPassword.Body.String() != absent.Body.String() || len(badPassword.Result().Cookies()) != 0 {
		t.Fatal("invalid credentials must have a generic response and set no cookie")
	}

	secondLogin := requestStatus(t, handler, "POST", "/api/auth/login", login, nil, 200)
	second := responseCookie(t, secondLogin)
	rotatedLogin := requestStatus(t, handler, "POST", "/api/auth/login", login, first, 200)
	rotated := responseCookie(t, rotatedLogin)
	if first.Value == second.Value || first.Value == rotated.Value || second.Value == rotated.Value ||
		secondLogin.Body.String() != me.Body.String() || rotatedLogin.Body.String() != me.Body.String() {
		t.Fatal("login must issue independent tokens and return the same user DTO")
	}
	requestStatus(t, handler, "GET", "/api/auth/me", nil, first, 401)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, second, 200)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, rotated, 200)

	logout := requestStatus(t, handler, "POST", "/api/auth/logout", nil, rotated, 204)
	cleared := responseCookie(t, logout)
	if cleared.MaxAge != -1 || cleared.Value != "" || cleared.Expires.After(time.Now()) ||
		cleared.Path != rotated.Path || cleared.Domain != rotated.Domain || cleared.Secure != rotated.Secure ||
		cleared.HttpOnly != rotated.HttpOnly || cleared.SameSite != rotated.SameSite {
		t.Fatal("logout must expire the same cookie")
	}
	requestStatus(t, handler, "POST", "/api/auth/logout", nil, rotated, 204)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, rotated, 401)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, second, 200)
	execSQL(t, pool, `
		UPDATE sessions SET created_at = now() - interval '1 day', expires_at = now() WHERE token_hash = $1`,
		tokenDigest(second.Value))
	requestStatus(t, handler, "GET", "/api/auth/me", nil, second, 401)

	active := responseCookie(t, requestStatus(t, handler, "POST", "/api/auth/login", login, nil, 200))
	execSQL(t, pool, "UPDATE users SET status = 'suspended' WHERE id = $1", user.ID)
	suspended := requestStatus(t, handler, "POST", "/api/auth/login", login, nil, 401)
	if suspended.Body.String() != absent.Body.String() {
		t.Fatal("suspension leaked through the login error")
	}
	requestStatus(t, handler, "GET", "/api/auth/me", nil, active, 401)
	execSQL(t, pool, "UPDATE users SET status = 'active' WHERE id = $1", user.ID)
	execSQL(t, pool, "DELETE FROM buyer_profiles WHERE user_id = $1", user.ID)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, active, 401)
	requestStatus(t, handler, "POST", "/api/auth/login", login, nil, 401)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, &http.Cookie{Name: cookieName, Value: "invalid"}, 401)
}

func TestSellerRegistrationAndAuthorization(t *testing.T) {
	pool := isolatedDatabase(t)
	service, mux := testService(t, pool, true)
	handler := ProtectCrossOrigin(mux)
	sellerBody := registrationBody("seller@example.test", "seller")
	requestStatus(t, handler, "POST", "/api/auth/register", sellerBody, nil, 400)
	sellerBody["storefront_name"] = "  Dice House  "
	registered := requestStatus(t, handler, "POST", "/api/auth/register", sellerBody, nil, 201)
	seller := responseUser(t, registered)
	if seller.EmailVerified || seller.Buyer != nil || seller.Seller == nil || seller.Seller.StorefrontName != "Dice House" ||
		!seller.CanAccessStorefront(seller.Seller.StorefrontID, Owner) ||
		seller.CanAccessStorefront(seller.Seller.StorefrontID+1) || seller.CanAccessStorefront(seller.Seller.StorefrontID, Employee) {
		t.Fatalf("unexpected seller %+v", seller)
	}
	cookie := responseCookie(t, registered)
	if cookie.Secure {
		t.Fatal("explicit local cookies must work over HTTP")
	}
	if me := requestStatus(t, handler, "GET", "/api/auth/me", nil, cookie, 200); !reflect.DeepEqual(responseUser(t, me), seller) {
		t.Fatal("seller profile did not persist with matching shape")
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, found := UserFromContext(r.Context())
		if !found || user.ID != seller.ID {
			t.Error("middleware did not provide the authenticated request's user")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.Handle("GET /test/seller", service.Authenticate(RequireAccountType(Seller, ok)))
	mux.Handle("GET /test/buyer", service.Authenticate(RequireAccountType(Buyer, ok)))
	mux.Handle("GET /test/verified", service.Authenticate(RequireVerifiedEmail(ok)))
	mux.Handle("GET /test/storefront", service.Authenticate(requirePermission(func(u User) bool {
		return u.CanAccessStorefront(seller.Seller.StorefrontID, Owner)
	}, ok)))

	requestStatus(t, handler, "GET", "/test/seller", nil, nil, 401)
	requestStatus(t, handler, "GET", "/test/seller", nil, cookie, 204)
	requestStatus(t, handler, "GET", "/test/buyer", nil, cookie, 403)
	requestStatus(t, handler, "GET", "/test/verified", nil, cookie, 403)
	requestStatus(t, handler, "GET", "/test/storefront", nil, cookie, 204)
	execSQL(t, pool, "UPDATE users SET email_verified_at = now() WHERE id = $1", seller.ID)
	requestStatus(t, handler, "GET", "/test/verified", nil, cookie, 204)
	execSQL(t, pool, "UPDATE seller_profiles SET membership_status = 'disabled' WHERE user_id = $1", seller.ID)
	requestStatus(t, handler, "GET", "/test/storefront", nil, cookie, 403)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, cookie, 200)
	execSQL(t, pool, "UPDATE seller_profiles SET membership_status = 'active' WHERE user_id = $1", seller.ID)
	execSQL(t, pool, "UPDATE storefronts SET status = 'suspended' WHERE id = $1", seller.Seller.StorefrontID)
	requestStatus(t, handler, "GET", "/test/storefront", nil, cookie, 403)
	execSQL(t, pool, "DELETE FROM seller_profiles WHERE user_id = $1", seller.ID)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, cookie, 401)
}

func TestConcurrentRegistrationConflictsAndRollback(t *testing.T) {
	pool := isolatedDatabase(t)
	_, mux := testService(t, pool, false)
	registerConcurrent := func(first, second map[string]string, conflictCode string) {
		t.Helper()
		start := make(chan struct{})
		results := make(chan *httptest.ResponseRecorder, 2)
		for _, body := range []map[string]string{first, second} {
			go func() {
				<-start
				results <- authRequest(mux, "POST", "/api/auth/register", body, nil)
			}()
		}
		close(start)
		statuses := map[int]int{}
		for range 2 {
			result := <-results
			statuses[result.Code]++
			if result.Code == 409 && (!strings.Contains(result.Body.String(), conflictCode) || len(result.Result().Cookies()) != 0) {
				t.Errorf("unexpected conflict body or cookie: %s", result.Body)
			}
		}
		if statuses[201] != 1 || statuses[409] != 1 {
			t.Fatalf("concurrent statuses = %v, expected one 201 and one 409", statuses)
		}
	}
	registerConcurrent(registrationBody("race@example.test", "buyer"), registrationBody(" RACE@example.test", "buyer"), "email_in_use")
	first := registrationBody("first@example.test", "buyer")
	second := registrationBody("second@example.test", "buyer")
	first["nickname"] = "Table Fan"
	second["nickname"] = "table fan"
	registerConcurrent(first, second, "nickname_in_use")

	execSQL(t, pool, `
		CREATE FUNCTION reject_session_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'synthetic private commit error'; END $$;
		CREATE CONSTRAINT TRIGGER reject_session_commit AFTER INSERT ON sessions
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_session_commit()`)
	seller := registrationBody("rollback@example.test", "seller")
	seller["storefront_name"] = "Rolled Back Shop"
	failure := requestStatus(t, mux, "POST", "/api/auth/register", seller, nil, 500)
	if len(failure.Result().Cookies()) != 0 || strings.Contains(failure.Body.String(), "synthetic") {
		t.Fatal("commit failure set a cookie or leaked a database error")
	}
	for table, want := range map[string]int{"users": 2, "buyer_profiles": 2, "sessions": 2, "storefronts": 0, "seller_profiles": 0} {
		var count int
		err := pool.QueryRow(context.Background(), "SELECT count(*) FROM "+table).Scan(&count)
		if err != nil || count != want {
			t.Fatalf("%s has %d rows, want %d: %v", table, count, want, err)
		}
	}
}

func TestEmailRateLimitAndCleanup(t *testing.T) {
	pool := isolatedDatabase(t)
	service, mux := testService(t, pool, false)
	buyer := registrationBody("cleanup@example.test", "buyer")
	cookie := responseCookie(t, requestStatus(t, mux, "POST", "/api/auth/register", buyer, nil, 201))
	for i := range loginEmailLimit + 1 {
		req := httptest.NewRequest("POST", "/api/auth/login", strings.NewReader(`{"email":" MISSING@EXAMPLE.TEST ","password":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:12345", i+1)
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, req)
		want := 401
		if i == loginEmailLimit {
			want = 429
		}
		if recorder.Code != want {
			t.Fatalf("email attempt %d = %d, want %d", i+1, recorder.Code, want)
		}
	}

	execSQL(t, pool, `
		INSERT INTO sessions (user_id, token_hash, created_at, expires_at)
		SELECT u.id, sha256(convert_to(i::text, 'UTF8')), now() - interval '2 days', now() - interval '1 day'
		FROM users AS u CROSS JOIN generate_series(1, 501) AS i`)
	for _, remaining := range []int{1, 0} {
		if err := service.cleanupExpiredSessions(context.Background()); err != nil {
			t.Fatal(err)
		}
		var expired int
		err := pool.QueryRow(context.Background(), "SELECT count(*) FROM sessions WHERE expires_at <= now()").Scan(&expired)
		if err != nil || expired != remaining {
			t.Fatalf("remaining expired sessions = %d, want %d: %v", expired, remaining, err)
		}
		requestStatus(t, mux, "GET", "/api/auth/me", nil, cookie, 200)
	}
}

func TestDatabaseFailureDoesNotMimicGuestOrClearCookie(t *testing.T) {
	config, err := pgxpool.ParseConfig("postgres://auth_test@127.0.0.1/auth_test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, mux := testService(t, pool, false)
	token, err := newSession()
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: cookieName, Value: token.token}
	requestStatus(t, mux, "GET", "/api/auth/me", nil, nil, 401)
	for _, route := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/auth/me", nil},
		{"POST", "/api/auth/logout", nil},
		{"POST", "/api/auth/login", map[string]string{"email": "test@example.test", "password": testPassword}},
		{"POST", "/api/auth/register", registrationBody("test@example.test", "buyer")},
	} {
		failure := requestStatus(t, mux, route.method, route.path, route.body, cookie, 503)
		if len(failure.Result().Cookies()) != 0 || strings.Contains(failure.Body.String(), "127.0.0.1") {
			t.Fatal("dependency failure set a cookie or leaked connection details")
		}
	}
}

func TestAuthenticationTimesOutOnBlockedSessionLookup(t *testing.T) {
	pool := isolatedDatabase(t)
	_, mux := testService(t, pool, false)
	buyer := registrationBody("slow-database@example.test", "buyer")
	cookie := responseCookie(t, requestStatus(t, mux, "POST", "/api/auth/register", buyer, nil, 201))

	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	lock, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback(context.Background())
	if _, err := lock.Exec(ctx, "LOCK TABLE sessions IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequestWithContext(ctx, "GET", "/api/auth/me", nil)
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || ctx.Err() != nil {
		t.Fatalf("auth must report 503 before the outer request deadline, got %d, outer context: %v", w.Code, ctx.Err())
	}
}
