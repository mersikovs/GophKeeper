package app

import (
	"context"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestPullRemoteShortPageContinues(t *testing.T) {
	all := makeSyncRecords(5)
	const shortPageSize = 2

	var calls int
	remote := &fakeRemoteSync{
		pullFunc: func(since int64) (domain.PullPage, error) {
			calls++
			var page []domain.SyncRecord
			for _, rec := range all {
				if rec.ChangeSeq <= since {
					continue
				}
				page = append(page, rec)
				if since == 0 && len(page) == shortPageSize {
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
		},
	}
	repo := &fakeSyncRepo{}

	last, pulled, err := testSync(repo, remote).pullRemote(
		context.Background(),
		testSyncSession(testSymKey()),
		"device",
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("pullRemote: %v", err)
	}
	if pulled != len(all) || last != int64(len(all)) || len(repo.applied) != len(all) || calls != 2 {
		t.Fatalf("pulled=%d last=%d applied=%d calls=%d, want 5/5/5/2",
			pulled, last, len(repo.applied), calls)
	}
}
