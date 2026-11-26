package auctions

import (
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"

	"github.com/ahir-u/auction_project/backend/internal/httpapi"
)

func (s *Service) getPublishedImage(w http.ResponseWriter, r *http.Request) {
	id, err := httpapi.PathID(r, "id")
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	position, ok := queryInt(r.PathValue("position"), 0, 1<<31-1)
	if !ok {
		httpapi.WriteFailure(w, r, httpapi.NotFound)
		return
	}
	ctx := r.Context()
	var key string
	err = s.db.QueryRow(ctx, "SELECT image->>'storage_key' "+publicAuctionSource+`
		CROSS JOIN LATERAL jsonb_array_elements(a.listing_snapshot->'images') AS image
		WHERE `+publicAuctionVisibility+" AND a.id = $1 AND image->>'display_order' = $2",
		id, httpapi.IDString(position)).Scan(&key)
	if err != nil {
		httpapi.WriteFailure(w, r, err)
		return
	}
	object, err := s.files.Open(ctx, key)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
			err = httpapi.NotFound
		}
		httpapi.WriteFailure(w, r, err)
		return
	}
	defer object.Body.Close()
	w.Header().Set("Content-Type", object.ContentType)
	w.Header().Set("Content-Length", httpapi.IDString(object.Size))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	if _, err := io.Copy(w, object.Body); err != nil {
		log.Print("auctions: image response write failed")
	}
}
