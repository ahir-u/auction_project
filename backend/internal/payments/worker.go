package payments

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Service) RunReconciliation(ctx context.Context) {
	if s.provider == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.reconcileDue(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) reconcileDue(ctx context.Context) {
	queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	rows, err := s.db.Query(queryCtx, `
		SELECT order_id FROM payments
		WHERE status IN ('capture_uncertain', 'capture_pending')
			AND merchant_id = $1 AND next_check_at <= clock_timestamp()
		ORDER BY next_check_at, id LIMIT 8`, s.provider.MerchantID())
	var ids []int64
	if err == nil {
		ids, err = pgx.CollectRows(rows, pgx.RowTo[int64])
	}
	cancel()
	if err != nil {
		if ctx.Err() == nil {
			log.Print("payments: reconciliation query failed")
		}
		return
	}

	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		checkCtx, done := context.WithTimeout(ctx, 8*time.Second)
		_, err := s.execute(checkCtx, 0, id, reconcile, "")
		done()
		if err != nil && !errors.Is(err, busy) && !errors.Is(err, noAttempt) &&
			!errors.Is(err, throttled) && !errors.Is(err, review) && ctx.Err() == nil {
			log.Printf("payments: reconciliation did not finish for order %d (%T)", id, err)
		}
	}
}
