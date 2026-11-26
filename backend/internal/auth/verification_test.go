package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

type capturedVerificationMail struct {
	mu     sync.Mutex
	to     []string
	bodies []string
	fail   bool
}

func (m *capturedVerificationMail) Send(_ context.Context, to, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.to = append(m.to, to)
	m.bodies = append(m.bodies, body)
	if m.fail {
		return errors.New("synthetic private SMTP error")
	}
	return nil
}

func (m *capturedVerificationMail) token(t *testing.T, index int) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if index >= len(m.bodies) {
		t.Fatalf("expected email %d, found %d", index+1, len(m.bodies))
	}
	return tokenFromMessage(t, m.bodies[index])
}

func tokenFromMessage(t *testing.T, body string) string {
	t.Helper()
	for _, word := range strings.Fields(body) {
		if !strings.HasPrefix(word, "https://auction.example.test/verify-email#token=") {
			continue
		}
		link, err := url.Parse(word)
		if err != nil {
			t.Fatal("invalid verification link")
		}
		return strings.TrimPrefix(link.Fragment, "token=")
	}
	t.Fatal("verification email did not contain a link to the configured origin")
	return ""
}

func verificationHandler(t *testing.T, pool *pgxpool.Pool, sender VerificationMailer) (*Service, *http.ServeMux) {
	t.Helper()
	service, err := New(pool, Config{Mailer: sender, AppBaseURL: "https://auction.example.test"})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	service.RegisterRoutes(mux)
	return service, mux
}

func responseCode(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var result struct {
		Error errorDetails
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || w.Code != status ||
		result.Error.Code != code || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("want %d %s, got %d %s", status, code, w.Code, result.Error.Code)
	}
}

func ageVerificationToken(t *testing.T, pool *pgxpool.Pool, email string) {
	t.Helper()
	execSQL(t, pool, "UPDATE email_verification_tokens SET created_at = now() - interval '2 minutes' WHERE email = $1", email)
}

func verifyBody(token string) map[string]string {
	return map[string]string{"token": token}
}

func TestVerificationLinkConfiguration(t *testing.T) {
	for _, tc := range []struct {
		value string
		local bool
		valid bool
	}{
		{"https://auction.example.test", false, true},
		{"http://localhost:5173/", true, true},
		{"http://localhost:5173", false, false},
		{"http://127.0.0.1:5173", true, true},
		{"http://auction.example.test", true, false},
		{"https://auction.example.test/path", false, false},
		{"https://secret@auction.example.test", false, false},
		{"https://auction.example.test?token=secret", false, false},
		{"https://auction.example.test#token=secret", false, false},
		{"https://auction.example.test:65536", false, false},
		{"", false, false},
	} {
		if _, err := parseAppOrigin(tc.value, tc.local); (err == nil) != tc.valid {
			t.Errorf("origin %q valid=%v, got %v", tc.value, tc.valid, err)
		}
	}
}

func TestRegistrationPersistsDigestAndVerificationWithoutSession(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	service, mux := verificationHandler(t, pool, mail)
	handler := ProtectCrossOrigin(mux)
	registered := requestStatus(t, handler, "POST", "/api/auth/register", registrationBody("buyer@example.test", "buyer"), nil, 201)
	user := responseUser(t, registered)
	if user.EmailVerified || !strings.Contains(registered.Body.String(), `"verification_email_delivery":"sent"`) || mail.to[0] != user.Email {
		t.Fatal("registration must report delivery of an email to the unverified account")
	}
	token := mail.token(t, 0)
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 32 || strings.Contains(registered.Body.String(), token) {
		t.Fatal("expected a URL-safe 32-byte token only in the email")
	}
	digest := sha256.Sum256(raw)
	var stored []byte
	var seconds int
	err = pool.QueryRow(context.Background(), `
		SELECT token_hash, extract(epoch FROM expires_at - created_at)::int
		FROM email_verification_tokens WHERE user_id = $1 AND email = $2`, user.ID, user.Email).Scan(&stored, &seconds)
	if err != nil || !bytes.Equal(stored, digest[:]) || seconds != 86400 {
		t.Fatalf("incorrect token storage or lifetime: %v", err)
	}

	mux.Handle("GET /test/verified", service.Authenticate(RequireVerifiedEmail(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))))
	cookie := responseCookie(t, registered)
	requestStatus(t, handler, "GET", "/test/verified", nil, cookie, 403)
	requestStatus(t, handler, "GET", "/api/auth/verify-email", nil, nil, 405)
	requestStatus(t, handler, "GET", "/test/verified", nil, cookie, 403)
	ok := requestStatus(t, handler, "POST", "/api/auth/verify-email", verifyBody(token), nil, 200)
	if strings.TrimSpace(ok.Body.String()) != `{"email_verified":true}` || len(ok.Result().Cookies()) != 0 {
		t.Fatal("verification returned the wrong shape or issued a cookie")
	}
	requestStatus(t, handler, "GET", "/test/verified", nil, cookie, 204)
	requestStatus(t, handler, "GET", "/api/auth/me", nil, nil, 401)
	me := requestStatus(t, handler, "GET", "/api/auth/me", nil, cookie, 200)
	if !responseUser(t, me).EmailVerified {
		t.Fatal("verified account did not propagate through the authenticated identity")
	}
	var sessionCount int
	var timestampsMatch bool
	err = pool.QueryRow(context.Background(), `
		SELECT (SELECT count(*) FROM sessions), email_verified_at = updated_at FROM users WHERE id = $1`, user.ID).
		Scan(&sessionCount, &timestampsMatch)
	if err != nil || sessionCount != 1 || !timestampsMatch {
		t.Fatalf("verification changed session count or left timestamps inconsistent: %v", err)
	}
	responseCode(t, authRequest(handler, "POST", "/api/auth/verify-email", verifyBody(token), nil), 400, "invalid_verification_token")
	responseCode(t, authRequest(handler, "POST", "/api/auth/resend-verification", nil, cookie), 409, "email_already_verified")
	if len(mail.bodies) != 1 {
		t.Fatal("already-verified user received an email")
	}
}

func TestVerificationRejectsInvalidExpiredChangedEmailAndSuspendedAccount(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	_, mux := verificationHandler(t, pool, mail)
	handler := ProtectCrossOrigin(mux)
	for _, token := range []string{"short", strings.Repeat("!", 43), strings.Repeat("A", 43)} {
		responseCode(t, authRequest(handler, "POST", "/api/auth/verify-email", verifyBody(token), nil), 400, "invalid_verification_token")
	}
	requestStatus(t, handler, "POST", "/api/auth/resend-verification", nil, nil, 401)
	const email = "invalid-tests@example.test"
	cookie := responseCookie(t, requestStatus(t, handler, "POST", "/api/auth/register", registrationBody(email, "buyer"), nil, 201))
	token := mail.token(t, 0)
	req := httptest.NewRequest("POST", "/api/auth/verify-email", strings.NewReader(`{"token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	responseCode(t, w, 403, "cross_origin_denied")

	execSQL(t, pool, "UPDATE users SET status = 'suspended' WHERE email = $1", email)
	responseCode(t, authRequest(handler, "POST", "/api/auth/verify-email", verifyBody(token), nil), 400, "invalid_verification_token")
	requestStatus(t, handler, "POST", "/api/auth/resend-verification", nil, cookie, 401)
	execSQL(t, pool, "UPDATE users SET status = 'active', email = 'changed@example.test' WHERE email = $1", email)
	responseCode(t, authRequest(handler, "POST", "/api/auth/verify-email", verifyBody(token), nil), 400, "invalid_verification_token")
	execSQL(t, pool, "UPDATE users SET email = $1 WHERE email = 'changed@example.test'", email)
	execSQL(t, pool, `
		UPDATE email_verification_tokens SET created_at = now() - interval '24 hours', expires_at = now()
		WHERE email = $1`, email)
	responseCode(t, authRequest(handler, "POST", "/api/auth/verify-email", verifyBody(token), nil), 400, "invalid_verification_token")
	if responseUser(t, requestStatus(t, handler, "GET", "/api/auth/me", nil, cookie, 200)).EmailVerified {
		t.Fatal("an invalid token verified the account")
	}
}

func TestVerificationEmailDeliveryFailureAndRegistrationRollback(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{fail: true}
	_, mux := verificationHandler(t, pool, mail)
	const email = "delivery-test@example.test"
	w := requestStatus(t, mux, "POST", "/api/auth/register", registrationBody(email, "buyer"), nil, 201)
	cookie := responseCookie(t, w)
	if !strings.Contains(w.Body.String(), `"verification_email_delivery":"failed"`) || strings.Contains(w.Body.String(), "synthetic") {
		t.Fatal("SMTP failure must have a safe additive status")
	}
	requestStatus(t, mux, "GET", "/api/auth/me", nil, cookie, 200)
	ageVerificationToken(t, pool, email)
	failed := authRequest(mux, "POST", "/api/auth/resend-verification", nil, cookie)
	responseCode(t, failed, 503, "verification_delivery_failed")
	if failed.Header().Get("Retry-After") != "60" || mail.token(t, 0) == mail.token(t, 1) {
		t.Fatal("failed resend must supply cooldown and still replace the token")
	}
	responseCode(t, authRequest(mux, "POST", "/api/auth/verify-email", verifyBody(mail.token(t, 0)), nil), 400, "invalid_verification_token")

	execSQL(t, pool, `
		CREATE FUNCTION reject_verification_commit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'synthetic verification commit error'; END $$;
		CREATE CONSTRAINT TRIGGER reject_verification_commit AFTER INSERT ON email_verification_tokens
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_verification_commit()`)
	failedRegistration := requestStatus(t, mux, "POST", "/api/auth/register", registrationBody("rollback@example.test", "buyer"), nil, 500)
	if len(failedRegistration.Result().Cookies()) != 0 || len(mail.bodies) != 2 {
		t.Fatal("registration commit failure must send neither cookie nor email")
	}
	var accounts int
	err := pool.QueryRow(context.Background(), "SELECT count(*) FROM users").Scan(&accounts)
	if err != nil || accounts != 1 {
		t.Fatalf("registration did not roll back: %v", err)
	}
}

func TestResendCooldownAndHourlyLimit(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	_, mux := verificationHandler(t, pool, mail)
	const email = "resend@example.test"
	cookie := responseCookie(t, requestStatus(t, mux, "POST", "/api/auth/register", registrationBody(email, "buyer"), nil, 201))
	responseCode(t, authRequest(mux, "POST", "/api/auth/resend-verification", map[string]string{"email": "other@example.test"}, cookie), 400, "invalid_request")
	w := authRequest(mux, "POST", "/api/auth/resend-verification", nil, cookie)
	responseCode(t, w, 429, "rate_limited")
	seconds, err := strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || seconds <= 0 || seconds > 60 {
		t.Fatalf("expected remaining issuance cooldown, got %d: %v", seconds, err)
	}

	for range 5 {
		ageVerificationToken(t, pool, email)
		requestStatus(t, mux, "POST", "/api/auth/resend-verification", nil, cookie, 200)
	}
	ageVerificationToken(t, pool, email)
	w = authRequest(mux, "POST", "/api/auth/resend-verification", nil, cookie)
	responseCode(t, w, 429, "rate_limited")
	seconds, err = strconv.Atoi(w.Header().Get("Retry-After"))
	if err != nil || seconds <= 60 || seconds > 3600 || len(mail.bodies) != 6 {
		t.Fatalf("expected hourly resend cooldown, got %d: %v", seconds, err)
	}
	old, latest := mail.token(t, 0), mail.token(t, 5)
	if old == latest {
		t.Fatal("resend must generate an independent token")
	}
	responseCode(t, authRequest(mux, "POST", "/api/auth/verify-email", verifyBody(old), nil), 400, "invalid_verification_token")
	requestStatus(t, mux, "POST", "/api/auth/verify-email", verifyBody(latest), nil, 200)
}

func TestConcurrentVerificationAndResend(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	_, mux := verificationHandler(t, pool, mail)
	const email = "concurrent@example.test"
	cookie := responseCookie(t, requestStatus(t, mux, "POST", "/api/auth/register", registrationBody(email, "buyer"), nil, 201))
	ageVerificationToken(t, pool, email)
	token := mail.token(t, 0)
	start := make(chan struct{})
	verified := make(chan *httptest.ResponseRecorder, 2)
	resent := make(chan *httptest.ResponseRecorder, 1)
	for range 2 {
		go func() {
			<-start
			verified <- authRequest(mux, "POST", "/api/auth/verify-email", verifyBody(token), nil)
		}()
	}
	go func() {
		<-start
		resent <- authRequest(mux, "POST", "/api/auth/resend-verification", nil, cookie)
	}()
	close(start)

	resend := <-resent
	first, second := <-verified, <-verified
	successes := 0
	for _, response := range []*httptest.ResponseRecorder{first, second} {
		if response.Code == 200 {
			successes++
		} else {
			responseCode(t, response, 400, "invalid_verification_token")
		}
	}
	switch resend.Code {
	case 409:
		if successes != 1 || len(mail.bodies) != 1 {
			t.Fatal("verification winner must consume the token exactly once and prevent resend")
		}
	case 200:
		if successes != 0 || len(mail.bodies) != 2 {
			t.Fatal("resend winner must replace the old token before verification")
		}
		requestStatus(t, mux, "POST", "/api/auth/verify-email", verifyBody(mail.token(t, 1)), nil, 200)
	default:
		t.Fatalf("unexpected resend result %d", resend.Code)
	}
}

func TestConcurrentVerificationConsumesExactlyOnce(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	_, mux := verificationHandler(t, pool, mail)
	requestStatus(t, mux, "POST", "/api/auth/register", registrationBody("single-use@example.test", "buyer"), nil, 201)
	token := mail.token(t, 0)

	start := make(chan struct{})
	results := make(chan int, 2)
	for range 2 {
		go func() {
			<-start
			results <- authRequest(mux, "POST", "/api/auth/verify-email", verifyBody(token), nil).Code
		}()
	}
	close(start)
	first, second := <-results, <-results
	if min(first, second) != 200 || max(first, second) != 400 {
		t.Fatalf("expected exactly one successful consumption, got %d and %d", first, second)
	}
}

func TestVerificationCleanupRemovesOnlyExpiredTokens(t *testing.T) {
	pool := isolatedDatabase(t)
	mail := &capturedVerificationMail{}
	service, mux := verificationHandler(t, pool, mail)
	const expiredEmail = "expired@example.test"
	requestStatus(t, mux, "POST", "/api/auth/register", registrationBody(expiredEmail, "buyer"), nil, 201)
	requestStatus(t, mux, "POST", "/api/auth/register", registrationBody("valid@example.test", "buyer"), nil, 201)
	execSQL(t, pool, `UPDATE email_verification_tokens
		SET created_at = now() - interval '24 hours', expires_at = now() WHERE email = $1`, expiredEmail)
	if err := service.cleanupExpiredVerificationTokens(context.Background()); err != nil {
		t.Fatal(err)
	}
	var count int
	err := pool.QueryRow(context.Background(), "SELECT count(*) FROM email_verification_tokens").Scan(&count)
	if err != nil || count != 1 {
		t.Fatalf("cleanup left %d tokens: %v", count, err)
	}
	requestStatus(t, mux, "POST", "/api/auth/verify-email", verifyBody(mail.token(t, 1)), nil, 200)
}
