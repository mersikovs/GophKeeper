package store

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/storage"
	// Регистрация драйвера базы
	_ "modernc.org/sqlite"
)

// Store — локальное SQLite-хранилище клиента; реализует storage.Storage.
type Store struct {
	db *sql.DB
}

var _ storage.Storage = (*Store)(nil)

// Open открывает локальную базу по path
func Open(path string) (*Store, error) {
	dsn := path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ошибка подключения к базе данных: %w", errors.Join(err, db.Close()))
	}

	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("ошибка миграции: %w", errors.Join(err, db.Close()))
	}
	return &Store{db: db}, nil
}

// Close закрывает соединение с локальной базой.
func (s *Store) Close() error { return s.db.Close() }
