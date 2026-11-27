package auctions

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	finalizerInterval = 2 * time.Second
	finalizerTimeout  = 2 * time.Second
	finalizerBatch    = 16
)

type finalizationCandidate struct {
	id      int64
	endsAt  *time.Time
	through *time.Time
}

func (s *Service) RunFinalizer(ctx context.Context) {
	ticker := time.NewTicker(finalizerInterval)
	defer ticker.Stop()

	var cursor finalizationCandidate
	for ctx.Err() == nil {
		cursor = s.finalizeOverdue(ctx, cursor)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) finalizeOverdue(ctx context.Context, after finalizationCandidate) finalizationCandidate {
	scanCtx, cancelScan := context.WithTimeout(ctx, finalizerTimeout)
	candidates, err := s.overdueCandidates(scanCtx, after)
	cancelScan()
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("auction finalizer: scan failed (%s)", finalizerErrorReason(err))
		}
		return after
	}

	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return after
		}
		txCtx, cancelTx := context.WithTimeout(ctx, finalizerTimeout)
		_, err := s.finalizeAuction(txCtx, candidate.id)
		cancelTx()
		if err != nil && ctx.Err() == nil {
			log.Printf("auction finalizer: auction %d failed (%s)", candidate.id, finalizerErrorReason(err))
		}
		after = candidate
	}
	if len(candidates) < finalizerBatch {
		return finalizationCandidate{}
	}
	return after
}

func (s *Service) overdueCandidates(ctx context.Context, after finalizationCandidate) ([]finalizationCandidate, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, ends_at, COALESCE($3::timestamptz, statement_timestamp()) FROM auctions
		WHERE status = 'active' AND format = 'english'
			AND ends_at <= COALESCE($3::timestamptz, statement_timestamp())
			AND (ends_at, id) > (COALESCE($1::timestamptz, '-infinity'), $2)
		ORDER BY ends_at, id LIMIT $4`, after.endsAt, after.id, after.through, finalizerBatch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (finalizationCandidate, error) {
		var candidate finalizationCandidate
		err := row.Scan(&candidate.id, &candidate.endsAt, &candidate.through)
		return candidate, err
	})
}

func finalizerErrorReason(err error) string {
	var dbError *pgconn.PgError
	switch {
	case errors.Is(err, inconsistentLedger):
		return "highest-bid pointer disagrees with the ledger"
	case errors.Is(err, nonAvailableListing):
		return "active auction listing is not available"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.As(err, &dbError):
		return "SQLSTATE " + dbError.Code
	default:
		return "database operation failed"
	}
}
