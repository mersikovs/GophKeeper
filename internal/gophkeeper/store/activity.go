package store

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/storage"
)

func (s *Store) AddActivity(ctx context.Context, userID int64, action, entryKind string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO activity_log(user_id, action, entry_kind) VALUES(?, ?, ?)`,
		userID, action, entryKind,
	)
	return err
}

func (s *Store) ListActivities(ctx context.Context, userID int64) ([]storage.Activity, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, user_id, action, entry_kind, created FROM activity_log WHERE user_id = ? ORDER BY id`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []storage.Activity
	for rows.Next() {
		var a storage.Activity
		if err := rows.Scan(&a.ID, &a.UserID, &a.Action, &a.EntryKind, &a.Created); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}
