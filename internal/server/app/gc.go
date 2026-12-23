package app

import (
	"context"
	"log/slog"
	"time"
)

const (
	defaultGCTimeout = 30 * time.Second
	orphanBlobGrace  = 24 * time.Hour
)

type gcRunState struct {
	pending bool
}

func (s *Sync) startGC(ctx context.Context, userID int64) {
	s.gcMu.Lock()
	if s.gcRuns == nil {
		s.gcRuns = make(map[int64]*gcRunState)
	}
	if st, ok := s.gcRuns[userID]; ok {
		st.pending = true
		s.gcMu.Unlock()
		return
	}
	st := &gcRunState{}
	s.gcRuns[userID] = st
	s.gcMu.Unlock()

	baseCtx := context.WithoutCancel(ctx)
	timeout := s.gcTimeout
	go func() {
		for {
			gcCtx, cancel := context.WithTimeout(baseCtx, timeout)
			err := s.runGC(gcCtx, userID)
			cancel()
			if err != nil {
				slog.Warn("sync GC failed", "err", err)
			}

			s.gcMu.Lock()
			if st.pending {
				st.pending = false
				s.gcMu.Unlock()
				continue
			}
			delete(s.gcRuns, userID)
			s.gcMu.Unlock()
			return
		}
	}()
}

// runGC удаляет данные, которые больше не нужны ни одному активному устройству.
//
// Определяет минимальный change_seq среди активных устройств; если активных
// устройств нет, берёт latestSeq из состояния синхронизации. Затем удаляет
// retired blob с change_seq <= minSeq вместе с метаданными, а также осиротевшие
// blob-ы (retired_at_seq = 0, не привязанные ни к одной записи и не обновлявшиеся
// дольше orphanBlobGrace) и в конце удаляет retired tombstone с change_seq <=
// minSeq. Ошибки удаления отдельных blob логируются и не прерывают очистку;
// ошибки получения состояния и списков blob-ов, а также финального удаления
// tombstone возвращаются наружу.
func (s *Sync) runGC(ctx context.Context, userID int64) error {
	minSeq, ok, err := s.store.MinActiveDeviceSeq(ctx, userID)
	if err != nil {
		return err
	}
	if !ok {
		_, _, latestSeq, _, err := s.store.GetSyncState(ctx, userID, 0)
		if err != nil {
			return err
		}
		minSeq = latestSeq
	}
	blobs, err := s.blobMeta.ListRetiredBlobs(ctx, userID, minSeq)
	if err != nil {
		return err
	}
	s.deleteBlobList(ctx, userID, blobs, "retired blob", func(ctx context.Context, blobID string) (bool, error) {
		return s.blobMeta.IsRetiredBlob(ctx, userID, blobID, minSeq)
	})

	olderThan := s.now().Add(-orphanBlobGrace)
	orphans, err := s.blobMeta.ListOrphanBlobs(ctx, userID, olderThan)
	if err != nil {
		return err
	}
	s.deleteBlobList(ctx, userID, orphans, "orphan blob", func(ctx context.Context, blobID string) (bool, error) {
		return s.blobMeta.IsOrphanBlob(ctx, userID, blobID, olderThan)
	})

	return s.store.DeleteRetiredTombstones(ctx, userID, minSeq)
}

func (s *Sync) deleteBlobList(
	ctx context.Context,
	userID int64,
	blobIDs []string,
	label string,
	stillEligible func(context.Context, string) (bool, error),
) {
	for _, blobID := range blobIDs {
		err := s.blobMeta.WithBlobLock(ctx, userID, blobID, func(lockCtx context.Context) error {
			ok, err := stillEligible(lockCtx, blobID)
			if err != nil {
				return err
			}
			if !ok {
				return nil
			}
			if err := s.blobs.Delete(lockCtx, userID, blobID); err != nil {
				slog.Warn("failed to delete "+label, "blob_id", blobID, "err", err)
				return nil
			}
			if err := s.blobMeta.DeleteBlobMeta(lockCtx, userID, blobID); err != nil {
				slog.Warn("failed to delete "+label+" metadata", "blob_id", blobID, "err", err)
			}
			return nil
		})
		if err != nil {
			slog.Warn("failed to lock "+label, "blob_id", blobID, "err", err)
		}
	}
}
