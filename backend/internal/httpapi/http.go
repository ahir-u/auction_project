package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func WithDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type Problem struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p *Problem) Error() string { return p.Message }

var (
	PermissionDenied = &Problem{403, "permission_denied", "You do not have permission to do that."}
	NotFound         = &Problem{404, "not_found", "The requested resource was not found."}
	BodyTooLarge     = &Problem{413, "body_too_large", "The request body is too large."}
)

func Invalid(message string) *Problem { return &Problem{400, "invalid_request", message} }

func WriteFailure(w http.ResponseWriter, r *http.Request, err error) {
	var failure *Problem
	if !errors.As(err, &failure) {
		if errors.Is(err, pgx.ErrNoRows) {
			failure = NotFound
		} else {
			log.Printf("api: %s failed (%T)", r.Pattern, err)
			failure = &Problem{500, "internal_error", "Something went wrong. Try again shortly."}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, failure.Status, struct {
		Error *Problem `json:"error"`
	}{failure})
}

func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("api: response write failed")
	}
}

func ReadJSON(w http.ResponseWriter, r *http.Request, value any) error {
	const maxJSONBody = 64 * 1024
	badJSON := Invalid("Send a single JSON object with supported fields and values.")
	format, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || format != "application/json" {
		return badJSON
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return BodyTooLarge
		}
		return badJSON
	}
	first := bytes.TrimSpace(body)
	if len(first) == 0 || first[0] != '{' || !utf8.Valid(body) {
		return badJSON
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil || decoder.Decode(new(any)) != io.EOF {
		return badJSON
	}
	return nil
}

func IDString(id int64) string { return strconv.FormatInt(id, 10) }

func ParseID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && IDString(id) == value
}

func PathID(r *http.Request, field string) (int64, error) {
	if id, ok := ParseID(r.PathValue(field)); ok {
		return id, nil
	}
	return 0, NotFound
}
