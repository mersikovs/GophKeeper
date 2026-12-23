package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStoreUserRepo(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	id, err := st.CreateUser(ctx, "alice", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if id == 0 {
		t.Fatal("CreateUser returned zero id")
	}

	user, err := st.GetUserByLogin(ctx, "alice")
	if err != nil {
		t.Fatalf("GetUserByLogin: %v", err)
	}
	if user.ID != id || user.Login != "alice" || user.KDFSalt != "salt" || user.ProtectedSymKey != "protected" {
		t.Fatalf("unexpected user: %+v", user)
	}
	if _, err := st.GetUserByLogin(ctx, "missing"); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("missing user err = %v, want ErrUserNotFound", err)
	}

	if err := st.UpdateUserCredentials(ctx, id, "new-salt", "new-protected"); err != nil {
		t.Fatalf("UpdateUserCredentials: %v", err)
	}
	user, err = st.GetUserByLogin(ctx, "alice")
	if err != nil {
		t.Fatalf("GetUserByLogin after update: %v", err)
	}
	if user.KDFSalt != "new-salt" || user.ProtectedSymKey != "new-protected" {
		t.Fatalf("unexpected updated user: %+v", user)
	}
	if err := st.UpdateUserCredentials(ctx, 9999, "salt", "protected"); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("UpdateUserCredentials missing err = %v, want ErrUserNotFound", err)
	}

	if err := st.SetServerUserID(ctx, id, 77); err != nil {
		t.Fatalf("SetServerUserID: %v", err)
	}
	users, err := st.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	if len(users) != 1 || users[0].ServerUserID != 77 {
		t.Fatalf("unexpected users after SetServerUserID: %+v", users)
	}
}

func TestStoreOpenIdempotentAndForeignKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open first: %v", err)
	}
	ctx := context.Background()
	userID, err := st.CreateUser(ctx, "alice", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := st.CreateEntry(ctx, userID, domain.KindText, "title", []byte("payload"), nil); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	if err := st.AddActivity(ctx, userID, domain.ActionEntryCreated, domain.KindText); err != nil {
		t.Fatalf("AddActivity: %v", err)
	}
	if err := st.SetLastPulledSeq(ctx, userID, 1); err != nil {
		t.Fatalf("SetLastPulledSeq: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatalf("Open second: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if _, err := st.GetUserByLogin(ctx, "alice"); err != nil {
		t.Fatalf("GetUserByLogin after reopen: %v", err)
	}

	var foreignKeys int
	if err := st.db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if foreignKeys != 1 {
		t.Fatalf("PRAGMA foreign_keys = %d, want 1", foreignKeys)
	}

	if _, err := st.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	var entriesCount, activityCount, syncCount int
	if err := st.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM entries),
		(SELECT COUNT(*) FROM activity_log),
		(SELECT COUNT(*) FROM sync_state)`).Scan(&entriesCount, &activityCount, &syncCount); err != nil {
		t.Fatalf("count after cascade: %v", err)
	}
	if entriesCount != 0 || activityCount != 0 || syncCount != 0 {
		t.Fatalf("after cascade entries=%d activity=%d sync_state=%d, want 0", entriesCount, activityCount, syncCount)
	}
}

func TestStoreEntryAndSyncRepo(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()
	userID, err := st.CreateUser(ctx, "alice", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	has, err := st.HasEntries(ctx, userID)
	if err != nil {
		t.Fatalf("HasEntries empty: %v", err)
	}
	if has {
		t.Fatal("HasEntries = true for new user")
	}
	entryID, err := st.CreateEntry(ctx, userID, domain.KindText, "title", []byte("payload"), map[string]string{"env": "prod"})
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	has, err = st.HasEntries(ctx, userID)
	if err != nil {
		t.Fatalf("HasEntries after create: %v", err)
	}
	if !has {
		t.Fatal("HasEntries = false after creating entry")
	}
	entries, err := st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	entry := entries[0]
	if entry.ID != entryID || entry.Kind != domain.KindText || entry.Title != "title" ||
		string(entry.Payload) != "payload" || entry.Metadata["env"] != "prod" ||
		entry.SyncID == "" || !entry.Dirty || entry.Deleted {
		t.Fatalf("unexpected created entry: %+v", entry)
	}
	dirty, err := st.ListDirtyEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListDirtyEntries: %v", err)
	}
	if len(dirty) != 1 || dirty[0].ID != entryID {
		t.Fatalf("unexpected dirty entries: %+v", dirty)
	}

	if err := st.UpdateEntry(ctx, userID, entryID, domain.KindCard, "new-title", []byte("new-payload"), map[string]string{"k": "v"}); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	updated, err := st.GetEntryBySyncID(ctx, userID, entry.SyncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID after update: %v", err)
	}
	applied, err := st.SetEntryBlobID(ctx, userID, entryID, "blob-1", updated.Revision)
	if err != nil {
		t.Fatalf("SetEntryBlobID: %v", err)
	}
	if !applied {
		t.Fatal("SetEntryBlobID did not apply for actual revision and empty blob_id")
	}
	entries, err = st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries after update: %v", err)
	}
	entry = entries[0]
	if entry.Kind != domain.KindCard || entry.Title != "new-title" || string(entry.Payload) != "new-payload" ||
		entry.Metadata["k"] != "v" || entry.BlobID != "blob-1" || !entry.Dirty {
		t.Fatalf("unexpected updated entry: %+v", entry)
	}

	if err := st.MarkSynced(ctx, userID, []domain.SyncAck{{
		SyncID:        entry.SyncID,
		ServerVersion: 2,
		ChangeSeq:     10,
		LocalRevision: entry.Revision,
	}}); err != nil {
		t.Fatalf("MarkSynced: %v", err)
	}
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListDirtyEntries after MarkSynced: %v", err)
	}
	if len(dirty) != 0 {
		t.Fatalf("dirty entries after MarkSynced = %d, want 0", len(dirty))
	}
	stats, err := st.GetLocalSyncStats(ctx, userID)
	if err != nil {
		t.Fatalf("GetLocalSyncStats: %v", err)
	}
	if stats != (domain.LocalSyncStats{Active: 1, Clean: 1, Dirty: 0}) {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	remoteID := "remote-1"
	change := domain.PulledChange{
		SyncID:        remoteID,
		Kind:          domain.KindFile,
		Title:         "remote",
		Payload:       []byte("remote-payload"),
		Metadata:      map[string]string{"src": "server"},
		ServerVersion: 3,
		ChangeSeq:     20,
		BlobID:        "blob-r",
	}
	if err := st.ApplyPulledChange(ctx, userID, change); err != nil {
		t.Fatalf("ApplyPulledChange insert: %v", err)
	}
	change.Title = "remote-updated"
	change.ServerVersion = 4
	change.ChangeSeq = 21
	if err := st.ApplyPulledChange(ctx, userID, change); err != nil {
		t.Fatalf("ApplyPulledChange update: %v", err)
	}
	entries, err = st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries after pull: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries after pull = %d, want 2", len(entries))
	}
	var remote domain.Entry
	for _, e := range entries {
		if e.SyncID == remoteID {
			remote = e
		}
	}
	if remote.Title != "remote-updated" || remote.Kind != domain.KindFile || remote.ServerVersion != 4 ||
		remote.ChangeSeq != 21 || remote.BlobID != "blob-r" || remote.Dirty || remote.Deleted {
		t.Fatalf("unexpected pulled entry: %+v", remote)
	}

	if err := st.DeleteEntry(ctx, userID, entryID); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	has, err = st.HasEntries(ctx, userID)
	if err != nil {
		t.Fatalf("HasEntries after delete: %v", err)
	}
	if !has {
		t.Fatal("HasEntries = false after deleting entry with local tombstone")
	}
	entries, err = st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries after delete: %v", err)
	}
	if len(entries) != 1 || entries[0].SyncID != remoteID {
		t.Fatalf("unexpected entries after delete: %+v", entries)
	}
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListDirtyEntries after delete: %v", err)
	}
	if len(dirty) != 1 || dirty[0].ID != entryID || !dirty[0].Deleted {
		t.Fatalf("unexpected dirty entries after delete: %+v", dirty)
	}

	state, err := st.GetSyncState(ctx, userID)
	if err != nil {
		t.Fatalf("GetSyncState initial: %v", err)
	}
	if state.LastPulledSeq != 0 {
		t.Fatalf("initial LastPulledSeq = %d, want 0", state.LastPulledSeq)
	}
	if err := st.SetLastPulledSeq(ctx, userID, 25); err != nil {
		t.Fatalf("SetLastPulledSeq: %v", err)
	}
	if err := st.SetLastPulledSeq(ctx, userID, 10); err != nil {
		t.Fatalf("SetLastPulledSeq lower: %v", err)
	}
	state, err = st.GetSyncState(ctx, userID)
	if err != nil {
		t.Fatalf("GetSyncState: %v", err)
	}
	if state.LastPulledSeq != 25 || state.LastSyncAt == "" {
		t.Fatalf("unexpected sync state: %+v", state)
	}

	if err := st.UpdateEntry(ctx, userID, 9999, domain.KindText, "x", nil, nil); !errors.Is(err, domain.ErrEntryNotFound) {
		t.Fatalf("UpdateEntry missing err = %v, want ErrEntryNotFound", err)
	}
	if err := st.DeleteEntry(ctx, userID, 9999); !errors.Is(err, domain.ErrEntryNotFound) {
		t.Fatalf("DeleteEntry missing err = %v, want ErrEntryNotFound", err)
	}
}
