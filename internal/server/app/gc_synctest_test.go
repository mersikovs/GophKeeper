package app

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type gcStartEvent struct {
	ctx       context.Context
	startedAt time.Time
	deadline  time.Time
	blobID    string
}

type gcFinishEvent struct {
	err error
	at  time.Time
}

func TestSyncAckDoesNotWaitForGC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const gcTimeout = 50 * time.Millisecond
		started := make(chan gcStartEvent, 1)
		finished := make(chan gcFinishEvent, 1)
		gcDone := make(chan int64, 1)

		st := &fakeSyncStore{
			minSeq:       5,
			minOK:        true,
			retiredBlobs: []string{"blob-1"},
			tombstoneCh:  gcDone,
			deleteHook: func(gcCtx context.Context, blobID string) error {
				deadline, _ := gcCtx.Deadline()
				started <- gcStartEvent{
					ctx:       gcCtx,
					startedAt: time.Now(),
					deadline:  deadline,
					blobID:    blobID,
				}
				<-gcCtx.Done()
				err := gcCtx.Err()
				finished <- gcFinishEvent{err: err, at: time.Now()}
				return err
			},
		}
		sync := NewSync(st, st, st)
		sync.gcTimeout = gcTimeout

		ackDone := make(chan error, 1)
		go func() {
			ackDone <- sync.Ack(context.Background(), 7, "device-1", 12)
		}()
		synctest.Wait()

		select {
		case err := <-ackDone:
			if err != nil {
				t.Fatalf("Ack: %v", err)
			}
		default:
			t.Fatal("Ack blocked on GC")
		}

		select {
		case ev := <-started:
			if ev.deadline.Sub(ev.startedAt) != gcTimeout {
				t.Fatalf("GC timeout=%s, want %s", ev.deadline.Sub(ev.startedAt), gcTimeout)
			}
		default:
			t.Fatal("GC did not start")
		}

		time.Sleep(gcTimeout)
		synctest.Wait()

		select {
		case ev := <-finished:
			if !errors.Is(ev.err, context.DeadlineExceeded) {
				t.Fatalf("GC err=%v, want DeadlineExceeded", ev.err)
			}
		default:
			t.Fatal("GC did not finish")
		}
		select {
		case <-gcDone:
		default:
			t.Fatal("GC did not reach DeleteRetiredTombstones")
		}
	})
}

func TestSyncGCDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const gcTimeout = 50 * time.Millisecond
		started := make(chan gcStartEvent, 1)
		finished := make(chan gcFinishEvent, 1)
		gcDone := make(chan int64, 1)
		var finishedFlag atomic.Bool

		st := &fakeSyncStore{
			minSeq:       5,
			minOK:        true,
			retiredBlobs: []string{"blob-1"},
			tombstoneCh:  gcDone,
			deleteHook: func(gcCtx context.Context, blobID string) error {
				deadline, _ := gcCtx.Deadline()
				started <- gcStartEvent{
					ctx:       gcCtx,
					startedAt: time.Now(),
					deadline:  deadline,
					blobID:    blobID,
				}
				<-gcCtx.Done()
				err := gcCtx.Err()
				finished <- gcFinishEvent{err: err, at: time.Now()}
				finishedFlag.Store(true)
				return err
			},
		}
		sync := NewSync(st, st, st)
		sync.gcTimeout = gcTimeout

		ackDone := make(chan error, 1)
		go func() {
			ackDone <- sync.Ack(context.Background(), 7, "device-1", 12)
		}()
		synctest.Wait()

		select {
		case err := <-ackDone:
			if err != nil {
				t.Fatalf("Ack: %v", err)
			}
		default:
			t.Fatal("Ack blocked on GC")
		}

		ev := <-started
		if ev.deadline.Sub(ev.startedAt) != gcTimeout {
			t.Fatalf("GC timeout=%s, want %s", ev.deadline.Sub(ev.startedAt), gcTimeout)
		}

		time.Sleep(gcTimeout - time.Nanosecond)
		synctest.Wait()
		if err := ev.ctx.Err(); err != nil {
			t.Fatalf("GC canceled early: %v", err)
		}
		if finishedFlag.Load() {
			fe := <-finished
			t.Fatalf("GC finished early: %v", fe.err)
		}

		time.Sleep(time.Nanosecond)
		synctest.Wait()

		select {
		case fe := <-finished:
			if !errors.Is(fe.err, context.DeadlineExceeded) {
				t.Fatalf("GC err=%v, want DeadlineExceeded", fe.err)
			}
			if got := fe.at.Sub(ev.startedAt); got != gcTimeout {
				t.Fatalf("GC stopped at %s, want %s", got, gcTimeout)
			}
		default:
			t.Fatal("GC did not stop at deadline")
		}

		select {
		case <-gcDone:
		default:
			t.Fatal("GC did not reach DeleteRetiredTombstones")
		}
	})
}
