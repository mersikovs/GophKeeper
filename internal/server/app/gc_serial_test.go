package app

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
)

type serialGCStore struct {
	*fakeSyncStore

	mu        sync.Mutex
	active    int
	maxActive int
	entered   chan struct{}
	release   <-chan struct{}
}

func (s *serialGCStore) ListRetiredBlobs(ctx context.Context, userID, minSeq int64) ([]string, error) {
	s.mu.Lock()
	s.active++
	if s.active > s.maxActive {
		s.maxActive = s.active
	}
	s.mu.Unlock()

	select {
	case s.entered <- struct{}{}:
	default:
	}
	<-s.release

	s.mu.Lock()
	s.active--
	s.mu.Unlock()
	return s.fakeSyncStore.ListRetiredBlobs(ctx, userID, minSeq)
}

func (s *serialGCStore) maxConcurrent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxActive
}

func TestSyncGCSerialAck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		base := &fakeSyncStore{
			minSeq:      1,
			minOK:       true,
			tombstoneCh: make(chan int64, 2),
		}
		st := &serialGCStore{
			fakeSyncStore: base,
			entered:       make(chan struct{}, 2),
			release:       release,
		}
		syncSvc := NewSync(st, st, st)

		firstErr := syncSvc.Ack(context.Background(), 7, "device-1", 1)
		synctest.Wait()
		firstStarted := false
		select {
		case <-st.entered:
			firstStarted = true
		default:
		}

		secondErr := syncSvc.Ack(context.Background(), 7, "device-1", 2)
		synctest.Wait()

		gotMax := st.maxConcurrent()
		close(release)
		synctest.Wait()

		if firstErr != nil || secondErr != nil {
			t.Fatalf("Ack err=%v, %v", firstErr, secondErr)
		}
		if !firstStarted {
			t.Fatal("GC did not start")
		}
		if gotMax != 1 {
			t.Fatalf("concurrent GC=%d, want 1", gotMax)
		}
	})
}
