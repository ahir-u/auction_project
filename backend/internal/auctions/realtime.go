package auctions

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func PublicAuctionStatuses(ctx context.Context, db *pgxpool.Pool, ids []int64) (map[int64]string, error) {
	rows, err := db.Query(ctx, "SELECT a.id, a.status "+publicAuctionSource+
		" WHERE "+publicAuctionVisibility+" AND a.id = ANY($1::bigint[])", ids)
	if err != nil {
		return nil, err
	}
	states := make(map[int64]string, len(ids))
	var id int64
	var status string
	_, err = pgx.ForEachRow(rows, []any{&id, &status}, func() error {
		states[id] = status
		return nil
	})
	return states, err
}
