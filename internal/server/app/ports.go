package app

import (
	"context"
	"io"
	"time"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// SyncStore — порт хранилища, необходимый прикладному слою синхронизации.
type SyncStore interface {
	EnsureDevice(ctx context.Context, userID int64, deviceID string, now time.Time) error
	PushChanges(ctx context.Context, userID int64, changes []domain.Change) ([]domain.PushResult, error)
	PullChanges(ctx context.Context, userID, sinceSeq int64, limit int, maxBytes int) (domain.PullPage, error)
	AckDevice(ctx context.Context, userID int64, deviceID string, appliedSeq int64) error
	GetSyncState(ctx context.Context, userID, sinceSeq int64) (active, total, latestSeq, changesSince int64, err error)
	MinActiveDeviceSeq(ctx context.Context, userID int64) (int64, bool, error)
	RevokeDevice(ctx context.Context, userID int64, deviceID string, now time.Time) error
	ListDevices(ctx context.Context, userID int64) ([]domain.Device, error)
	DeleteRetiredTombstones(ctx context.Context, userID, minSeq int64) error
}

// BlobMetaStore — порт метаданных файлов.
type BlobMetaStore interface {
	SaveBlob(ctx context.Context, userID int64, blobID string, size int64) error
	GetBlobSize(ctx context.Context, userID int64, blobID string) (int64, error)
	DeleteBlobMeta(ctx context.Context, userID int64, blobID string) error
	ListRetiredBlobs(ctx context.Context, userID, minSeq int64) ([]string, error)
	ListOrphanBlobs(ctx context.Context, userID int64, olderThan time.Time) ([]string, error)
	IsRetiredBlob(ctx context.Context, userID int64, blobID string, minSeq int64) (bool, error)
	IsOrphanBlob(ctx context.Context, userID int64, blobID string, olderThan time.Time) (bool, error)
	WithBlobLock(ctx context.Context, userID int64, blobID string, fn func(context.Context) error) error
}

// BlobDeleter — минимальный порт удаления blob, нужный для GC.
type BlobDeleter interface {
	Delete(ctx context.Context, userID int64, blobID string) error
}

// BlobStore — порт объектного хранилища файлов: загрузка, чтение и удаление.
type BlobStore interface {
	BlobDeleter
	Put(ctx context.Context, userID int64, blobID string, r io.Reader, size int64) error
	Get(ctx context.Context, userID int64, blobID string, offset, size int64) (io.ReadCloser, error)
}
