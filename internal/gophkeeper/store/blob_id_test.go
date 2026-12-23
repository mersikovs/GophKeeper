package store

import (
	"context"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestSetEntryBlobIDGuards(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	userID, err := st.CreateUser(ctx, "alice", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	otherUserID, err := st.CreateUser(ctx, "bob", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser bob: %v", err)
	}
	if _, err := st.CreateEntry(ctx, userID, domain.KindFile, "doc", []byte("payload"), nil); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	entry := firstEntry(t, st, userID)
	syncID := entry.SyncID

	cases := []struct {
		name     string
		userID   int64
		blobID   string
		revision int64
		want     bool
	}{
		{name: "stale revision", userID: userID, blobID: "blob-stale", revision: entry.Revision - 1, want: false},
		{name: "foreign user", userID: otherUserID, blobID: "blob-foreign", revision: entry.Revision, want: false},
		{name: "actual revision", userID: userID, blobID: "blob-1", revision: entry.Revision, want: true},
		{name: "blob already assigned", userID: userID, blobID: "blob-2", revision: entry.Revision, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applied, err := st.SetEntryBlobID(ctx, tc.userID, entry.ID, tc.blobID, tc.revision)
			if err != nil {
				t.Fatalf("SetEntryBlobID: %v", err)
			}
			if applied != tc.want {
				t.Fatalf("applied = %t, want %t", applied, tc.want)
			}
			got, err := st.GetEntryBySyncID(ctx, userID, syncID)
			if err != nil {
				t.Fatalf("GetEntryBySyncID: %v", err)
			}
			wantBlob := "blob-1"
			if tc.name == "stale revision" || tc.name == "foreign user" {
				wantBlob = ""
			}
			if got.BlobID != wantBlob {
				t.Fatalf("blob_id = %q, want %q", got.BlobID, wantBlob)
			}
		})
	}

	if err := st.UpdateEntry(ctx, userID, entry.ID, domain.KindFile, "doc-v2", []byte("payload-v2"), nil); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	updated := firstEntry(t, st, userID)
	if updated.BlobID != "" {
		t.Fatalf("blob_id after update = %q, want empty", updated.BlobID)
	}
	if applied, err := st.SetEntryBlobID(ctx, userID, entry.ID, "blob-old-rev", entry.Revision); err != nil || applied {
		t.Fatalf("SetEntryBlobID with old revision = %t, %v; want false, nil", applied, err)
	}
	if applied, err := st.SetEntryBlobID(ctx, userID, entry.ID, "blob-new", updated.Revision); err != nil || !applied {
		t.Fatalf("SetEntryBlobID with new revision = %t, %v; want true, nil", applied, err)
	}
	got, err := st.GetEntryBySyncID(ctx, userID, syncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if got.BlobID != "blob-new" {
		t.Fatalf("blob_id = %q, want blob-new", got.BlobID)
	}
}

func firstEntry(t *testing.T, st *Store, userID int64) domain.Entry {
	t.Helper()
	entries, err := st.ListEntries(context.Background(), userID)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	return entries[0]
}
