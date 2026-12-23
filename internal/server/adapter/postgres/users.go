package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CreateUser создаёт пользователя с логином и OPAQUE-записью и возвращает его ID.
func (s *Store) CreateUser(ctx context.Context, login string, opaqueRecord []byte) (int64, error) {
	if opaqueRecord == nil {
		opaqueRecord = []byte{}
	}
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users(login, opaque_record)
		 VALUES($1, $2) RETURNING id`,
		login, opaqueRecord,
	).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return 0, ErrUserExists
		}
		return 0, err
	}
	return id, nil
}

// GetUserByLogin возвращает пользователя по логину. Не найден = ErrUserNotFound
func (s *Store) GetUserByLogin(ctx context.Context, login string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT id, login, opaque_record
		 FROM users WHERE login = $1`,
		login,
	).Scan(&u.ID, &u.Login, &u.OpaqueRecord)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
