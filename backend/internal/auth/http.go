package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	cookieName  = "auction_session"
	maxAuthBody = 16 * 1024
	authTimeout = 5 * time.Second
)

type errorDetails struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func ProtectCrossOrigin(next http.Handler) http.Handler {
	guard := http.NewCrossOriginProtection()
	guard.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross_origin_denied", "Cross-origin requests are not allowed.")
	}))
	return guard.Handler(next)
}

func (s *Service) RegisterRoutes(router *http.ServeMux) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.Handle("GET /api/auth/me", s.Authenticate(http.HandlerFunc(handleMe)))
	mux.HandleFunc("POST /api/auth/verify-email", s.handleVerifyEmail)
	mux.Handle("POST /api/auth/resend-verification", s.Authenticate(http.HandlerFunc(s.handleResendVerification)))
	router.Handle("/api/auth/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), authTimeout)
		defer cancel()
		mux.ServeHTTP(w, r.WithContext(ctx))
	}))
}

func (s *Service) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !s.allowAttempt(w, "register:source:"+requestSource(r.RemoteAddr), registerSourceLimit) {
		return
	}
	var input registration
	if !decodeAuthBody(w, r, &input) || !input.validate() {
		writeError(w, http.StatusBadRequest, "invalid_request", "Check your account details and use a password of 15 to 256 characters.")
		return
	}
	if !s.allowAttempt(w, "register:email:"+input.Email, registerEmailLimit) {
		return
	}

	account, err := s.register(r.Context(), input, sessionDigest(r))
	if err != nil {
		if writeRegistrationConflict(w, err) {
			return
		}
		writeAuthFailure(w, "register", err)
		return
	}
	delivery := s.sendVerification(r.Context(), account.user.Email, account.token)
	s.setCookie(w, account.session)
	writeJSON(w, http.StatusCreated, struct {
		User
		verificationDelivery
	}{User: account.user, verificationDelivery: delivery})
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.allowAttempt(w, "login:source:"+requestSource(r.RemoteAddr), loginSourceLimit) {
		return
	}
	var input credentials
	if !decodeAuthBody(w, r, &input) || !input.validate(1) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Enter a valid email address and password.")
		return
	}
	if !s.allowAttempt(w, "login:email:"+input.Email, loginEmailLimit) {
		return
	}

	user, session, err := s.login(r.Context(), input, sessionDigest(r))
	if err != nil {
		writeAuthFailure(w, "login", err)
		return
	}
	s.setCookie(w, session)
	writeJSON(w, http.StatusOK, user)
}

func (s *Service) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.logout(r.Context(), sessionDigest(r)); err != nil {
		writeAuthFailure(w, "logout", err)
		return
	}

	cookie := s.cookie()
	cookie.MaxAge = -1
	cookie.Expires = time.Unix(0, 0).UTC()
	http.SetCookie(w, &cookie)
	w.WriteHeader(http.StatusNoContent)
}

func handleMe(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, user)
}

func (s *Service) cookie() http.Cookie {
	return http.Cookie{
		Name: cookieName, Path: "/", HttpOnly: true,
		Secure: !s.insecureCookies, SameSite: http.SameSiteLaxMode,
	}
}

func (s *Service) setCookie(w http.ResponseWriter, session session) {
	cookie := s.cookie()
	cookie.Value = session.token
	cookie.Expires = session.expires.UTC()
	http.SetCookie(w, &cookie)
}

func sessionDigest(r *http.Request) []byte {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil
	}
	return tokenDigest(cookie.Value)
}

func decodeAuthBody(w http.ResponseWriter, r *http.Request, value any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAuthBody))
	if err != nil || !utf8.Valid(body) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value) == nil && decoder.Decode(new(any)) == io.EOF
}

func (s *Service) allowAttempt(w http.ResponseWriter, key string, limit int) bool {
	if s.attempts.allow(key, limit, time.Now()) {
		return true
	}
	writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many attempts. Wait a few minutes and try again.")
	return false
}

func writeRegistrationConflict(w http.ResponseWriter, err error) bool {
	var postgresError *pgconn.PgError
	if !errors.As(err, &postgresError) || postgresError.Code != "23505" {
		return false
	}
	switch postgresError.ConstraintName {
	case "users_email_case_insensitive_uq":
		writeError(w, http.StatusConflict, "email_in_use", "An account already uses that email address.")
	case "buyer_profiles_nickname_case_insensitive_uq":
		writeError(w, http.StatusConflict, "nickname_in_use", "That nickname is already in use.")
	default:
		return false
	}
	return true
}

func writeAuthFailure(w http.ResponseWriter, operation string, err error) {
	switch {
	case errors.Is(err, errUnauthenticated):
		writeError(w, http.StatusUnauthorized, "authentication_required", "Log in to continue.")
	case errors.Is(err, errInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Invalid email or password.")
	case errors.Is(err, errHashBusy):
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Authentication is busy. Try again shortly.")
	case dependencyUnavailable(err):
		log.Printf("auth: %s dependency unavailable", operation)
		writeError(w, http.StatusServiceUnavailable, "auth_unavailable", "Authentication is temporarily unavailable. Try again shortly.")
	default:
		log.Printf("auth: %s failed", operation)
		writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong. Try again shortly.")
	}
}

func dependencyUnavailable(err error) bool {
	var postgresError *pgconn.PgError
	var connectError *pgconn.ConnectError
	var networkError net.Error
	switch {
	case errors.As(err, &postgresError):
		return strings.HasPrefix(postgresError.Code, "08") || postgresError.Code == "53300" ||
			postgresError.Code == "57P01" || postgresError.Code == "57P02" || postgresError.Code == "57P03"
	default:
		return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
			errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
			errors.As(err, &connectError) || errors.As(err, &networkError)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, struct {
		Error errorDetails `json:"error"`
	}{Error: errorDetails{Code: code, Message: message}})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Print("auth: response write failed")
	}
}
