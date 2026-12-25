// SPDX-License-Identifier: FSL-1.1-MIT

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/compozy/compozy/internal/cloud/observe"
	"github.com/compozy/compozy/internal/cloud/store/sqlcgen"
)

const (
	warmConns     = 2
	probeConns    = 2
	lifetimeSpare = 10 * time.Minute
)

// beginRequest starts a transaction with its own limits in one round trip. PgBouncer can give each
// transaction another connection, so a session setting does not reach it. The idle limit is longer than
// the longest provider call that still runs in a transaction.
const beginRequest = "begin; set local statement_timeout = '30s'; set local lock_timeout = '10s'; " +
	"set local idle_in_transaction_session_timeout = '60s'"

// openPools returns the request pool and a small pool for the readiness checks. A readiness check never
// waits for the connections of the requests.
func openPools(ctx context.Context, config Config) (requests, probes *pgxpool.Pool, err error) {
	pooled, err := pgxpool.ParseConfig(config.PooledDSN)
	if err != nil {
		return nil, nil, errors.New("invalid pooled Postgres DSN")
	}
	// Request connections must work through PgBouncer in transaction mode.
	pooled.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pooled.ConnConfig.ConnectTimeout = 5 * time.Second
	if config.Metrics != nil {
		pooled.ConnConfig.Tracer = queryTiming{config.Metrics}
	}
	readiness := pooled.Copy()
	readiness.MaxConns, readiness.MinConns, readiness.MinIdleConns = probeConns, 0, 0
	if config.MaxConns > 0 {
		pooled.MaxConns = config.MaxConns
		pooled.MinIdleConns = min(warmConns, config.MaxConns)
		pooled.MaxConnLifetimeJitter = lifetimeSpare
	}
	requests, err = pgxpool.NewWithConfig(ctx, pooled)
	if err != nil {
		return nil, nil, connectionError("create cloud Postgres pool", err)
	}
	probes, err = pgxpool.NewWithConfig(ctx, readiness)
	if err != nil {
		requests.Close()
		return nil, nil, connectionError("create cloud Postgres readiness pool", err)
	}
	return requests, probes, nil
}

// PoolSamples reports the request pool of this replica. It uses no connection.
func (s *Store) PoolSamples() []observe.Sample {
	stat := s.pool.Stat()
	return []observe.Sample{
		{Name: "cloud_db_pool_in_use", Value: float64(stat.AcquiredConns())},
		{Name: "cloud_db_pool_idle", Value: float64(stat.IdleConns())},
		{Name: "cloud_db_pool_max", Value: float64(stat.MaxConns())},
		{Name: "cloud_db_pool_waits_total", Value: float64(stat.EmptyAcquireCount())},
		{Name: "cloud_db_pool_wait_seconds_total", Value: stat.EmptyAcquireWaitTime().Seconds()},
		{Name: "cloud_db_pool_canceled_waits_total", Value: float64(stat.CanceledAcquireCount())},
	}
}

// Transaction runs a request transaction with the limits of beginRequest.
func (s *Store) Transaction(ctx context.Context, run func(*Queries) error) error {
	return s.transact(ctx, pgx.TxOptions{BeginQuery: beginRequest}, run)
}

// maintenance runs an operator command that can hold its locks longer than a request.
func (s *Store) maintenance(ctx context.Context, run func(*Queries) error) error {
	return s.transact(ctx, pgx.TxOptions{}, run)
}

func (s *Store) transact(ctx context.Context, options pgx.TxOptions, run func(*Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, options, func(tx pgx.Tx) error {
		return run(&Queries{generated: sqlcgen.New(tx), inTx: true})
	})
}
