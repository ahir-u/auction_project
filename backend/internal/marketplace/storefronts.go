package marketplace

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

type Storefront struct {
	ID           int64   `json:"id,string"`
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	City         *string `json:"city"`
	Address      *string `json:"address"`
	InstagramURL *string `json:"instagram_url"`
}

type storefrontPatch struct {
	Name         field[string] `json:"name"`
	Description  field[string] `json:"description"`
	City         field[string] `json:"city"`
	Address      field[string] `json:"address"`
	InstagramURL field[string] `json:"instagram_url"`
}

func (p storefrontPatch) apply(profile *Storefront) error {
	if !p.Name.present && !p.Description.present && !p.City.present && !p.Address.present && !p.InstagramURL.present {
		return invalid("Supply at least one storefront field.")
	}
	if p.Name.present {
		name, err := textValue(p.Name.value, 2, 120, "Storefront name must have 2 to 120 characters.")
		if err != nil {
			return err
		}
		profile.Name = name
	}
	for _, option := range []struct {
		input  field[string]
		target **string
		limit  int
		error  string
	}{
		{p.Description, &profile.Description, 5000, "Storefront description must have at most 5000 characters."},
		{p.City, &profile.City, 120, "City must have at most 120 characters."},
		{p.Address, &profile.Address, 300, "Address must have at most 300 characters."},
		{p.InstagramURL, &profile.InstagramURL, 500, "Instagram URL must have at most 500 characters."},
	} {
		if option.input.present {
			value, err := optionalText(option.input.value, option.limit, option.error)
			if err != nil {
				return err
			}
			*option.target = value
		}
	}
	if p.InstagramURL.present && profile.InstagramURL != nil {
		parsed, err := url.Parse(*profile.InstagramURL)
		if err != nil || parsed.Scheme != "https" || parsed.User != nil ||
			(!strings.EqualFold(parsed.Host, "instagram.com") && !strings.EqualFold(parsed.Host, "www.instagram.com")) {
			return invalid("Enter an HTTPS URL on instagram.com.")
		}
	}
	return nil
}

func scanStorefront(row pgx.Row, profile *Storefront) error {
	return row.Scan(&profile.ID, &profile.Name, &profile.Description, &profile.City, &profile.Address, &profile.InstagramURL)
}

const storefrontFields = "id, name, description, city, address, instagram_url"

func (s *Service) getStorefront(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	var profile Storefront
	err = scanStorefront(s.db.QueryRow(r.Context(),
		"SELECT "+storefrontFields+" FROM storefronts WHERE id = $1 AND status = 'active'", id), &profile)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func (s *Service) patchStorefront(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if !user.CanAccessStorefront(id, auth.Owner) {
		writeFailure(w, r, permissionDenied)
		return
	}
	var patch storefrontPatch
	if err := readJSON(w, r, &patch); err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	var profile Storefront
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockSeller(ctx, tx, user, true); err != nil {
			return err
		}
		if err := scanStorefront(tx.QueryRow(ctx, "SELECT "+storefrontFields+" FROM storefronts WHERE id = $1", id), &profile); err != nil {
			return err
		}
		if err := patch.apply(&profile); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE storefronts SET name = $2, description = $3, city = $4, address = $5, instagram_url = $6, updated_at = now()
			WHERE id = $1`, id, profile.Name, profile.Description, profile.City, profile.Address, profile.InstagramURL)
		return err
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, profile)
}

func lockSeller(ctx context.Context, tx pgx.Tx, user auth.User, ownerOnly bool) (auth.SellerRole, error) {
	query := `
		SELECT sp.role FROM seller_profiles AS sp
		JOIN users AS u ON u.id = sp.user_id
		JOIN storefronts AS sf ON sf.id = sp.storefront_id
		WHERE u.id = $1 AND sf.id = $2 AND u.status = 'active' AND u.account_type = 'seller'
			AND sp.membership_status = 'active' AND sf.status = 'active'
		FOR SHARE OF u, sp`
	if ownerOnly {
		query += " FOR UPDATE OF sf"
	} else {
		query += ", sf"
	}
	var role auth.SellerRole
	err := tx.QueryRow(ctx, query, user.ID, user.Seller.StorefrontID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && ownerOnly && role != auth.Owner) {
		return "", permissionDenied
	}
	return role, err
}
