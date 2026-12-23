package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/storage"
)

// ListDirtyEntries возвращает записи пользователя с dirty = 1, включая
// tombstone, в порядке возрастания ID.
func (s *Store) ListDirtyEntries(ctx context.Context, userID int64) ([]storage.Entry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entryColumns+` FROM entries WHERE user_id = ? AND dirty = 1 ORDER BY id`,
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

// MarkSynced в одной транзакции сохраняет server_version и change_seq для
// подтверждённых записей и сбрасывает dirty = 0.
func (s *Store) MarkSynced(ctx context.Context, userID int64, acks []storage.SyncAck) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, ack := range acks {
		if _, err := tx.ExecContext(ctx,
			`UPDATE entries
			 SET server_version = CASE WHEN ? > server_version THEN ? ELSE server_version END,
			     change_seq = CASE WHEN ? > server_version THEN ? ELSE change_seq END,
			     dirty = CASE WHEN revision = ? THEN 0 ELSE dirty END
			 WHERE user_id = ? AND sync_id = ?`,
			ack.ServerVersion, ack.ServerVersion, ack.ServerVersion, ack.ChangeSeq,
			ack.LocalRevision, userID, ack.SyncID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ApplyPulledChange применяет изменение сервера.
func (s *Store) ApplyPulledChange(ctx context.Context, userID int64, change storage.PulledChange) error {
	if change.SyncID == "" {
		return fmt.Errorf("полученное изменение не содержит sync_id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var revision int64
	var dirty int
	err = tx.QueryRowContext(ctx,
		`SELECT revision, dirty FROM entries WHERE user_id = ? AND sync_id = ?`,
		userID, change.SyncID,
	).Scan(&revision, &dirty)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if exists && dirty != 0 {
		return storage.ErrLocalEntryChanged
	}

	if change.Deleted {
		if !exists {
			return tx.Commit()
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE entries
			 SET deleted = 1, dirty = 0, op_id = '', server_version = ?, change_seq = ?,
			     revision = revision + 1, updated = CURRENT_TIMESTAMP
			 WHERE user_id = ? AND sync_id = ?`,
			change.ServerVersion, change.ChangeSeq, userID, change.SyncID,
		); err != nil {
			return err
		}
		return tx.Commit()
	}

	meta := change.Metadata
	if meta == nil {
		meta = map[string]string{}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO entries(user_id, kind, title, payload, metadata, sync_id, revision, op_id, server_version, change_seq, dirty, deleted, blob_id)
		 VALUES(?, ?, ?, ?, ?, ?, 1, '', ?, ?, 0, 0, ?)
		 ON CONFLICT(user_id, sync_id) DO UPDATE SET
		     kind = excluded.kind,
		     title = excluded.title,
		     payload = excluded.payload,
		     metadata = excluded.metadata,
		     server_version = excluded.server_version,
		     change_seq = excluded.change_seq,
		     revision = entries.revision + 1,
		     op_id = '',
		     dirty = 0,
		     deleted = 0,
		     blob_id = excluded.blob_id,
		     updated = CURRENT_TIMESTAMP`,
		userID, change.Kind, change.Title, change.Payload, string(metaJSON),
		change.SyncID, change.ServerVersion, change.ChangeSeq, change.BlobID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// AcceptPulledChange применяет серверную версию при ожидаемой ревизии.
func (s *Store) AcceptPulledChange(ctx context.Context, userID int64, change storage.PulledChange, expectedRevision int64) error {
	if change.SyncID == "" {
		return fmt.Errorf("полученное изменение не содержит sync_id")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var res sql.Result
	if change.Deleted {
		res, err = tx.ExecContext(ctx,
			`UPDATE entries
			 SET deleted = 1, dirty = 0, op_id = '', server_version = ?, change_seq = ?,
			     revision = revision + 1, updated = CURRENT_TIMESTAMP
			 WHERE user_id = ? AND sync_id = ? AND revision = ?`,
			change.ServerVersion, change.ChangeSeq, userID, change.SyncID, expectedRevision,
		)
	} else {
		meta := change.Metadata
		if meta == nil {
			meta = map[string]string{}
		}
		var metaJSON []byte
		metaJSON, err = json.Marshal(meta)
		if err == nil {
			res, err = tx.ExecContext(ctx,
				`UPDATE entries
				 SET kind = ?, title = ?, payload = ?, metadata = ?, blob_id = ?,
				     server_version = ?, change_seq = ?, dirty = 0, deleted = 0, op_id = '',
				     revision = revision + 1, updated = CURRENT_TIMESTAMP
				 WHERE user_id = ? AND sync_id = ? AND revision = ?`,
				change.Kind, change.Title, change.Payload, string(metaJSON), change.BlobID,
				change.ServerVersion, change.ChangeSeq, userID, change.SyncID, expectedRevision,
			)
		}
	}
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return storage.ErrLocalEntryChanged
	}
	return tx.Commit()
}

// GetSyncState возвращает курсор last_pulled_seq и время последней синхронизации.
func (s *Store) GetSyncState(ctx context.Context, userID int64) (storage.SyncState, error) {
	state := storage.SyncState{UserID: userID}
	err := s.db.QueryRowContext(ctx,
		`SELECT last_pulled_seq, last_sync_at FROM sync_state WHERE user_id = ?`,
		userID,
	).Scan(&state.LastPulledSeq, &state.LastSyncAt)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return storage.SyncState{}, err
	}
	return state, nil
}

// GetLocalSyncStats считает локальные записи пользователя
func (s *Store) GetLocalSyncStats(ctx context.Context, userID int64) (storage.LocalSyncStats, error) {
	var stats storage.LocalSyncStats
	err := s.db.QueryRowContext(ctx,
		`SELECT
		     COALESCE(SUM(CASE WHEN deleted = 0 THEN 1 ELSE 0 END), 0),
		     COALESCE(SUM(CASE WHEN deleted = 0 AND dirty = 0 AND server_version > 0 THEN 1 ELSE 0 END), 0),
		     COALESCE(SUM(CASE WHEN dirty = 1 THEN 1 ELSE 0 END), 0)
		 FROM entries WHERE user_id = ?`,
		userID,
	).Scan(&stats.Active, &stats.Clean, &stats.Dirty)
	return stats, err
}

// SetLastPulledSeq обновляет курсор синхронизаци
func (s *Store) SetLastPulledSeq(ctx context.Context, userID, seq int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO sync_state(user_id, last_pulled_seq, last_sync_at)
		 VALUES(?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(user_id) DO UPDATE SET
		     last_pulled_seq = MAX(sync_state.last_pulled_seq, excluded.last_pulled_seq),
		     last_sync_at = CURRENT_TIMESTAMP`,
		userID, seq,
	)
	return err
}

// SetEntryBlobID сохраняет blob_id записи, если ревизия совпадает с ожидаемой
// и blob_id ещё не назначен. Возвращает false, если запись изменилась.
func (s *Store) SetEntryBlobID(ctx context.Context, userID, entryID int64, blobID string, expectedRevision int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE entries SET blob_id = ?
		 WHERE id = ? AND user_id = ? AND revision = ? AND blob_id = ''`,
		blobID, entryID, userID, expectedRevision,
	)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
