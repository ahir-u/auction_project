package marketplace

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
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/storage"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct {
	db      *pgxpool.Pool
	files   storage.Store
	uploads chan struct{}
}

func New(db *pgxpool.Pool, files storage.Store) *Service {
	return &Service{db: db, files: files, uploads: make(chan struct{}, 2)}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux, sessions *auth.Service) {
	public := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, withDeadline(handler))
	}
	seller := func(pattern string, handler http.HandlerFunc) {
		activeSeller := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			user, _ := auth.UserFromContext(r.Context())
			if user.Seller == nil || !user.CanAccessStorefront(user.Seller.StorefrontID, auth.Owner, auth.Employee) {
				writeFailure(w, r, permissionDenied)
				return
			}
			handler(w, r)
		})
		mux.Handle(pattern, withDeadline(sessions.Authenticate(auth.RequireAccountType(auth.Seller, activeSeller))))
	}
	public("GET /api/categories", s.getCategories)
	public("GET /api/storefronts/{id}", s.getStorefront)
	seller("PATCH /api/storefronts/{id}", s.patchStorefront)
	seller("GET /api/seller/listings", s.getSellerListings)
	seller("POST /api/listings", s.createListing)
	seller("GET /api/listings/{id}", s.getListing)
	seller("PATCH /api/listings/{id}", s.patchListing)
	seller("DELETE /api/listings/{id}", s.deleteListing)
	seller("POST /api/listings/{id}/images", s.uploadImage)
	seller("GET /api/images/{id}", s.getImage)
	seller("DELETE /api/listings/{id}/images/{imageId}", s.deleteImage)
	seller("PUT /api/listings/{id}/images/order", s.reorderImages)
}

func withDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 9*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type problem struct {
	status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p *problem) Error() string { return p.Message }

var (
	permissionDenied = &problem{403, "permission_denied", "You do not have permission to do that."}
	notFound         = &problem{404, "not_found", "The requested resource was not found."}
	listingLocked    = &problem{409, "listing_locked", "Listings with an active auction or a reserved or sold lot cannot be changed."}
	listingInUse     = &problem{409, "listing_in_use", "The listing has auction history or another protected dependency."}
	invalidCategory  = &problem{400, "invalid_category", "Choose an existing category."}
	bodyTooLarge     = &problem{413, "body_too_large", "The request body is too large."}
)

func invalid(message string) *problem { return &problem{400, "invalid_request", message} }

func writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	var failure *problem
	if !errors.As(err, &failure) {
		if errors.Is(err, pgx.ErrNoRows) {
			failure = notFound
		} else {
			log.Printf("marketplace: %s failed (%T)", r.Pattern, err)
			failure = &problem{500, "internal_error", "Something went wrong. Try again shortly."}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, failure.status, struct {
		Error *problem `json:"error"`
	}{failure})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Print("marketplace: response write failed")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) error {
	const maxJSONBody = 64 * 1024
	badJSON := invalid("Send a single JSON object with supported fields and values.")
	format, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || format != "application/json" {
		return badJSON
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSONBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return bodyTooLarge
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

type field[T any] struct {
	present bool
	value   *T
}

func (f *field[T]) UnmarshalJSON(data []byte) error {
	f.present = true
	return json.Unmarshal(data, &f.value)
}

func textValue(input *string, min, max int, message string) (string, error) {
	if input != nil {
		value := strings.TrimSpace(*input)
		length := utf8.RuneCountInString(value)
		if length >= min && length <= max && !strings.ContainsRune(value, 0) {
			return value, nil
		}
	}
	return "", invalid(message)
}

func optionalText(input *string, max int, message string) (*string, error) {
	if input == nil {
		return nil, nil
	}
	value, err := textValue(input, 0, max, message)
	if value == "" || err != nil {
		return nil, err
	}
	return &value, nil
}

func idString(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(value string) (int64, bool) {
	id, err := strconv.ParseInt(value, 10, 64)
	return id, err == nil && id > 0 && idString(id) == value
}

func pathID(r *http.Request, field string) (int64, error) {
	if id, ok := parseID(r.PathValue(field)); ok {
		return id, nil
	}
	return 0, notFound
}

func isForeignKeyError(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" &&
		(constraint == "" || pgErr.ConstraintName == constraint)
}
