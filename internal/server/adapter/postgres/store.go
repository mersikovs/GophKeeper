package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

type Store struct {
	pool *pgxpool.Pool
}

type User = domain.User
type LoginPending = domain.LoginPending
type Change = domain.Change
type PushResult = domain.PushResult
type Record = domain.Record

var (
	ErrUserNotFound         = domain.ErrUserNotFound
	ErrUserExists           = domain.ErrUserExists
	ErrBlobNotFound         = domain.ErrBlobNotFound
	ErrLoginPendingNotFound = domain.ErrLoginPendingNotFound
	ErrDeviceRevoked        = domain.ErrDeviceRevoked
	ErrDeviceNotFound       = domain.ErrDeviceNotFound
)

func Open(ctx context.Context, dsn string, cfg PoolConfig) (*Store, error) {
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse DSN: %w", err)
	}
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	st := &Store{pool: pool}
	if err := st.migrate(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return st, nil
}

func (s *Store) Close() {
	s.pool.Close()
}
