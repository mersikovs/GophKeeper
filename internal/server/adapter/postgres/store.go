package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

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

func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, err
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
