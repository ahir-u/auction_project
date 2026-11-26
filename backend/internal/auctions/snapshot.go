package auctions

import (
	"context"

	"github.com/jackc/pgx/v5"
)

type snapshotItem struct {
	Version      int     `json:"version"`
	Title        string  `json:"title"`
	Description  string  `json:"description"`
	Condition    string  `json:"item_condition"`
	CategoryID   int64   `json:"category_id"`
	CategoryName string  `json:"category_name"`
	IsBundle     bool    `json:"is_bundle"`
	City         *string `json:"city"`
}

type snapshotImage struct {
	StorageKey   string `json:"storage_key"`
	DisplayOrder int    `json:"display_order"`
}

type listingSnapshot struct {
	snapshotItem
	Images []snapshotImage `json:"images"`
}

func captureSnapshot(ctx context.Context, tx pgx.Tx, listingID int64) (listingSnapshot, error) {
	snapshot := listingSnapshot{snapshotItem: snapshotItem{Version: 1}}
	err := tx.QueryRow(ctx, `
		SELECT l.title, l.description, l.item_condition, c.id, c.name, l.is_bundle, l.city,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object('storage_key', i.storage_key, 'display_order', i.display_order)
					ORDER BY i.display_order)
				FROM listing_images i WHERE i.listing_id = l.id
			), '[]'::jsonb)
		FROM listings l JOIN categories c ON c.id = l.category_id
		WHERE l.id = $1`, listingID).Scan(&snapshot.Title, &snapshot.Description, &snapshot.Condition,
		&snapshot.CategoryID, &snapshot.CategoryName, &snapshot.IsBundle, &snapshot.City, &snapshot.Images)
	return snapshot, err
}
