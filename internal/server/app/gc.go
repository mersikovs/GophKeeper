package app

import (
	"context"
	"log/slog"
	"time"
)

const defaultGCTimeout = 30 * time.Second

func (s *Sync) startGC(ctx context.Context, userID int64) {
	timeout := s.gcTimeout
	go func() {
		gcCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		if err := s.runGC(gcCtx, userID); err != nil {
			slog.Warn("sync GC failed", "err", err)
		}
	}()
}

// runGC удаляет данные, которые больше не нужны ни одному активному устройству.
//
// Определяет минимальный change_seq среди активных устройств; если активных
// устройств нет, берёт latestSeq из состояния синхронизации. Затем удаляет
// retired blob с change_seq <= minSeq вместе с метаданными и в конце удаляет
// retired tombstone с change_seq <= minSeq. Ошибки удаления отдельных blob
// логируются и не прерывают очистку; ошибки получения состояния и финального
// удаления tombstone возвращаются наружу.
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
	for _, blobID := range blobs {
		if err := s.blobs.Delete(ctx, userID, blobID); err != nil {
			slog.Warn("failed to delete retired blob", "blob_id", blobID, "err", err)
			continue
		}
		if err := s.blobMeta.DeleteBlobMeta(ctx, userID, blobID); err != nil {
			slog.Warn("failed to delete retired blob metadata", "blob_id", blobID, "err", err)
		}
	}
	return s.store.DeleteRetiredTombstones(ctx, userID, minSeq)
}
