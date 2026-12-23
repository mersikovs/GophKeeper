package app

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func fakePullRemote(all []domain.SyncRecord) func(since int64) (domain.PullPage, error) {
	return func(since int64) (domain.PullPage, error) {
		var page []domain.SyncRecord
		for _, rec := range all {
			if rec.ChangeSeq <= since {
				continue
			}
			page = append(page, rec)
			if len(page) == syncPullLimit {
				break
			}
		}
		next := since
		if len(page) > 0 {
			next = page[len(page)-1].ChangeSeq
		}
		hasMore := false
		for _, rec := range all {
			if rec.ChangeSeq > next {
				hasMore = true
				break
			}
		}
		return domain.PullPage{Records: page, NextSeq: next, HasMore: hasMore}, nil
	}
}

func makeSyncRecords(n int) []domain.SyncRecord {
	out := make([]domain.SyncRecord, n)
	for i := range out {
		out[i] = domain.SyncRecord{
			RecordID:  fmt.Sprintf("r-%03d", i+1),
			ChangeSeq: int64(i + 1),
			Deleted:   true,
		}
	}
	return out
}

func TestPullRemoteFetchesAllPages(t *testing.T) {
	all := makeSyncRecords(250)
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pullFunc: fakePullRemote(all)}

	last, pulled, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
	if err != nil {
		t.Fatalf("PullRemote: %v", err)
	}
	if pulled != 250 || last != 250 {
		t.Fatalf("pulled=%d last=%d, want 250", pulled, last)
	}
	if len(repo.applied) != 250 {
		t.Fatalf("applied=%d, want 250", len(repo.applied))
	}
	wantRequested := []int64{0, 100, 200}
	if fmt.Sprint(remote.pullSinces) != fmt.Sprint(wantRequested) {
		t.Fatalf("requested=%v, want %v", remote.pullSinces, wantRequested)
	}
	wantSaved := []int64{100, 200, 250}
	if fmt.Sprint(repo.savedSeqs) != fmt.Sprint(wantSaved) {
		t.Fatalf("saved=%v, want %v", repo.savedSeqs, wantSaved)
	}
}

func TestPullRemoteExactLimitBoundary(t *testing.T) {
	all := makeSyncRecords(syncPullLimit)
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pullFunc: fakePullRemote(all)}

	last, pulled, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
	if err != nil {
		t.Fatalf("PullRemote: %v", err)
	}
	if last != syncPullLimit || pulled != syncPullLimit {
		t.Fatalf("last=%d pulled=%d, want %d", last, pulled, syncPullLimit)
	}
	wantRequested := []int64{0}
	if fmt.Sprint(remote.pullSinces) != fmt.Sprint(wantRequested) {
		t.Fatalf("requested=%v, want %v", remote.pullSinces, wantRequested)
	}
	wantSaved := []int64{syncPullLimit}
	if fmt.Sprint(repo.savedSeqs) != fmt.Sprint(wantSaved) {
		t.Fatalf("saved=%v, want %v", repo.savedSeqs, wantSaved)
	}
}

func TestPullRemoteStopsOnConflict(t *testing.T) {
	all := makeSyncRecords(syncPullLimit)
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pullFunc: fakePullRemote(all)}
	dirtyByID := map[string]domain.Entry{
		"r-051": {ID: 51, SyncID: "r-051", Title: "local"},
	}
	var conflictLocal string
	addConflict := func(local domain.Entry, _, _ int64, _ bool, _ []byte, _ string) {
		conflictLocal = local.SyncID
	}

	last, pulled, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", dirtyByID, addConflict)
	if err != nil {
		t.Fatalf("PullRemote: %v", err)
	}
	if pulled != 50 || last != 50 {
		t.Fatalf("pulled=%d last=%d, want 50", pulled, last)
	}
	if conflictLocal != "r-051" {
		t.Fatalf("conflict local = %q, want r-051", conflictLocal)
	}
	if len(repo.applied) != 50 {
		t.Fatalf("applied=%d, want 50", len(repo.applied))
	}
	if fmt.Sprint(repo.savedSeqs) != "[50]" {
		t.Fatalf("saved=%v, want [50]", repo.savedSeqs)
	}
	if fmt.Sprint(remote.pullSinces) != "[0]" {
		t.Fatalf("requested=%v, want [0]", remote.pullSinces)
	}
}

func TestPullRemoteNoProgressGuard(t *testing.T) {
	fetched := 0
	remote := &fakeRemoteSync{pullFunc: func(since int64) (domain.PullPage, error) {
		fetched++
		page := make([]domain.SyncRecord, syncPullLimit)
		for i := range page {
			page[i] = domain.SyncRecord{ChangeSeq: int64(i + 1)}
		}
		return domain.PullPage{Records: page, NextSeq: since, HasMore: true}, nil
	}}
	repo := &fakeSyncRepo{}

	last, pulled, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
	if err != nil {
		t.Fatalf("PullRemote: %v", err)
	}
	if fetched != 1 {
		t.Fatalf("fetched=%d, want 1", fetched)
	}
	if last != 0 || pulled != 0 {
		t.Fatalf("last=%d pulled=%d, want 0", last, pulled)
	}
}

func TestPullRemoteErrors(t *testing.T) {
	t.Run("get sync state error", func(t *testing.T) {
		repo := &fakeSyncRepo{stateErr: errors.New("state failed")}
		remote := &fakeRemoteSync{}
		_, _, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
		if err == nil || err.Error() != "state failed" {
			t.Fatalf("err = %v, want state failed", err)
		}
		if len(remote.pullSinces) != 0 {
			t.Fatal("Pull should not be called when state load fails")
		}
	})

	t.Run("pull error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{pullErr: errors.New("pull failed")}
		_, _, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
		if err == nil || err.Error() != "pull failed" {
			t.Fatalf("err = %v, want pull failed", err)
		}
	})

	t.Run("save cursor error", func(t *testing.T) {
		repo := &fakeSyncRepo{setSeqErr: errors.New("save failed")}
		remote := &fakeRemoteSync{pullFunc: fakePullRemote(makeSyncRecords(1))}
		last, pulled, err := testSync(repo, remote).pullRemote(context.Background(), testSyncSession(testSymKey()), "device", nil, nil)
		if err == nil || err.Error() != "save failed" {
			t.Fatalf("err = %v, want save failed", err)
		}
		if last != 1 || pulled != 1 {
			t.Fatalf("last=%d pulled=%d, want 1/1", last, pulled)
		}
	})
}
