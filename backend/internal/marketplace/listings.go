package marketplace

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

type Listing struct {
	ID                int64          `json:"id,string"`
	StorefrontID      int64          `json:"storefront_id,string"`
	CreatedBySellerID int64          `json:"created_by_seller_id,string"`
	CategoryID        int64          `json:"category_id,string"`
	Title             string         `json:"title"`
	Description       string         `json:"description"`
	ItemCondition     string         `json:"item_condition"`
	IsBundle          bool           `json:"is_bundle"`
	City              *string        `json:"city"`
	SaleState         string         `json:"sale_state"`
	CreatedAt         time.Time      `json:"created_at"`
	UpdatedAt         time.Time      `json:"updated_at"`
	CanEdit           bool           `json:"can_edit"`
	CanDelete         bool           `json:"can_delete"`
	Images            []ListingImage `json:"images"`
}

type listingPatch struct {
	CategoryID    field[string] `json:"category_id"`
	Title         field[string] `json:"title"`
	Description   field[string] `json:"description"`
	ItemCondition field[string] `json:"item_condition"`
	IsBundle      field[bool]   `json:"is_bundle"`
	City          field[string] `json:"city"`
}

func (p listingPatch) apply(listing *Listing, creating bool) error {
	if !creating && !p.CategoryID.present && !p.Title.present && !p.Description.present &&
		!p.ItemCondition.present && !p.IsBundle.present && !p.City.present {
		return invalid("Supply at least one listing field.")
	}
	if creating || p.CategoryID.present {
		if p.CategoryID.value == nil {
			return invalidCategory
		}
		var ok bool
		listing.CategoryID, ok = parseID(*p.CategoryID.value)
		if !ok {
			return invalidCategory
		}
	}
	if creating || p.Title.present {
		title, err := textValue(p.Title.value, 3, 200, "Title must have 3 to 200 characters.")
		if err != nil {
			return err
		}
		listing.Title = title
	}
	if creating || p.Description.present {
		description, err := textValue(p.Description.value, 1, 5000, "Description must have 1 to 5000 characters.")
		if err != nil {
			return err
		}
		listing.Description = description
	}
	if creating || p.ItemCondition.present {
		conditions := []string{"new", "like_new", "good", "fair", "poor"}
		if p.ItemCondition.value == nil || !slices.Contains(conditions, *p.ItemCondition.value) {
			return invalid("Choose a valid item condition.")
		}
		listing.ItemCondition = *p.ItemCondition.value
	}
	if p.IsBundle.present {
		if p.IsBundle.value == nil {
			return invalid("is_bundle must be true or false.")
		}
		listing.IsBundle = *p.IsBundle.value
	}
	if p.City.present {
		city, err := optionalText(p.City.value, 120, "City must have at most 120 characters.")
		if err != nil {
			return err
		}
		listing.City = city
	}
	return nil
}

const listingFields = `
	l.id, l.storefront_id, l.created_by_seller_id, l.category_id, l.title,
	l.description, l.item_condition, l.is_bundle, l.city, l.sale_state, l.created_at, l.updated_at`

const listingView = `SELECT ` + listingFields + `,
	l.sale_state = 'available' AND NOT EXISTS (
		SELECT 1 FROM auctions a WHERE a.listing_id = l.id AND a.status = 'active'),
	l.sale_state = 'available' AND NOT EXISTS (SELECT 1 FROM auctions a WHERE a.listing_id = l.id),
	COALESCE((SELECT jsonb_agg(jsonb_build_object('id', i.id::text, 'display_order', i.display_order) ORDER BY i.display_order)
		FROM listing_images i WHERE i.listing_id = l.id), '[]'::jsonb)
	FROM listings l`

const SellerListingScope = `l.storefront_id = $1 AND ($2 OR l.created_by_seller_id = $3)`

func listingTargets(l *Listing) []any {
	return []any{&l.ID, &l.StorefrontID, &l.CreatedBySellerID, &l.CategoryID, &l.Title, &l.Description,
		&l.ItemCondition, &l.IsBundle, &l.City, &l.SaleState, &l.CreatedAt, &l.UpdatedAt}
}

func scanListingView(row pgx.Row, l *Listing) error {
	if err := row.Scan(append(listingTargets(l), &l.CanEdit, &l.CanDelete, &l.Images)...); err != nil {
		return err
	}
	for i := range l.Images {
		l.Images[i].setURL()
	}
	return nil
}

func (s *Service) getSellerListings(w http.ResponseWriter, r *http.Request) {
	user, _ := auth.UserFromContext(r.Context())
	rows, err := s.db.Query(r.Context(), listingView+" WHERE "+SellerListingScope+" ORDER BY l.created_at DESC, l.id DESC",
		user.Seller.StorefrontID, user.Seller.Role == auth.Owner, user.ID)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	listings, err := pgx.AppendRows(make([]Listing, 0), rows, func(row pgx.CollectableRow) (Listing, error) {
		var listing Listing
		err := scanListingView(row, &listing)
		return listing, err
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listings)
}

func (s *Service) getListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	var listing Listing
	err = scanListingView(s.db.QueryRow(r.Context(), listingView+" WHERE "+SellerListingScope+" AND l.id = $4",
		user.Seller.StorefrontID, user.Seller.Role == auth.Owner, user.ID, id), &listing)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

func (s *Service) createListing(w http.ResponseWriter, r *http.Request) {
	var input listingPatch
	if err := readJSON(w, r, &input); err != nil {
		writeFailure(w, r, err)
		return
	}
	var listing Listing
	if err := input.apply(&listing, true); err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockSeller(ctx, tx, user, false); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `
			INSERT INTO listings AS l (storefront_id, created_by_seller_id, category_id, title, description, item_condition, is_bundle, city)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			RETURNING `+listingFields, user.Seller.StorefrontID, user.ID, listing.CategoryID, listing.Title,
			listing.Description, listing.ItemCondition, listing.IsBundle, listing.City).Scan(listingTargets(&listing)...)
		return categoryError(err)
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	listing.CanEdit, listing.CanDelete = true, true
	listing.Images = []ListingImage{}
	w.Header().Set("Location", "/api/listings/"+idString(listing.ID))
	writeJSON(w, http.StatusCreated, listing)
}

func (s *Service) patchListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	var patch listingPatch
	if err := readJSON(w, r, &patch); err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	var updated Listing
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		listing, err := lockListing(ctx, tx, user, id, false)
		if err != nil {
			return err
		}
		if err := patch.apply(&listing, false); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE listings SET category_id = $2, title = $3, description = $4, item_condition = $5,
				is_bundle = $6, city = $7, updated_at = now() WHERE id = $1`,
			id, listing.CategoryID, listing.Title, listing.Description, listing.ItemCondition, listing.IsBundle, listing.City)
		if err != nil {
			return categoryError(err)
		}
		return scanListingView(tx.QueryRow(ctx, listingView+" WHERE l.id = $1", id), &updated)
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Service) deleteListing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	var keys []string
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockListing(ctx, tx, user, id, true); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM favorites WHERE listing_id = $1", id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "DELETE FROM listing_images WHERE listing_id = $1 RETURNING storage_key", id)
		if err != nil {
			return err
		}
		keys, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM listings WHERE id = $1", id)
		return err
	})
	if err != nil {
		if isForeignKeyError(err, "") {
			err = listingInUse
		}
		writeFailure(w, r, err)
		return
	}
	for _, key := range keys {
		s.cleanupFile(key)
	}
	w.WriteHeader(http.StatusNoContent)
}

func LockSellerListing(ctx context.Context, tx pgx.Tx, user auth.User, id int64) (Listing, error) {
	var listing Listing
	role, err := lockSeller(ctx, tx, user, false)
	if err != nil {
		return listing, err
	}
	err = tx.QueryRow(ctx, "SELECT "+listingFields+" FROM listings l WHERE "+SellerListingScope+" AND l.id = $4 FOR UPDATE OF l",
		user.Seller.StorefrontID, role == auth.Owner, user.ID, id).Scan(listingTargets(&listing)...)
	return listing, err
}

func lockListing(ctx context.Context, tx pgx.Tx, user auth.User, id int64, deleting bool) (Listing, error) {
	listing, err := LockSellerListing(ctx, tx, user, id)
	if err != nil {
		return listing, err
	}
	if listing.SaleState != "available" {
		return listing, listingLocked
	}
	// Check auction state in a fresh statement after acquiring the listing lock used by publication.
	var hasAuction, hasActiveAuction bool
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM auctions WHERE listing_id = $1),
		EXISTS (SELECT 1 FROM auctions WHERE listing_id = $1 AND status = 'active')`, id).Scan(&hasAuction, &hasActiveAuction)
	switch {
	case err != nil:
		return listing, err
	case hasActiveAuction:
		return listing, listingLocked
	case deleting && hasAuction:
		return listing, listingInUse
	}
	return listing, nil
}

func categoryError(err error) error {
	if isForeignKeyError(err, "listings_category_id_fkey") {
		return invalidCategory
	}
	return err
}
