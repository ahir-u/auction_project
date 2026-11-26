package auth

import (
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"
)

type verificationDelivery struct {
	EmailDelivery string `json:"verification_email_delivery"`
	RetrySeconds  int    `json:"verification_retry_after_seconds"`
}

func (s *Service) handleVerifyEmail(w http.ResponseWriter, r *http.Request) {
	if !s.allowAttempt(w, "verify:source:"+requestSource(r.RemoteAddr), verifySourceLimit) {
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if !decodeAuthBody(w, r, &input) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send a JSON object with the verification token.")
		return
	}
	digest := tokenDigest(input.Token)
	if digest == nil {
		writeInvalidVerificationToken(w)
		return
	}
	if err := s.verifyEmail(r.Context(), digest); err != nil {
		if errors.Is(err, errInvalidVerificationToken) {
			writeInvalidVerificationToken(w)
		} else {
			writeAuthFailure(w, "verify email", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, struct {
		EmailVerified bool `json:"email_verified"`
	}{EmailVerified: true})
}

func (s *Service) handleResendVerification(w http.ResponseWriter, r *http.Request) {
	if r.ContentLength != 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "Resend does not take a request body.")
		return
	}
	user, _ := UserFromContext(r.Context())
	email, token, err := s.resendVerification(r.Context(), user.ID)
	var wait resendWait
	switch {
	case errors.As(err, &wait):
		seconds := int(math.Ceil(time.Duration(wait).Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, "rate_limited", "Please wait before requesting another verification email.")
	case errors.Is(err, errEmailAlreadyVerified):
		writeError(w, http.StatusConflict, "email_already_verified", "Your email is already verified.")
	case err != nil:
		writeAuthFailure(w, "resend verification", err)
	default:
		delivery := s.sendVerification(r.Context(), email, token)
		if delivery.EmailDelivery == "sent" {
			writeJSON(w, http.StatusOK, delivery)
			return
		}

		w.Header().Set("Retry-After", strconv.Itoa(delivery.RetrySeconds))
		writeError(w, http.StatusServiceUnavailable, "verification_delivery_failed", "We couldn’t send the verification email. Try again after the cooldown.")
	}
}

func writeInvalidVerificationToken(w http.ResponseWriter) {
	writeError(w, http.StatusBadRequest, "invalid_verification_token", "This verification link is invalid or has expired. Request a new one from your account.")
}
