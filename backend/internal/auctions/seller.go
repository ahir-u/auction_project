package auctions

import (
	"net/http"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/ahir-u/auction_project/backend/internal/httpapi"
	"github.com/ahir-u/auction_project/backend/internal/marketplace"
	"github.com/jackc/pgx/v5"
)

type sellerAuction struct {
	ID               int64      `json:"id,string"`
	ListingID        int64      `json:"listing_id,string"`
	ListingTitle     string     `json:"listing_title"`
	Format           string     `json:"format"`
	Status           string     `json:"status"`
	EffectiveStatus  string     `json:"effective_status"`
	Currency         string     `json:"currency_code"`
	StartingPrice    int64      `json:"starting_price_cents"`
	MinimumIncrement *int64     `json:"minimum_increment_cents"`
	Duration         int        `json:"duration_seconds"`
	StartsAt         *time.Time `json:"starts_at"`
	EndsAt           *time.Time `json:"ends_at"`
	ClosedAt         *time.Time `json:"closed_at"`
	CancelReason     *string    `json:"cancellation_reason"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
	CanPublish       bool       `json:"can_publish"`
	CanCancel        bool       `json:"can_cancel"`
}

const sellerAuctionQuery = `
	SELECT a.id, a.listing_id, COALESCE(a.listing_snapshot->>'title', l.title), a.format, a.status,
		CASE WHEN a.status = 'active' AND a.ends_at <= statement_timestamp() THEN 'expired' ELSE a.status END,
		a.currency_code,
		a.starting_price_cents, a.minimum_increment_cents, a.duration_seconds, a.starts_at, a.ends_at, a.closed_at,
		a.cancellation_reason, a.created_at, a.updated_at,
		a.status = 'draft' AND a.format = 'english' AND l.sale_state = 'available'
			AND NOT EXISTS (SELECT 1 FROM auctions active WHERE active.listing_id = l.id AND active.status = 'active'),
		a.status = 'draft' OR (a.status = 'active' AND a.ends_at > statement_timestamp()
			AND NOT EXISTS (SELECT 1 FROM bids WHERE auction_id = a.id))
	FROM auctions a JOIN listings l ON l.id = a.listing_id`

func scanSellerAuction(row pgx.Row) (sellerAuction, error) {
	var a sellerAuction
	err := row.Scan(&a.ID, &a.ListingID, &a.ListingTitle, &a.Format, &a.Status, &a.EffectiveStatus, &a.Currency, &a.StartingPrice,
		&a.MinimumIncrement, &a.Duration, &a.StartsAt, &a.EndsAt, &a.ClosedAt, &a.CancelReason, &a.CreatedAt,
		&a.UpdatedAt, &a.CanPublish, &a.CanCancel)
	return a, err
}

func (s *Service) listSellerAuctions(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	rows, err := s.db.Query(r.Context(), sellerAuctionQuery+" WHERE "+marketplace.SellerListingScope+" ORDER BY a.created_at DESC, a.id DESC",
		user.Seller.StorefrontID, user.Seller.Role == auth.Owner, user.ID)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	items, err := pgx.AppendRows(make([]sellerAuction, 0), rows, func(row pgx.CollectableRow) (sellerAuction, error) {
		return scanSellerAuction(row)
	})
	writeAuctionResponse(w, r, items, err)
}

func (s *Service) getSellerAuction(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	item, err := scanSellerAuction(s.db.QueryRow(r.Context(), sellerAuctionQuery+" WHERE "+marketplace.SellerListingScope+" AND a.id = $4",
		user.Seller.StorefrontID, user.Seller.Role == auth.Owner, user.ID, id))
	writeAuctionResponse(w, r, item, err)
}

func (s *Service) createAuction(w http.ResponseWriter, r *http.Request) {
	listingID, input, err := readDraft(w, r)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	created, err := s.createDraft(r.Context(), user, listingID, input)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/seller/auctions/"+httpapi.IDString(created.ID))
	httpapi.WriteJSON(w, http.StatusCreated, created)
}

func (s *Service) patchAuction(w http.ResponseWriter, r *http.Request) {
	var patch termsPatch
	if err := httpapi.ReadJSON(w, r, &patch); err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	s.changeAuction(w, r, patch.update)
}

func (s *Service) action(change auctionChange) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength != 0 {
			httpapi.WriteFailure(w, r, httpapi.Invalid("This action does not take a request body."))
			return
		}
		s.changeAuction(w, r, change)
	}
}

func (s *Service) changeAuction(w http.ResponseWriter, r *http.Request, change auctionChange) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	item, err := s.updateAuction(r.Context(), user, id, change)
	writeAuctionResponse(w, r, item, err)
}

func writeAuctionResponse(w http.ResponseWriter, r *http.Request, item any, err error) {
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, item)
}
