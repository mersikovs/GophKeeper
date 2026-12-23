package postgres

import (
	"context"
	"sync"
)

type blobLockKey struct {
	userID int64
	blobID string
}

type blobLock struct {
	token chan struct{}
	refs  int
}

type blobLocker struct {
	mu    sync.Mutex
	locks map[blobLockKey]*blobLock
}

func newBlobLocker() *blobLocker {
	return &blobLocker{locks: make(map[blobLockKey]*blobLock)}
}

// lock берёт блокировку blob с учётом ctx.
func (l *blobLocker) lock(ctx context.Context, key blobLockKey) (func(), error) {
	l.mu.Lock()
	bl := l.locks[key]
	if bl == nil {
		bl = &blobLock{token: make(chan struct{}, 1)}
		bl.token <- struct{}{}
		l.locks[key] = bl
	}
	bl.refs++
	l.mu.Unlock()

	select {
	case <-bl.token:
	case <-ctx.Done():
		l.dropRef(key)
		return nil, ctx.Err()
	}

	var once sync.Once
	release := func() {
		once.Do(func() {
			bl.token <- struct{}{}
			l.dropRef(key)
		})
	}
	return release, nil
}

func (l *blobLocker) dropRef(key blobLockKey) {
	l.mu.Lock()
	defer l.mu.Unlock()
	bl := l.locks[key]
	if bl == nil {
		return
	}
	bl.refs--
	if bl.refs == 0 {
		delete(l.locks, key)
	}
}

// WithBlobLock выполняет fn под блокировкой blob.
func (s *Store) WithBlobLock(ctx context.Context, userID int64, blobID string, fn func(context.Context) error) error {
	release, err := s.blobLocks.lock(ctx, blobLockKey{userID: userID, blobID: blobID})
	if err != nil {
		return err
	}
	defer release()
	return fn(ctx)
}
