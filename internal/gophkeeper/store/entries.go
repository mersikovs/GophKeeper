package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/storage"
)

// CreateEntry создаёт локальную запись, генерирует случайный sync_id hex из
// 16 байт и помечает её dirty = 1. nil-метаданные сохраняются как пустой JSON.
func (s *Store) CreateEntry(ctx context.Context, userID int64, kind, title string, payload []byte, meta map[string]string) (int64, error) {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO entries(user_id, kind, title, payload, metadata, sync_id, revision, op_id, dirty)
		 VALUES(?, ?, ?, ?, ?, lower(hex(randomblob(16))), 1, lower(hex(randomblob(16))), 1)`,
		userID, kind, title, payload, string(metaJSON),
	)
	if err != nil {
		slog.Error("insert failed", "err", err)
		return 0, err
	}
	return res.LastInsertId()
}

const entryColumns = `id, user_id, kind, title, payload, metadata, created, updated,
	sync_id, server_version, change_seq, revision, op_id, dirty, deleted, blob_id`

func scanEntry(scan func(dest ...any) error) (storage.Entry, error) {
	var e storage.Entry
	var metaStr string
	var dirty, deleted int
	if err := scan(
		&e.ID, &e.UserID, &e.Kind, &e.Title, &e.Payload, &metaStr, &e.Created, &e.Updated,
		&e.SyncID, &e.ServerVersion, &e.ChangeSeq, &e.Revision, &e.OpID, &dirty, &deleted, &e.BlobID,
	); err != nil {
		return storage.Entry{}, err
	}
	e.Metadata = map[string]string{}
	if metaStr != "" {
		if err := json.Unmarshal([]byte(metaStr), &e.Metadata); err != nil {
			e.Metadata = map[string]string{}
		}
	}
	e.Dirty = dirty != 0
	e.Deleted = deleted != 0
	return e, nil
}

// ListEntries возвращает активные (deleted = 0) записи пользователя в порядке
// убывания ID.
func (s *Store) ListEntries(ctx context.Context, userID int64) ([]storage.Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entryColumns+` FROM entries WHERE user_id = ? AND deleted = 0 ORDER BY id DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []storage.Entry
	for rows.Next() {
		e, err := scanEntry(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetEntryBySyncID возвращает запись по sync_id, включая tombstone.
func (s *Store) GetEntryBySyncID(ctx context.Context, userID int64, syncID string) (storage.Entry, error) {
	e, err := scanEntry(s.db.QueryRowContext(ctx,
		`SELECT `+entryColumns+` FROM entries WHERE user_id = ? AND sync_id = ?`,
		userID, syncID,
	).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.Entry{}, storage.ErrEntryNotFound
	}
	if err != nil {
		return storage.Entry{}, err
	}
	return e, nil
}

// HasEntries сообщает, есть ли у пользователя хоть одна запись, включая
// удалённые tombstone.
func (s *Store) HasEntries(ctx context.Context, userID int64) (bool, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM entries WHERE user_id = ?)`,
		userID,
	).Scan(&exists); err != nil {
		return false, err
	}
	return exists != 0, nil
}

// DeleteEntry помечает запись удалённой (deleted = 1) и dirty = 1, не удаляя
// строку физически.
func (s *Store) DeleteEntry(ctx context.Context, userID, entryID int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE entries
		 SET deleted = 1, dirty = 1, revision = revision + 1,
		     op_id = lower(hex(randomblob(16))), updated = CURRENT_TIMESTAMP
		 WHERE id = ? AND user_id = ? AND deleted = 0`,
		entryID, userID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return storage.ErrEntryNotFound
	}
	return nil
}

// UpdateEntry обновляет поля записи, сбрасывает blob_id и помечает запись
// dirty = 1.
func (s *Store) UpdateEntry(ctx context.Context, userID, entryID int64, kind, title string, payload []byte, meta map[string]string) error {
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return err
	}

	res, err := s.db.ExecContext(ctx,
		`UPDATE entries
		 SET kind = ?, title = ?, payload = ?, metadata = ?, blob_id = '', dirty = 1,
		     revision = revision + 1, op_id = lower(hex(randomblob(16))), updated = CURRENT_TIMESTAMP
         WHERE id = ? AND user_id = ?`,
		kind, title, payload, string(metaJSON), entryID, userID,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return storage.ErrEntryNotFound
	}
	return nil
}
