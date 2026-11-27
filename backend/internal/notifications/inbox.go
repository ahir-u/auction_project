package notifications

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

type notification struct {
	ID        int64           `json:"id,string"`
	EventType string          `json:"event_type"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
	ReadAt    *time.Time      `json:"read_at"`
}

type page struct {
	Notifications []notification `json:"notifications"`
	NextCursor    *string        `json:"next_cursor"`
}

func (s *Service) list(ctx context.Context, userID int64, query listQuery) (page, error) {
	sql := `
		SELECT id, event_type, payload, created_at, read_at
		FROM notifications WHERE user_id = $1`
	args := []any{userID, query.limit + 1}
	if query.unread {
		sql += " AND read_at IS NULL"
	}
	if query.before != nil {
		sql += " AND (created_at, id) < ($3, $4)"
		args = append(args, query.before.createdAt, query.before.id)
	}
	sql += " ORDER BY created_at DESC, id DESC LIMIT $2"
	rows, err := s.db.Query(ctx, sql, args...)
	if err != nil {
		return page{}, err
	}
	items, err := pgx.AppendRows(make([]notification, 0, query.limit), rows, func(row pgx.CollectableRow) (notification, error) {
		var item notification
		err := row.Scan(&item.ID, &item.EventType, &item.Payload, &item.CreatedAt, &item.ReadAt)
		return item, err
	})
	if err != nil {
		return page{}, err
	}
	if len(items) <= query.limit {
		return page{Notifications: items}, nil
	}
	last := items[query.limit-1]
	next := cursor{createdAt: last.CreatedAt, id: last.ID}.encode()
	return page{Notifications: items[:query.limit], NextCursor: &next}, nil
}

func (s *Service) unreadCount(ctx context.Context, userID int64) (int64, error) {
	var count int64
	err := s.db.QueryRow(ctx, "SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL", userID).Scan(&count)
	return count, err
}
