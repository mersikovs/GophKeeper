package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// normalizeCiphertext готовит значение для BYTEA NOT NULL.
func normalizeCiphertext(ciphertext []byte, deleted bool) ([]byte, error) {
	if deleted {
		return []byte{}, nil
	}
	if len(ciphertext) == 0 {
		return nil, errors.New("для неудалённой записи требуется шифротекст")
	}
	return ciphertext, nil
}

// PushChanges применяет пакет изменений пользователя в одной транзакции.
//
// Blob-локи захватываются до Begin
func (s *Store) PushChanges(ctx context.Context, userID int64, changes []Change) ([]PushResult, error) {
	blobIDs := make([]string, 0, len(changes))
	seen := make(map[string]struct{}, len(changes))
	for _, ch := range changes {
		if ch.Deleted || ch.BlobID == "" {
			continue
		}
		if _, ok := seen[ch.BlobID]; ok {
			continue
		}
		seen[ch.BlobID] = struct{}{}
		blobIDs = append(blobIDs, ch.BlobID)
	}
	slices.Sort(blobIDs)

	releases := make([]func(), 0, len(blobIDs))
	defer func() {
		for _, release := range slices.Backward(releases) {
			release()
		}
	}()
	for _, blobID := range blobIDs {
		release, err := s.blobLocks.lock(ctx, blobLockKey{userID: userID, blobID: blobID})
		if err != nil {
			return nil, err
		}
		releases = append(releases, release)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, userID); err != nil {
		return nil, fmt.Errorf("acquire push lock for user %d: %w", userID, err)
	}

	results := make([]PushResult, 0, len(changes))
	for _, ch := range changes {
		ciphertext, err := normalizeCiphertext(ch.Ciphertext, ch.Deleted)
		if err != nil {
			return nil, fmt.Errorf("record %q: %w", ch.RecordID, err)
		}

		var currentVersion, currentSeq int64
		var currentDeleted bool
		var currentCiphertext []byte
		var currentBlobID, currentOpID string
		err = tx.QueryRow(ctx,
			`SELECT version, change_seq, deleted, ciphertext, blob_id, last_op_id FROM sync_records
			 WHERE user_id = $1 AND record_id = $2 FOR UPDATE`,
			userID, ch.RecordID,
		).Scan(&currentVersion, &currentSeq, &currentDeleted, &currentCiphertext, &currentBlobID, &currentOpID)
		exists := true
		if errors.Is(err, pgx.ErrNoRows) {
			exists = false
			currentVersion = 0
		} else if err != nil {
			return nil, err
		}

		if exists && ch.OpID != "" && currentOpID == ch.OpID {
			results = append(results, PushResult{
				RecordID:  ch.RecordID,
				Accepted:  true,
				Version:   currentVersion,
				ChangeSeq: currentSeq,
				Deleted:   currentDeleted,
				BlobID:    currentBlobID,
			})
			continue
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

		newBlobID := ch.BlobID
		if ch.Deleted {
			newBlobID = ""
		}
		if newBlobID != "" {
			res, err := tx.Exec(ctx,
				`UPDATE file_blobs SET retired_at_seq = 0, updated_at = now()
				 WHERE user_id = $1 AND blob_id = $2`,
				userID, newBlobID,
			)
			if err != nil {
				return nil, err
			}
			if res.RowsAffected() == 0 {
				return nil, fmt.Errorf("record %q: %w", ch.RecordID, domain.ErrBlobNotFound)
			}
		}

		var seq int64
		if err := tx.QueryRow(ctx, `SELECT nextval('sync_change_seq')`).Scan(&seq); err != nil {
			return nil, err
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
				`INSERT INTO sync_records(user_id, record_id, version, change_seq, ciphertext, deleted, blob_id, last_op_id, updated_at)
				 VALUES($1, $2, $3, $4, $5, $6, $7, $8, now())`,
				userID, ch.RecordID, newVersion, seq, ciphertext, ch.Deleted, newBlobID, ch.OpID,
			)
		} else {
			_, err = tx.Exec(ctx,
				`UPDATE sync_records
				 SET version = $3, change_seq = $4, ciphertext = $5, deleted = $6, blob_id = $7,
				     last_op_id = $8, updated_at = now()
				 WHERE user_id = $1 AND record_id = $2`,
				userID, ch.RecordID, newVersion, seq, ciphertext, ch.Deleted, newBlobID, ch.OpID,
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
			Deleted:   ch.Deleted,
			BlobID:    newBlobID,
		})
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return results, nil
}

const pullRecordOverheadBytes = 64

func estimateRecordBytes(r Record) int {
	return len(r.Ciphertext) + len(r.RecordID) + len(r.BlobID) + pullRecordOverheadBytes
}

// PullChanges возвращает страницу записей после sinceSeq.
func (s *Store) PullChanges(ctx context.Context, userID, sinceSeq int64, limit int, maxBytes int) (domain.PullPage, error) {
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	if maxBytes <= 0 {
		return domain.PullPage{}, errors.New("бюджет страницы Pull должен быть положительным")
	}

	rows, err := s.pool.Query(ctx,
		`SELECT record_id, version, change_seq, ciphertext, deleted, blob_id
		 FROM sync_records
		 WHERE user_id = $1 AND change_seq > $2
		 ORDER BY change_seq
		 LIMIT $3`,
		userID, sinceSeq, limit+1,
	)
	if err != nil {
		return domain.PullPage{NextSeq: sinceSeq}, err
	}
	defer rows.Close()

	page := domain.PullPage{NextSeq: sinceSeq}
	totalBytes := 0
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.RecordID, &r.Version, &r.ChangeSeq, &r.Ciphertext, &r.Deleted, &r.BlobID); err != nil {
			return page, err
		}
		if len(page.Records) >= limit {
			page.HasMore = true
			break
		}
		recordBytes := estimateRecordBytes(r)
		if totalBytes+recordBytes > maxBytes {
			if len(page.Records) == 0 {
				return page, fmt.Errorf("запись %q: размер %d байт превышает бюджет страницы Pull %d байт",
					r.RecordID, recordBytes, maxBytes)
			}
			page.HasMore = true
			break
		}
		page.Records = append(page.Records, r)
		page.NextSeq = r.ChangeSeq
		totalBytes += recordBytes
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	return page, nil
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
