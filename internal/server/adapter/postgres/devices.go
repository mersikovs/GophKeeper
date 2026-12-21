package postgres

import (
	"context"
	"time"
)

// EnsureDevice регистрирует устройство пользователя или обновляет его last_seen_at
func (s *Store) EnsureDevice(ctx context.Context, userID int64, deviceID string, now time.Time) error {
	res, err := s.pool.Exec(ctx,
		`INSERT INTO devices(device_id, user_id, last_seen_at)
		 VALUES($1, $2, $3)
		 ON CONFLICT(user_id, device_id) DO UPDATE
		 SET last_seen_at = EXCLUDED.last_seen_at
		 WHERE devices.revoked_at IS NULL`,
		deviceID, userID, now,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrDeviceRevoked
	}
	return nil
}

// AckDevice обновляет last_applied_seq устройства, не позволяя курсору
// откатиться назад (GREATEST), и его last_seen_at
func (s *Store) AckDevice(ctx context.Context, userID int64, deviceID string, appliedSeq int64) error {
	res, err := s.pool.Exec(ctx,
		`UPDATE devices
		 SET last_applied_seq = GREATEST(last_applied_seq, $3), last_seen_at = now()
		 WHERE device_id = $1 AND user_id = $2 AND revoked_at IS NULL`,
		deviceID, userID, appliedSeq,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() == 0 {
		return ErrDeviceRevoked
	}
	return nil
}

// RevokeDevice помечает устройство отозванным, сохраняя первый revoked_at.
func (s *Store) RevokeDevice(ctx context.Context, userID int64, deviceID string, now time.Time) error {
	res, err := s.pool.Exec(ctx,
		`UPDATE devices
		 SET revoked_at = COALESCE(revoked_at, $3)
		 WHERE user_id = $1 AND device_id = $2`,
		userID, deviceID, now,
	)
	if err != nil {
		return err
	}
	if res.RowsAffected() > 0 {
		return nil
	}
	var exists bool
	if err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM devices WHERE user_id = $1 AND device_id = $2)`,
		userID, deviceID,
	).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrDeviceNotFound
	}
	return nil
}

// MinActiveDeviceSeq возвращает минимальный last_applied_seq среди активных
// устройств пользователя и признак того, что активные устройства есть
func (s *Store) MinActiveDeviceSeq(ctx context.Context, userID int64) (int64, bool, error) {
	var minSeq, count int64
	err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(MIN(last_applied_seq), 0), COUNT(*)
		 FROM devices WHERE user_id = $1 AND revoked_at IS NULL`,
		userID,
	).Scan(&minSeq, &count)
	if err != nil {
		return 0, false, err
	}
	return minSeq, count > 0, nil
}
