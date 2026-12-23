package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// PoolConfig задаёт параметры пула подключений pgx.
type PoolConfig struct {
	MaxConns        int32
	MinConns        int32
	MaxConnLifetime time.Duration
	MaxConnIdleTime time.Duration
}

// Store — хранилище PostgreSQL
type Store struct {
	pool      *pgxpool.Pool
	blobLocks *blobLocker
}

// User — алиас domain.User для работы с типами хранилища без импорта domain.
type User = domain.User

// LoginPending — алиас domain.LoginPending.
type LoginPending = domain.LoginPending

// Change — алиас domain.Change.
type Change = domain.Change

// PushResult — алиас domain.PushResult.
type PushResult = domain.PushResult

// Record — алиас domain.Record.
type Record = domain.Record

// PullPage — алиас domain.PullPage.
type PullPage = domain.PullPage

var (
	// ErrUserNotFound — алиас domain.ErrUserNotFound.
	ErrUserNotFound = domain.ErrUserNotFound
	// ErrUserExists — алиас domain.ErrUserExists.
	ErrUserExists = domain.ErrUserExists
	// ErrBlobNotFound — алиас domain.ErrBlobNotFound.
	ErrBlobNotFound = domain.ErrBlobNotFound
	// ErrLoginPendingNotFound — алиас domain.ErrLoginPendingNotFound.
	ErrLoginPendingNotFound = domain.ErrLoginPendingNotFound
	// ErrDeviceRevoked — алиас domain.ErrDeviceRevoked.
	ErrDeviceRevoked = domain.ErrDeviceRevoked
	// ErrDeviceNotFound — алиас domain.ErrDeviceNotFound.
	ErrDeviceNotFound = domain.ErrDeviceNotFound
)

// Open создаёт пул подключений к PostgreSQL и применяет миграции.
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
	st := &Store{pool: pool, blobLocks: newBlobLocker()}
	if err := st.migrate(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return st, nil
}

// Close закрывает пул подключений к PostgreSQL.
func (s *Store) Close() {
	s.pool.Close()
}
