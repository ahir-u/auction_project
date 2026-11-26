package auth

import (
	"context"
	"errors"
	"log"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	resendCooldownSeconds = 60
	resendHourlyLimit     = 5
	verifySourceLimit     = 60
)

var (
	errInvalidVerificationToken = errors.New("invalid verification token")
	errEmailAlreadyVerified     = errors.New("email already verified")
)

type VerificationMailer interface {
	Send(ctx context.Context, recipient, subject, body string) error
}

type Config struct {
	InsecureCookies bool
	Mailer          VerificationMailer
	AppBaseURL      string
	AllowLocalHTTP  bool
}

type resendWait time.Duration

func (resendWait) Error() string {
	return "verification issuance cooldown"
}

func parseAppOrigin(value string, allowLocal bool) (*url.URL, error) {
	origin, err := url.Parse(value)
	invalid := errors.New("APP_BASE_URL must be an HTTPS origin or explicitly allowed loopback HTTP origin")
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.ForceQuery ||
		origin.RawQuery != "" || strings.Contains(value, "#") ||
		(origin.EscapedPath() != "" && origin.EscapedPath() != "/") || strings.HasSuffix(origin.Host, ":") {
		return nil, invalid
	}
	if port := origin.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return nil, invalid
		}
	}
	host := strings.ToLower(origin.Hostname())
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if origin.Scheme != "https" && !(origin.Scheme == "http" && allowLocal && local) {
		return nil, invalid
	}
	return origin, nil
}

func (s *Service) sendVerification(ctx context.Context, email, token string) verificationDelivery {
	result := verificationDelivery{
		EmailDelivery: "failed",
		RetrySeconds:  resendCooldownSeconds,
	}
	if s.mailer == nil {
		return result
	}

	link := *s.appOrigin
	link.Path = "/verify-email"
	link.RawPath = ""
	link.Fragment = "token=" + token
	body := "Open this link and confirm your email address. The link expires in 24 hours.\n\n" +
		link.String() + "\n\nIf you did not create an account, you can ignore this email.\n"
	if err := s.mailer.Send(ctx, email, "Verify your Midas Touch email", body); err != nil {
		log.Print("auth: verification email delivery failed")
		return result
	}
	result.EmailDelivery = "sent"
	return result
}

func (s *Service) verifyEmail(ctx context.Context, digest []byte) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var userID int64
		if err := tx.QueryRow(ctx, `SELECT user_id FROM email_verification_tokens WHERE token_hash = $1`, digest).
			Scan(&userID); err != nil {
			return err
		}

		// Resend locks the user before modifying tokens. Fetch the token again under that lock.
		email, verified, err := lockVerificationUser(ctx, tx, userID)
		if err != nil {
			return err
		}
		if verified {
			return errInvalidVerificationToken
		}

		consumed, err := tx.Exec(ctx, `
			DELETE FROM email_verification_tokens
			WHERE user_id = $1 AND token_hash = $2 AND email = $3 AND expires_at > clock_timestamp()`,
			userID, digest, email)
		if err != nil {
			return err
		}
		if consumed.RowsAffected() != 1 {
			return errInvalidVerificationToken
		}

		_, err = tx.Exec(ctx, `
			UPDATE users SET email_verified_at = statement_timestamp(), updated_at = statement_timestamp()
			WHERE id = $1`, userID)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return errInvalidVerificationToken
	}
	return err
}

func (s *Service) resendVerification(ctx context.Context, userID int64) (string, string, error) {
	token, digest, err := newToken()
	if err != nil {
		return "", "", err
	}

	var email string
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		currentEmail, verified, err := lockVerificationUser(ctx, tx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUnauthenticated
		}
		if err != nil {
			return err
		}
		if verified {
			return errEmailAlreadyVerified
		}
		email = currentEmail
		var seconds int
		err = tx.QueryRow(ctx, `
			SELECT greatest(0, ceil(extract(epoch FROM
				(created_at + make_interval(secs => $2) - clock_timestamp()))))::int
			FROM email_verification_tokens WHERE user_id = $1`, userID, float64(resendCooldownSeconds)).Scan(&seconds)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if seconds > 0 {
			return resendWait(time.Duration(seconds) * time.Second)
		}
		if wait := s.resends.retryAfter(userID, time.Now()); wait > 0 {
			return resendWait(wait)
		}
		return saveVerificationToken(ctx, tx, userID, email, digest[:])
	})
	return email, token, err
}

func lockVerificationUser(ctx context.Context, tx pgx.Tx, userID int64) (string, bool, error) {
	var email string
	var verified bool
	err := tx.QueryRow(ctx, `
		SELECT email, email_verified_at IS NOT NULL
		FROM users WHERE id = $1 AND status = 'active' FOR UPDATE`, userID).Scan(&email, &verified)
	return email, verified, err
}

func saveVerificationToken(ctx context.Context, tx pgx.Tx, userID int64, email string, digest []byte) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO email_verification_tokens (user_id, email, token_hash, created_at, expires_at)
		SELECT $1, $2, $3, issued, issued + interval '24 hours'
		FROM (SELECT clock_timestamp() AS issued) AS token_time
		ON CONFLICT (user_id) DO UPDATE
		SET email = excluded.email, token_hash = excluded.token_hash,
		    created_at = excluded.created_at, expires_at = excluded.expires_at`, userID, email, digest)
	return err
}

func (s *Service) cleanupExpiredVerificationTokens(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `
		DELETE FROM email_verification_tokens WHERE id IN (
			SELECT id FROM email_verification_tokens WHERE expires_at <= statement_timestamp()
			ORDER BY expires_at, id LIMIT 500 FOR UPDATE SKIP LOCKED
		)`)
	return err
}
