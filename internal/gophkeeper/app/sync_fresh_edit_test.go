package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/store"
)

func openSyncStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "sync-fresh-edit.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	userID, err := st.CreateUser(context.Background(), "sync-repro", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return st, userID
}

func createSyncEntry(t *testing.T, st *store.Store, userID int64, title, payload string) domain.Entry {
	t.Helper()
	ctx := context.Background()
	if _, err := st.CreateEntry(ctx, userID, domain.KindText, title, []byte(payload), nil); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	entries, err := st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no entries")
	}
	return entries[0]
}

func entryBySyncID(t *testing.T, st *store.Store, userID int64, syncID string) domain.Entry {
	t.Helper()
	entries, err := st.ListEntries(context.Background(), userID)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	for _, e := range entries {
		if e.SyncID == syncID {
			return e
		}
	}
	t.Fatalf("entry %q not found", syncID)
	return domain.Entry{}
}

func TestSyncPushFreshEditKeepsDirty(t *testing.T) {
	ctx := context.Background()
	codec := testCodec()
	symKey := testSymKey()
	st, userID := openSyncStore(t)
	entry := createSyncEntry(t, st, userID, "v1", "payload-v1")

	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			if len(changes) != 1 {
				t.Errorf("got %d changes, want 1", len(changes))
				return domain.PushResult{}, nil
			}
			if err := st.UpdateEntry(ctx, userID, entry.ID, domain.KindText, "v2", []byte("payload-v2"), nil); err != nil {
				return domain.PushResult{}, err
			}
			return domain.PushResult{Results: []domain.RecordResult{{
				RecordID:  changes[0].RecordID,
				Accepted:  true,
				Version:   1,
				ChangeSeq: 1,
			}}}, nil
		},
	}
	sess := SyncSession{UserID: userID, Token: "token", SymKey: symKey}

	if _, err := NewSync(st, remote, &fakeDeviceIDProvider{id: "device-repro"}, codec).Run(ctx, sess); err != nil {
		t.Fatalf("Sync.Run: %v", err)
	}
	after := entryBySyncID(t, st, userID, entry.SyncID)
	if after.Title != "v2" || !after.Dirty {
		t.Fatalf("title=%q dirty=%t, want v2 true", after.Title, after.Dirty)
	}
}

func TestSyncPullFreshEditKeepsLocal(t *testing.T) {
	ctx := context.Background()
	codec := testCodec()
	symKey := testSymKey()
	st, userID := openSyncStore(t)
	entry := createSyncEntry(t, st, userID, "base", "payload-base")

	if err := st.MarkSynced(ctx, userID, []domain.SyncAck{{
		SyncID:        entry.SyncID,
		ServerVersion: 1,
		ChangeSeq:     1,
		LocalRevision: entry.Revision,
	}}); err != nil {
		t.Fatalf("MarkSynced: %v", err)
	}

	serverCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:   entry.SyncID,
		Kind:     domain.KindText,
		Title:    "server",
		Payload:  []byte("payload-server"),
		Metadata: map[string]string{},
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	remote := &fakeRemoteSync{
		pullFunc: func(since int64) (domain.PullPage, error) {
			if err := st.UpdateEntry(ctx, userID, entry.ID, domain.KindText, "fresh", []byte("payload-fresh"), nil); err != nil {
				return domain.PullPage{}, err
			}
			return domain.PullPage{
				Records: []domain.SyncRecord{{
					RecordID:   entry.SyncID,
					Version:    2,
					ChangeSeq:  2,
					Ciphertext: serverCiphertext,
				}},
				NextSeq: 2,
			}, nil
		},
	}
	sess := SyncSession{UserID: userID, Token: "token", SymKey: symKey}

	if _, err := NewSync(st, remote, &fakeDeviceIDProvider{id: "device-repro"}, codec).Run(ctx, sess); err != nil {
		t.Fatalf("Sync.Run: %v", err)
	}
	after := entryBySyncID(t, st, userID, entry.SyncID)
	if after.Title != "fresh" || !after.Dirty {
		t.Fatalf("title=%q dirty=%t, want fresh true", after.Title, after.Dirty)
	}
}

func TestResolveLocalFreshEditKeepsDirty(t *testing.T) {
	ctx := context.Background()
	codec := testCodec()
	symKey := testSymKey()
	st, userID := openSyncStore(t)
	entry := createSyncEntry(t, st, userID, "local-1", "payload-1")

	serverCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:   entry.SyncID,
		Kind:     domain.KindText,
		Title:    "remote",
		Payload:  []byte("payload-remote"),
		Metadata: map[string]string{},
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	pushCalls := 0
	resolvedPushedTitle := ""
	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			pushCalls++
			if len(changes) != 1 {
				t.Errorf("got %d changes, want 1", len(changes))
				return domain.PushResult{}, nil
			}
			env, err := DecryptSyncEnvelope(codec, symKey, changes[0].RecordID, changes[0].Ciphertext)
			if err != nil {
				return domain.PushResult{}, err
			}
			if pushCalls == 1 {
				return domain.PushResult{Results: []domain.RecordResult{{
					RecordID:   changes[0].RecordID,
					Accepted:   false,
					Version:    2,
					ChangeSeq:  2,
					Ciphertext: serverCiphertext,
				}}}, nil
			}
			resolvedPushedTitle = env.Title
			return domain.PushResult{Results: []domain.RecordResult{{
				RecordID:  changes[0].RecordID,
				Accepted:  true,
				Version:   3,
				ChangeSeq: 3,
			}}}, nil
		},
	}
	sess := SyncSession{UserID: userID, Token: "token", SymKey: symKey}
	sync := NewSync(st, remote, &fakeDeviceIDProvider{id: "device-repro"}, codec)

	res, err := sync.Run(ctx, sess)
	if err != nil {
		t.Fatalf("Sync.Run: %v", err)
	}
	if len(res.Conflicts) != 1 {
		t.Fatalf("conflicts=%d, want 1", len(res.Conflicts))
	}
	conflict := res.Conflicts[0]

	if err := st.UpdateEntry(ctx, userID, entry.ID, domain.KindText, "local-2", []byte("payload-2"), nil); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}

	resolution, resolveErr := sync.ResolveLocal(ctx, sess, conflict)
	if resolveErr != nil {
		t.Fatalf("ResolveLocal: %v", resolveErr)
	}
	if resolution.Notice != ConflictNoticeLocalChanged || resolution.Updated == nil {
		t.Fatalf("notice=%v updated=%v, want local changed", resolution.Notice, resolution.Updated)
	}

	after := entryBySyncID(t, st, userID, entry.SyncID)
	if after.Title != "local-2" {
		t.Fatalf("title=%q, want local-2", after.Title)
	}
	if !after.Dirty && resolvedPushedTitle != after.Title {
		t.Fatalf("dirty=false, server received %q", resolvedPushedTitle)
	}
}
