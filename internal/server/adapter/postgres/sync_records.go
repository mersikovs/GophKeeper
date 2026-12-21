package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// PushChanges применяет пакет изменений пользователя в одной транзакции
func (s *Store) PushChanges(ctx context.Context, userID int64, changes []Change) ([]PushResult, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	results := make([]PushResult, 0, len(changes))
	for _, ch := range changes {
		var currentVersion, currentSeq int64
		var currentDeleted bool
		var currentCiphertext []byte
		var currentBlobID string
		err := tx.QueryRow(ctx,
			`SELECT version, change_seq, deleted, ciphertext, blob_id FROM sync_records
			 WHERE user_id = $1 AND record_id = $2 FOR UPDATE`,
			userID, ch.RecordID,
		).Scan(&currentVersion, &currentSeq, &currentDeleted, &currentCiphertext, &currentBlobID)
		exists := true
		if errors.Is(err, pgx.ErrNoRows) {
			exists = false
			currentVersion = 0
		} else if err != nil {
			return nil, err
		}

		accepted, newVersion := domain.DecidePush(ch.BaseVersion, currentVersion)
		if !accepted {
			results = append(results, PushResult{
				RecordID:   ch.RecordID,
				Accepted:   false,
				Version:    currentVersion,
				ChangeSeq:  currentSeq,
				Deleted:    currentDeleted,
				Ciphertext: currentCiphertext,
				BlobID:     currentBlobID,
			})
			continue
		}

		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval('sync_change_seq')`).Scan(&seq); err != nil {
			return nil, err
		}

		newBlobID := ch.BlobID
		if ch.Deleted {
			newBlobID = ""
		}
		if exists && currentBlobID != "" && currentBlobID != newBlobID {
			if _, err := tx.Exec(ctx,
				`UPDATE file_blobs SET retired_at_seq = $3, updated_at = now()
				 WHERE user_id = $1 AND blob_id = $2`,
				userID, currentBlobID, seq,
			); err != nil {
				return nil, err
			}
		}

		if !exists {
			_, err = tx.Exec(ctx,
				`INSERT INTO sync_records(user_id, record_id, version, change_seq, ciphertext, deleted, blob_id, updated_at)
				 VALUES($1, $2, $3, $4, $5, $6, $7, now())`,
				userID, ch.RecordID, newVersion, seq, ch.Ciphertext, ch.Deleted, newBlobID,
			)
		} else {
			_, err = tx.Exec(ctx,
				`UPDATE sync_records
				 SET version = $3, change_seq = $4, ciphertext = $5, deleted = $6, blob_id = $7, updated_at = now()
				 WHERE user_id = $1 AND record_id = $2`,
				userID, ch.RecordID, newVersion, seq, ch.Ciphertext, ch.Deleted, newBlobID,
			)
		}
		if err != nil {
			return nil, err
		}
		results = append(results, PushResult{
			RecordID:  ch.RecordID,
			Accepted:  true,
			Version:   newVersion,
			ChangeSeq: seq,
			BlobID:    newBlobID,
		})
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return results, nil
}

// PullChanges возвращает записи пользователя с change_seq больше sinceSeq в
// порядке возрастания change_seq.
func (s *Store) PullChanges(ctx context.Context, userID, sinceSeq int64, limit int) ([]Record, int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := s.pool.Query(ctx,
		`SELECT record_id, version, change_seq, ciphertext, deleted, blob_id
		 FROM sync_records
		 WHERE user_id = $1 AND change_seq > $2
		 ORDER BY change_seq
		 LIMIT $3`,
		userID, sinceSeq, limit,
	)
	if err != nil {
		return nil, sinceSeq, err
	}
	defer rows.Close()

	var records []Record
	nextSeq := sinceSeq
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.RecordID, &r.Version, &r.ChangeSeq, &r.Ciphertext, &r.Deleted, &r.BlobID); err != nil {
			return nil, sinceSeq, err
		}
		records = append(records, r)
		nextSeq = r.ChangeSeq
	}
	if err := rows.Err(); err != nil {
		return nil, sinceSeq, err
	}
	return records, nextSeq, nil
}

// GetSyncState возвращает статистику пользователя
func (s *Store) GetSyncState(ctx context.Context, userID, sinceSeq int64) (active, total, latestSeq, changesSince int64, err error) {
	err = s.pool.QueryRow(ctx,
		`SELECT
		     COALESCE(COUNT(*) FILTER (WHERE deleted = FALSE), 0),
		     COUNT(*),
		     COALESCE(MAX(change_seq), 0),
		     COALESCE(COUNT(*) FILTER (WHERE change_seq > $2), 0)
		 FROM sync_records
		 WHERE user_id = $1`,
		userID, sinceSeq,
	).Scan(&active, &total, &latestSeq, &changesSince)
	return
}

// DeleteRetiredTombstones удаляет удалённые записи (deleted = TRUE)
func (s *Store) DeleteRetiredTombstones(ctx context.Context, userID, minSeq int64) error {
	_, err := s.pool.Exec(ctx,
		`DELETE FROM sync_records
		 WHERE user_id = $1 AND deleted = TRUE AND change_seq <= $2`,
		userID, minSeq,
	)
	return err
}
