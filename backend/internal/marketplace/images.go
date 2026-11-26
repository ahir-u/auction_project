package marketplace

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"time"

	"github.com/ahir-u/auction_project/backend/internal/auth"
	"github.com/jackc/pgx/v5"
)

type ListingImage struct {
	ID           int64  `json:"id,string"`
	URL          string `json:"url"`
	DisplayOrder int    `json:"display_order"`
}

func (i *ListingImage) setURL() { i.URL = "/api/images/" + idString(i.ID) }

func selectImages(ctx context.Context, tx pgx.Tx, listingID int64) ([]ListingImage, error) {
	rows, err := tx.Query(ctx, "SELECT id, display_order FROM listing_images WHERE listing_id = $1 ORDER BY display_order", listingID)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows(make([]ListingImage, 0), rows, func(row pgx.CollectableRow) (ListingImage, error) {
		var photo ListingImage
		err := row.Scan(&photo.ID, &photo.DisplayOrder)
		photo.setURL()
		return photo, err
	})
}

func (s *Service) getImage(w http.ResponseWriter, r *http.Request) {
	imageID, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	var key string
	err = s.db.QueryRow(ctx, `
		SELECT i.storage_key FROM listing_images i JOIN listings l ON l.id = i.listing_id
		WHERE `+SellerListingScope+` AND i.id = $4`,
		user.Seller.StorefrontID, user.Seller.Role == auth.Owner, user.ID, imageID).Scan(&key)
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	object, err := s.files.Open(ctx, key)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
			err = notFound
		}
		writeFailure(w, r, err)
		return
	}
	defer object.Body.Close()
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Content-Type", object.ContentType)
	w.Header().Set("Content-Length", idString(object.Size))
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, err := io.Copy(w, object.Body); err != nil {
		log.Print("marketplace: image response write failed")
	}
}

func (s *Service) deleteImage(w http.ResponseWriter, r *http.Request) {
	listingID, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	imageID, err := pathID(r, "imageId")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	var key string
	var retain bool
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockListing(ctx, tx, user, listingID, false); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, "DELETE FROM listing_images WHERE listing_id = $1 AND id = $2 RETURNING storage_key", listingID, imageID).Scan(&key)
		if err != nil {
			return err
		}
		// A published snapshot owns its keys independently of the current image rows.
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM auctions WHERE listing_id = $1 AND listing_snapshot IS NOT NULL)", listingID).Scan(&retain)
		if err != nil {
			return err
		}
		return compactImages(ctx, tx, listingID)
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	if !retain {
		s.cleanupFile(key)
	}
	w.WriteHeader(http.StatusNoContent)
}

func compactImages(ctx context.Context, tx pgx.Tx, listingID int64) error {
	_, err := tx.Exec(ctx, `
		UPDATE listing_images AS image
		SET display_order = ranked.position
		FROM (
			SELECT id, row_number() OVER (ORDER BY display_order) - 1 AS position
			FROM listing_images WHERE listing_id = $1
		) AS ranked
		WHERE image.id = ranked.id AND image.display_order <> ranked.position`, listingID)
	return err
}

func (s *Service) reorderImages(w http.ResponseWriter, r *http.Request) {
	listingID, err := pathID(r, "id")
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	var input struct {
		ImageIDs []string `json:"image_ids"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeFailure(w, r, err)
		return
	}
	orderError := invalid("Supply every current listing image ID exactly once.")
	if input.ImageIDs == nil {
		writeFailure(w, r, orderError)
		return
	}
	ctx := r.Context()
	user, _ := auth.UserFromContext(ctx)
	var ordered []ListingImage
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := lockListing(ctx, tx, user, listingID, false); err != nil {
			return err
		}
		current, err := selectImages(ctx, tx, listingID)
		if err != nil {
			return err
		}
		if len(current) != len(input.ImageIDs) {
			return orderError
		}
		unused := make(map[string]int64, len(current))
		for _, photo := range current {
			unused[idString(photo.ID)] = photo.ID
		}
		ids := make([]int64, 0, len(current))
		for _, id := range input.ImageIDs {
			imageID, found := unused[id]
			if !found {
				return orderError
			}
			ids = append(ids, imageID)
			delete(unused, id)
		}
		_, err = tx.Exec(ctx, `
			UPDATE listing_images AS image SET display_order = incoming.position - 1
			FROM unnest($2::bigint[]) WITH ORDINALITY AS incoming(id, position)
			WHERE image.listing_id = $1 AND image.id = incoming.id`, listingID, ids)
		if err != nil {
			return err
		}
		ordered, err = selectImages(ctx, tx, listingID)
		return err
	})
	if err != nil {
		writeFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ordered)
}

func (s *Service) cleanupFile(key string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.files.Delete(ctx, key); err != nil {
		log.Printf("marketplace: image file cleanup failed (%T)", err)
	}
}
