package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// CreateLoginPending сохраняет состояние незавершённого входа: exchange_id,
// логин, IP, user_id, MAC, секрет сессии и срок действия.
func (s *Store) CreateLoginPending(ctx context.Context, p LoginPending) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO opaque_login_pending(exchange_id, login, client_ip, user_id, client_mac, session_secret, expires_at)
		 VALUES($1, $2, $3, $4, $5, $6, $7)`,
		p.ExchangeID, p.Login, p.ClientIP, p.UserID, p.ClientMAC, p.SessionSecret, p.ExpiresAt,
	)
	return err
}

// CountLoginPending считает незавершённые входы с неистёкшим сроком по логину и
// IP клиента.
func (s *Store) CountLoginPending(ctx context.Context, login, clientIP string, now time.Time) (byLogin, byIP int64, err error) {
	err = s.pool.QueryRow(ctx,
		`SELECT
		     COALESCE(COUNT(*) FILTER (WHERE login = $1), 0),
		     COALESCE(COUNT(*) FILTER (WHERE client_ip = $2), 0)
		 FROM opaque_login_pending
		 WHERE expires_at > $3`,
		login, clientIP, now,
	).Scan(&byLogin, &byIP)
	return byLogin, byIP, err
}

// DeleteExpiredLoginPending удаляет записи с expires_at <= now и возвращает
// количество удалённых.
func (s *Store) DeleteExpiredLoginPending(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.pool.Exec(ctx,
		`DELETE FROM opaque_login_pending WHERE expires_at <= $1`,
		now,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected(), nil
}

// GetLoginPending возвращает состояние входа по exchange_id
func (s *Store) GetLoginPending(ctx context.Context, exchangeID string) (*LoginPending, error) {
	var p LoginPending
	err := s.pool.QueryRow(ctx,
		`SELECT exchange_id, user_id, client_mac, session_secret, expires_at
		 FROM opaque_login_pending WHERE exchange_id = $1`,
		exchangeID,
	).Scan(&p.ExchangeID, &p.UserID, &p.ClientMAC, &p.SessionSecret, &p.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrLoginPendingNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// DeleteLoginPending удаляет состояние входа по exchange_id
func (s *Store) DeleteLoginPending(ctx context.Context, exchangeID string) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM opaque_login_pending WHERE exchange_id = $1`, exchangeID,
	)
	return err
}
