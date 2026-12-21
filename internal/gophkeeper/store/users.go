package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/storage"
)

// CreateUser создаёт локального пользователя с логином, солью и защищённым
// symKey и возвращает его ID
func (s *Store) CreateUser(ctx context.Context, login, kdfSalt, protectedSymKey string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO users(login, kdf_salt, protected_sym_key) VALUES(?, ?, ?)`,
		login, kdfSalt, protectedSymKey,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ListUsers возвращает всех локальных пользователей в порядке ID.
func (s *Store) ListUsers(ctx context.Context) ([]storage.User, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, login, kdf_salt, protected_sym_key, created, server_user_id FROM users ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var users []storage.User
	for rows.Next() {
		var u storage.User
		if err := rows.Scan(&u.ID, &u.Login, &u.KDFSalt, &u.ProtectedSymKey, &u.Created, &u.ServerUserID); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// GetUserByLogin возвращает пользователя по логину или storage.ErrUserNotFound
func (s *Store) GetUserByLogin(ctx context.Context, login string) (*storage.User, error) {
	var u storage.User
	err := s.db.QueryRowContext(ctx,
		"SELECT id, login, kdf_salt, protected_sym_key, created, server_user_id FROM users WHERE login = ?", login,
	).Scan(&u.ID, &u.Login, &u.KDFSalt, &u.ProtectedSymKey, &u.Created, &u.ServerUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, storage.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// UpdateUserCredentials заменяет соль и защищённый symKey пользователя.
func (s *Store) UpdateUserCredentials(ctx context.Context, userID int64, kdfSalt, protectedSymKey string) error {
	res, err := s.db.ExecContext(ctx,
		"UPDATE users SET kdf_salt = ?, protected_sym_key = ? WHERE id = ?",
		kdfSalt, protectedSymKey, userID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storage.ErrUserNotFound
	}
	return nil
}

// SetServerUserID сохраняет идентификатор пользователя на сервере.
func (s *Store) SetServerUserID(ctx context.Context, userID, serverUserID int64) error {
	_, err := s.db.ExecContext(ctx,
		"UPDATE users SET server_user_id = ? WHERE id = ?",
		serverUserID, userID,
	)
	return err
}
