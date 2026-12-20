package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func makeTextEntries(n int) []domain.Entry {
	out := make([]domain.Entry, n)
	for i := range out {
		out[i] = domain.Entry{
			Kind:          domain.KindText,
			Title:         fmt.Sprintf("title-%03d", i),
			SyncID:        fmt.Sprintf("sync-%03d", i),
			ServerVersion: int64(i),
		}
	}
	return out
}

func TestBuildBatchCountLimit(t *testing.T) {
	entries := makeTextEntries(105)
	symKey := testSymKey()
	s := NewSync(nil, nil, nil, testCodec())
	sess := SyncSession{SymKey: symKey}

	changes, batchEntries, next, err := s.buildBatch(sess, entries, 0)
	if err != nil {
		t.Fatalf("buildBatch: %v", err)
	}
	if len(changes) != syncPushBatchSize || len(batchEntries) != syncPushBatchSize || next != syncPushBatchSize {
		t.Fatalf("changes=%d batchEntries=%d next=%d, want %d", len(changes), len(batchEntries), next, syncPushBatchSize)
	}
	if changes[0].RecordID != "sync-000" || changes[0].BaseVersion != 0 || len(changes[0].Ciphertext) == 0 {
		t.Fatalf("unexpected first change: %+v", changes[0])
	}
	if changes[0].Deleted || changes[0].BlobID != "" {
		t.Fatalf("unexpected first change flags: %+v", changes[0])
	}

	changes2, batchEntries2, next2, err := s.buildBatch(sess, entries, next)
	if err != nil {
		t.Fatalf("buildBatch second: %v", err)
	}
	if len(changes2) != 5 || len(batchEntries2) != 5 || next2 != 105 {
		t.Fatalf("second batch: changes=%d entries=%d next=%d, want 5/5/105", len(changes2), len(batchEntries2), next2)
	}
	if changes2[0].RecordID != "sync-100" {
		t.Fatalf("second batch starts with %q, want sync-100", changes2[0].RecordID)
	}
}

func TestBuildBatchDeleted(t *testing.T) {
	entries := []domain.Entry{{
		SyncID:        "deleted-1",
		ServerVersion: 4,
		Deleted:       true,
		BlobID:        "ignored-blob",
	}}
	s := NewSync(nil, nil, nil, testCodec())
	changes, batchEntries, next, err := s.buildBatch(testSyncSession(testSymKey()), entries, 0)
	if err != nil {
		t.Fatalf("buildBatch: %v", err)
	}
	if len(changes) != 1 || len(batchEntries) != 1 || next != 1 {
		t.Fatalf("unexpected batch size: changes=%d entries=%d next=%d", len(changes), len(batchEntries), next)
	}
	got := changes[0]
	if got.RecordID != "deleted-1" || got.BaseVersion != 4 || !got.Deleted ||
		got.Ciphertext != nil || got.BlobID != "" {
		t.Fatalf("unexpected deleted change: %+v", got)
	}
}

func TestBuildBatchBytesLimit(t *testing.T) {
	symKey := testSymKey()
	payload := bytes.Repeat([]byte("a"), syncPushBatchBytes/2+1024)
	entries := []domain.Entry{
		{Kind: domain.KindText, Title: "big-1", SyncID: "s1", Payload: payload},
		{Kind: domain.KindText, Title: "big-2", SyncID: "s2", Payload: payload},
	}
	s := NewSync(nil, nil, nil, testCodec())
	sess := SyncSession{SymKey: symKey}
	changes, batchEntries, next, err := s.buildBatch(sess, entries, 0)
	if err != nil {
		t.Fatalf("buildBatch: %v", err)
	}
	if len(changes) != 1 || len(batchEntries) != 1 || next != 1 {
		t.Fatalf("changes=%d entries=%d next=%d, want single-entry batch", len(changes), len(batchEntries), next)
	}
	changes2, _, next2, err := s.buildBatch(sess, entries, next)
	if err != nil {
		t.Fatalf("buildBatch second: %v", err)
	}
	if len(changes2) != 1 || next2 != 2 {
		t.Fatalf("second batch changes=%d next=%d, want 1/2", len(changes2), next2)
	}
}

func TestBuildBatchErrors(t *testing.T) {
	t.Run("too large record", func(t *testing.T) {
		entries := []domain.Entry{{
			Kind:    domain.KindText,
			Title:   "big",
			SyncID:  "s1",
			Payload: bytes.Repeat([]byte("a"), syncMaxCiphertext+1),
		}}
		s := NewSync(nil, nil, nil, testCodec())
		_, _, _, err := s.buildBatch(testSyncSession(testSymKey()), entries, 0)
		if err == nil || !strings.Contains(err.Error(), "запись \"big\" слишком большая для синхронизации") {
			t.Fatalf("err = %v, want too large error", err)
		}
	})

	t.Run("encryption error", func(t *testing.T) {
		entries := makeTextEntries(1)
		s := NewSync(nil, nil, nil, testCodec())
		_, _, _, err := s.buildBatch(SyncSession{SymKey: []byte{1, 2, 3}}, entries, 0)
		if err == nil {
			t.Fatal("expected encryption error")
		}
	})
}

func TestPushBatchAcceptedAndConflict(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{
				{RecordID: "a", Accepted: true, Version: 3, ChangeSeq: 30},
				{RecordID: "b", Accepted: false, Version: 4, ChangeSeq: 40, Deleted: true, Ciphertext: []byte("remote"), BlobID: "blob-r"},
				{RecordID: "unknown", Accepted: true, Version: 9},
			}}, nil
		},
	}
	batchEntries := []domain.Entry{
		{ID: 1, SyncID: "a", Title: "A"},
		{ID: 2, SyncID: "b", Title: "B"},
	}
	changes := []domain.RecordChange{{RecordID: "a"}, {RecordID: "b"}}
	type conflictCall struct {
		local   domain.Entry
		version int64
		seq     int64
		deleted bool
		cipher  string
		blobID  string
	}
	var conflicts []conflictCall
	addConflict := func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string) {
		conflicts = append(conflicts, conflictCall{local, version, seq, deleted, string(ciphertext), blobID})
	}

	sent, err := testSync(repo, remote).pushBatch(context.Background(), testSyncSession(testSymKey()), "device", batchEntries, changes, addConflict)
	if err != nil {
		t.Fatalf("pushBatch: %v", err)
	}
	if sent != 1 {
		t.Fatalf("sent = %d, want 1", sent)
	}
	if repo.markCalls != 1 || repo.markUser != 7 || len(repo.marked[0]) != 1 {
		t.Fatal("MarkSynced was not called with one ack")
	}
	ack := repo.marked[0][0]
	if ack.SyncID != "a" || ack.ServerVersion != 3 || ack.ChangeSeq != 30 {
		t.Fatalf("unexpected ack: %+v", ack)
	}
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1", len(conflicts))
	}
	got := conflicts[0]
	if got.local.SyncID != "b" || got.version != 4 || got.seq != 40 || !got.deleted || got.cipher != "remote" || got.blobID != "blob-r" {
		t.Fatalf("unexpected conflict: %+v", got)
	}
}

func TestPushBatchAllConflictsNoMarkSynced(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{
		pushFunc: func([]domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{
				{RecordID: "a", Accepted: false, Version: 2, ChangeSeq: 20},
			}}, nil
		},
	}
	batchEntries := []domain.Entry{{ID: 1, SyncID: "a", Title: "A"}}
	changes := []domain.RecordChange{{RecordID: "a"}}
	var conflicts int
	addConflict := func(domain.Entry, int64, int64, bool, []byte, string) {
		conflicts++
	}

	sent, err := testSync(repo, remote).pushBatch(context.Background(), testSyncSession(testSymKey()), "device", batchEntries, changes, addConflict)
	if err != nil {
		t.Fatalf("pushBatch: %v", err)
	}
	if sent != 0 || conflicts != 1 {
		t.Fatalf("sent=%d conflicts=%d, want 0/1", sent, conflicts)
	}
	if repo.markCalls != 0 {
		t.Fatal("MarkSynced should not be called without accepted changes")
	}
}

func TestPushBatchErrors(t *testing.T) {
	batchEntries := []domain.Entry{{ID: 1, SyncID: "a", Title: "A"}}
	changes := []domain.RecordChange{{RecordID: "a"}}
	addConflict := func(domain.Entry, int64, int64, bool, []byte, string) {}

	t.Run("push error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{pushErr: errors.New("push failed")}
		_, err := testSync(repo, remote).pushBatch(context.Background(), testSyncSession(testSymKey()), "device", batchEntries, changes, addConflict)
		if err == nil || err.Error() != "push failed" {
			t.Fatalf("err = %v, want push failed", err)
		}
		if repo.markCalls != 0 {
			t.Fatal("MarkSynced should not be called on push error")
		}
	})

	t.Run("mark synced error", func(t *testing.T) {
		repo := &fakeSyncRepo{markErr: errors.New("mark failed")}
		remote := &fakeRemoteSync{
			pushFunc: func([]domain.RecordChange) (domain.PushResult, error) {
				return domain.PushResult{Results: []domain.RecordResult{
					{RecordID: "a", Accepted: true, Version: 1, ChangeSeq: 1},
				}}, nil
			},
		}
		_, err := testSync(repo, remote).pushBatch(context.Background(), testSyncSession(testSymKey()), "device", batchEntries, changes, addConflict)
		if err == nil || err.Error() != "mark failed" {
			t.Fatalf("err = %v, want mark failed", err)
		}
	})
}

func TestPushDirtyBatches(t *testing.T) {
	entries := makeTextEntries(105)
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			results := make([]domain.RecordResult, len(changes))
			for i, ch := range changes {
				results[i] = domain.RecordResult{
					RecordID:  ch.RecordID,
					Accepted:  true,
					Version:   1,
					ChangeSeq: int64(i + 1),
				}
			}
			return domain.PushResult{Results: results}, nil
		},
	}

	sent, err := testSync(repo, remote).pushDirty(
		context.Background(),
		testSyncSession(testSymKey()),
		"device",
		entries,
		func(domain.Entry, int64, int64, bool, []byte, string) {},
	)
	if err != nil {
		t.Fatalf("pushDirty: %v", err)
	}
	if sent != 105 {
		t.Fatalf("sent = %d, want 105", sent)
	}
	if remote.pushCalls != 2 || len(remote.pushSizes) != 2 || remote.pushSizes[0] != 100 || remote.pushSizes[1] != 5 {
		t.Fatalf("push calls=%d sizes=%v, want 2 calls [100 5]", remote.pushCalls, remote.pushSizes)
	}
	if repo.markCalls != 2 {
		t.Fatalf("MarkSynced calls = %d, want 2", repo.markCalls)
	}
}

func acceptedBatch(changes []domain.RecordChange) domain.PushResult {
	results := make([]domain.RecordResult, len(changes))
	for i, ch := range changes {
		results[i] = domain.RecordResult{
			RecordID:  ch.RecordID,
			Accepted:  true,
			Version:   1,
			ChangeSeq: int64(i + 1),
		}
	}
	return domain.PushResult{Results: results}
}

func TestPushDirtyErrors(t *testing.T) {
	pushErr := errors.New("push failed")
	markErr := errors.New("mark failed")

	tests := []struct {
		name          string
		dirty         []domain.Entry
		setup         func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync) context.Context
		wantSent      int
		wantErr       error
		wantErrSubstr string
		wantPushCalls int
		wantMarkCalls int
	}{
		{
			name:  "canceled before start",
			dirty: makeTextEntries(1),
			setup: func(t *testing.T, _ *fakeSyncRepo, _ *fakeRemoteSync) context.Context {
				t.Helper()
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
		},
		{
			name:  "canceled between batches",
			dirty: makeTextEntries(105),
			setup: func(t *testing.T, _ *fakeSyncRepo, remote *fakeRemoteSync) context.Context {
				t.Helper()
				ctx, cancel := context.WithCancel(context.Background())
				remote.pushFunc = func(changes []domain.RecordChange) (domain.PushResult, error) {
					cancel()
					return acceptedBatch(changes), nil
				}
				return ctx
			},
			wantSent:      100,
			wantErr:       context.Canceled,
			wantPushCalls: 1,
			wantMarkCalls: 1,
		},
		{
			name: "build batch error",
			dirty: []domain.Entry{{
				Kind:    domain.KindText,
				Title:   "big",
				SyncID:  "s1",
				Payload: bytes.Repeat([]byte("a"), syncMaxCiphertext+1),
			}},
			wantErrSubstr: "слишком большая для синхронизации",
		},
		{
			name:  "push error",
			dirty: makeTextEntries(1),
			setup: func(t *testing.T, _ *fakeSyncRepo, remote *fakeRemoteSync) context.Context {
				t.Helper()
				remote.pushErr = pushErr
				return context.Background()
			},
			wantErr:       pushErr,
			wantPushCalls: 1,
		},
		{
			name:  "mark synced error",
			dirty: makeTextEntries(1),
			setup: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync) context.Context {
				t.Helper()
				repo.markErr = markErr
				remote.pushFunc = func(changes []domain.RecordChange) (domain.PushResult, error) {
					return acceptedBatch(changes), nil
				}
				return context.Background()
			},
			wantSent:      0,
			wantErr:       markErr,
			wantPushCalls: 1,
			wantMarkCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeSyncRepo{}
			remote := &fakeRemoteSync{}
			ctx := context.Background()
			if tt.setup != nil {
				ctx = tt.setup(t, repo, remote)
			}

			sent, err := testSync(repo, remote).pushDirty(ctx, testSyncSession(testSymKey()), "device", tt.dirty, nil)
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErrSubstr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr)) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
			if tt.wantErr == nil && tt.wantErrSubstr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if sent != tt.wantSent {
				t.Fatalf("sent = %d, want %d", sent, tt.wantSent)
			}
			if remote.pushCalls != tt.wantPushCalls {
				t.Fatalf("pushCalls = %d, want %d", remote.pushCalls, tt.wantPushCalls)
			}
			if repo.markCalls != tt.wantMarkCalls {
				t.Fatalf("markCalls = %d, want %d", repo.markCalls, tt.wantMarkCalls)
			}
		})
	}
}

func TestPushDirtyEmpty(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}

	sent, err := testSync(repo, remote).pushDirty(
		context.Background(),
		testSyncSession(testSymKey()),
		"device",
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("pushDirty: %v", err)
	}
	if sent != 0 {
		t.Fatalf("sent = %d, want 0", sent)
	}
	if remote.pushCalls != 0 || repo.markCalls != 0 {
		t.Fatalf("unexpected calls: push=%d mark=%d", remote.pushCalls, repo.markCalls)
	}
}

func TestPushDirtyConflicts(t *testing.T) {
	type conflictCall struct {
		local      domain.Entry
		version    int64
		seq        int64
		deleted    bool
		ciphertext string
		blobID     string
	}

	tests := []struct {
		name        string
		useCallback bool
		wantCalls   int
	}{
		{name: "nil callback", useCallback: false, wantCalls: 0},
		{name: "callback receives conflict", useCallback: true, wantCalls: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeSyncRepo{}
			remote := &fakeRemoteSync{
				pushFunc: func([]domain.RecordChange) (domain.PushResult, error) {
					return domain.PushResult{Results: []domain.RecordResult{{
						RecordID:   "sync-000",
						Accepted:   false,
						Version:    7,
						ChangeSeq:  9,
						Deleted:    true,
						Ciphertext: []byte("remote"),
						BlobID:     "blob-r",
					}}}, nil
				},
			}

			var got conflictCall
			var calls int
			var addConflict func(domain.Entry, int64, int64, bool, []byte, string)
			if tt.useCallback {
				addConflict = func(local domain.Entry, version, seq int64, deleted bool, ciphertext []byte, blobID string) {
					calls++
					got = conflictCall{
						local:      local,
						version:    version,
						seq:        seq,
						deleted:    deleted,
						ciphertext: string(ciphertext),
						blobID:     blobID,
					}
				}
			}

			dirty := makeTextEntries(1)
			sent, err := testSync(repo, remote).pushDirty(
				context.Background(),
				testSyncSession(testSymKey()),
				"device",
				dirty,
				addConflict,
			)
			if err != nil {
				t.Fatalf("pushDirty: %v", err)
			}
			if sent != 0 {
				t.Fatalf("sent = %d, want 0", sent)
			}
			if calls != tt.wantCalls {
				t.Fatalf("conflict calls = %d, want %d", calls, tt.wantCalls)
			}
			if repo.markCalls != 0 {
				t.Fatal("MarkSynced should not be called for rejected records")
			}
			if tt.useCallback {
				if got.local.SyncID != "sync-000" || got.version != 7 || got.seq != 9 ||
					!got.deleted || got.ciphertext != "remote" || got.blobID != "blob-r" {
					t.Fatalf("unexpected conflict: %+v", got)
				}
			}
		})
	}
}
