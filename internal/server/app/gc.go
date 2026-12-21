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
	s.deleteBlobList(ctx, userID, blobs, "retired blob")

	orphans, err := s.blobMeta.ListOrphanBlobs(ctx, userID, s.now().Add(-orphanBlobGrace))
	if err != nil {
		return err
	}
	s.deleteBlobList(ctx, userID, orphans, "orphan blob")

	return s.store.DeleteRetiredTombstones(ctx, userID, minSeq)
}

func (s *Sync) deleteBlobList(ctx context.Context, userID int64, blobIDs []string, label string) {
	for _, blobID := range blobIDs {
		if err := s.blobs.Delete(ctx, userID, blobID); err != nil {
			slog.Warn("failed to delete "+label, "blob_id", blobID, "err", err)
			continue
		}
		if err := s.blobMeta.DeleteBlobMeta(ctx, userID, blobID); err != nil {
			slog.Warn("failed to delete "+label+" metadata", "blob_id", blobID, "err", err)
		}
	}
}
