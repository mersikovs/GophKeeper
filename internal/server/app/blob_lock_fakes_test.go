package app

import (
	"context"
	"time"
)

func (f *fakeSyncStore) IsRetiredBlob(context.Context, int64, string, int64) (bool, error) {
	return true, nil
}

func (f *fakeSyncStore) IsOrphanBlob(context.Context, int64, string, time.Time) (bool, error) {
	return true, nil
}

func (f *fakeSyncStore) WithBlobLock(ctx context.Context, _ int64, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

func (f *fakeBlobBackend) IsRetiredBlob(context.Context, int64, string, int64) (bool, error) {
	return true, nil
}

func (f *fakeBlobBackend) IsOrphanBlob(context.Context, int64, string, time.Time) (bool, error) {
	return true, nil
}

func (f *fakeBlobBackend) WithBlobLock(ctx context.Context, _ int64, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}
