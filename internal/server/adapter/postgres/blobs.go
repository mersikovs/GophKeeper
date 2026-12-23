package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ListRetiredBlobs возвращает blob_id, доступные для удаления при minSeq.
func (s *Store) ListRetiredBlobs(ctx context.Context, userID, minSeq int64) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT blob_id FROM file_blobs
		 WHERE user_id = $1 AND retired_at_seq > 0 AND retired_at_seq <= $2`,
		userID, minSeq,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListOrphanBlobs возвращает blob_id, не привязанные к записям.
func (s *Store) ListOrphanBlobs(ctx context.Context, userID int64, olderThan time.Time) ([]string, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT fb.blob_id FROM file_blobs fb
		 WHERE fb.user_id = $1
		   AND fb.retired_at_seq = 0
		   AND fb.updated_at < $2
		   AND NOT EXISTS (
		       SELECT 1 FROM sync_records sr
		       WHERE sr.user_id = fb.user_id AND sr.blob_id = fb.blob_id
		   )
		 ORDER BY fb.blob_id`,
		userID, olderThan,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// IsOrphanBlob проверяет, что blob всё ещё можно удалить как сироту.
func (s *Store) IsOrphanBlob(ctx context.Context, userID int64, blobID string, olderThan time.Time) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (
		     SELECT 1 FROM file_blobs fb
		     WHERE fb.user_id = $1
		       AND fb.blob_id = $2
		       AND fb.retired_at_seq = 0
		       AND fb.updated_at < $3
		       AND NOT EXISTS (
		           SELECT 1 FROM sync_records sr
		           WHERE sr.user_id = fb.user_id AND sr.blob_id = fb.blob_id
		       )
		 )`,
		userID, blobID, olderThan,
	).Scan(&ok)
	return ok, err
}

// IsRetiredBlob проверяет, что blob всё ещё можно удалить как retired.
func (s *Store) IsRetiredBlob(ctx context.Context, userID int64, blobID string, minSeq int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS (
		     SELECT 1 FROM file_blobs
		     WHERE user_id = $1
		       AND blob_id = $2
		       AND retired_at_seq > 0
		       AND retired_at_seq <= $3
		 )`,
		userID, blobID, minSeq,
	).Scan(&ok)
	return ok, err
}

// SaveBlob сохраняет метаданные blob.
func (s *Store) SaveBlob(ctx context.Context, userID int64, blobID string, size int64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO file_blobs(user_id, blob_id, size, updated_at)
		 VALUES($1, $2, $3, now())
		 ON CONFLICT (user_id, blob_id)
		 DO UPDATE SET size = EXCLUDED.size, retired_at_seq = 0, updated_at = now()`,
		userID, blobID, size,
	)
	return err
}

// GetBlobSize возвращает размер blob по пользователю и идентификатору.
func (s *Store) GetBlobSize(ctx context.Context, userID int64, blobID string) (int64, error) {
	var size int64
	err := s.pool.QueryRow(ctx,
		`SELECT size FROM file_blobs WHERE user_id = $1 AND blob_id = $2`,
		userID, blobID,
	).Scan(&size)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrBlobNotFound
	}
	return size, err
}

// DeleteBlobMeta удаляет метаданные blob.
func (s *Store) DeleteBlobMeta(ctx context.Context, userID int64, blobID string) error {
	res, err := s.pool.Exec(ctx,
		`DELETE FROM file_blobs WHERE user_id = $1 AND blob_id = $2`,
		userID, blobID,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrBlobNotFound
	}
	return nil
}
