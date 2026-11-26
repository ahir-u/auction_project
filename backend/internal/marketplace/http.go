package marketplace

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/storage"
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
		mux.Handle(pattern, httpapi.WithDeadline(handler))
	}
	seller := func(pattern string, handler http.HandlerFunc) {
		mux.Handle(pattern, SellerHandler(sessions, handler))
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

type problem = httpapi.Problem

var (
	permissionDenied = httpapi.PermissionDenied
	notFound         = httpapi.NotFound
	bodyTooLarge     = httpapi.BodyTooLarge
	listingLocked    = &problem{Status: 409, Code: "listing_locked", Message: "Listings with an active auction or a reserved or sold lot cannot be changed."}
	listingInUse     = &problem{Status: 409, Code: "listing_in_use", Message: "The listing has auction history or another protected dependency."}
	invalidCategory  = &problem{Status: 400, Code: "invalid_category", Message: "Choose an existing category."}
)

func invalid(message string) *problem { return httpapi.Invalid(message) }

func writeFailure(w http.ResponseWriter, r *http.Request, err error) {
	httpapi.WriteFailure(w, r, err)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	httpapi.WriteJSON(w, status, value)
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) error {
	return httpapi.ReadJSON(w, r, value)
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

func idString(id int64) string { return httpapi.IDString(id) }

func parseID(value string) (int64, bool) { return httpapi.ParseID(value) }

func pathID(r *http.Request, field string) (int64, error) { return httpapi.PathID(r, field) }

func isForeignKeyError(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503" &&
		(constraint == "" || pgErr.ConstraintName == constraint)
}

func SellerHandler(sessions *auth.Service, next http.Handler) http.Handler {
	activeSeller := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := auth.UserFromContext(r.Context())
		if user.Seller == nil || !user.CanAccessStorefront(user.Seller.StorefrontID, auth.Owner, auth.Employee) {
			writeFailure(w, r, permissionDenied)
			return
		}
		next.ServeHTTP(w, r)
	})
	return httpapi.WithDeadline(sessions.Authenticate(auth.RequireAccountType(auth.Seller, activeSeller)))
}
