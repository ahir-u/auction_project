package main

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const databaseStartupTimeout = 5 * time.Second

func postgresConfig() (*pgxpool.Config, error) {
	config, err := pgxpool.ParseConfig("")
	if err != nil {
		return nil, errors.New("configure PostgreSQL: invalid PG* connection settings")
	}
	// pgxpool may continue dialing after the context passed to Ping is canceled.
	if config.ConnConfig.ConnectTimeout <= 0 || config.ConnConfig.ConnectTimeout > databaseStartupTimeout {
		config.ConnConfig.ConnectTimeout = databaseStartupTimeout
	}
	return config, nil
}

func openDatabase(ctx context.Context) (*pgxpool.Pool, error) {
	config, err := postgresConfig()
	if err != nil {
		return nil, err
	}
	startupCtx, cancel := context.WithTimeout(ctx, databaseStartupTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(startupCtx, config)
	if err != nil {
		return nil, errors.New("initialize PostgreSQL connection pool")
	}
	if err := pool.Ping(startupCtx); err != nil {
		pool.Close()
		var pgErr *pgconn.PgError
		switch {
		case errors.Is(err, context.DeadlineExceeded), pgconn.Timeout(err):
			return nil, errors.New("ping PostgreSQL: startup verification timed out")
		case errors.Is(err, context.Canceled):
			return nil, errors.New("ping PostgreSQL: startup verification canceled")
		case errors.As(err, &pgErr) && (pgErr.Code == "28P01" || pgErr.Code == "28000"):
			return nil, errors.New("ping PostgreSQL: authentication failed (check PGUSER and PGPASSWORD)")
		default:
			return nil, errors.New("ping PostgreSQL: check database availability and PG* connection settings")
		}
	}
	return pool, nil
}
