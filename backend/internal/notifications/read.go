package notifications

import (
	"context"
	"time"
)

type readReceipt struct {
	ID     int64     `json:"id,string"`
	ReadAt time.Time `json:"read_at"`
}

func (s *Service) markRead(ctx context.Context, userID, id int64) (readReceipt, error) {
	receipt := readReceipt{ID: id}
	err := s.db.QueryRow(ctx, `
		UPDATE notifications SET read_at = COALESCE(read_at, GREATEST(statement_timestamp(), created_at))
		WHERE user_id = $1 AND id = $2 RETURNING read_at`, userID, id).Scan(&receipt.ReadAt)
	return receipt, err
}

func (s *Service) markAllRead(ctx context.Context, userID int64) (int64, error) {
	updated, err := s.db.Exec(ctx, `
		UPDATE notifications SET read_at = GREATEST(statement_timestamp(), created_at)
		WHERE user_id = $1 AND read_at IS NULL`, userID)
	return updated.RowsAffected(), err
}
