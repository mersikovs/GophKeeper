package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// CreateSession сохраняет сессию: хеш токена, владельца и срок действия.ы
func (s *Store) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO sessions(token_hash, user_id, expires_at) VALUES($1, $2, $3)`,
		tokenHash, userID, expiresAt,
	)
	return err
}

// DeleteSession удаляет сессию по хешу токена.
func (s *Store) DeleteSession(ctx context.Context, tokenHash []byte) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM sessions WHERE token_hash = $1`,
		tokenHash,
	)
	return err
}

// DeleteSessionsByUser удаляет все сессии пользователя из таблицы sessions.
//
// Отсутствие сессий не считается ошибкой: DELETE просто не затронет строки.
func (s *Store) DeleteSessionsByUser(ctx context.Context, userID int64) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM sessions WHERE user_id = $1`,
		userID,
	)
	return err
}

// GetUserBySession возвращает владельца активной сессии по хешу токена
func (s *Store) GetUserBySession(ctx context.Context, tokenHash []byte, now time.Time) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT u.id, u.login, u.opaque_record
		 FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.expires_at > $2`,
		tokenHash, now,
	).Scan(&u.ID, &u.Login, &u.OpaqueRecord)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}
