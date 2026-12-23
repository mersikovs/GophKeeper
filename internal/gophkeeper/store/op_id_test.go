package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestStoreEntryOpIDLifecycle(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "op-id.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	userID, err := st.CreateUser(ctx, "alice", "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	entryID, err := st.CreateEntry(ctx, userID, domain.KindText, "v1", []byte("payload-v1"), nil)
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	entries, err := st.ListEntries(ctx, userID)
	if err != nil {
		t.Fatalf("ListEntries: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries=%d, want 1", len(entries))
	}
	created := entries[0]
	if created.OpID == "" {
		t.Fatal("empty OpID after CreateEntry")
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	afterReopen, err := st.GetEntryBySyncID(ctx, userID, created.SyncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if afterReopen.OpID != created.OpID {
		t.Fatalf("OpID=%q, want %q", afterReopen.OpID, created.OpID)
	}

	if err := st.MarkSynced(ctx, userID, []domain.SyncAck{{
		SyncID:        created.SyncID,
		ServerVersion: 1,
		ChangeSeq:     1,
		LocalRevision: created.Revision,
	}}); err != nil {
		t.Fatalf("MarkSynced: %v", err)
	}
	clean, err := st.GetEntryBySyncID(ctx, userID, created.SyncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if clean.Dirty || clean.OpID != created.OpID {
		t.Fatalf("entry=%+v, want dirty=false OpID=%q", clean, created.OpID)
	}

	if err := st.UpdateEntry(ctx, userID, entryID, domain.KindText, "v2", []byte("payload-v2"), nil); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	updated, err := st.GetEntryBySyncID(ctx, userID, created.SyncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if updated.OpID == "" || updated.OpID == created.OpID {
		t.Fatalf("OpID=%q, want new non-empty", updated.OpID)
	}
	if updated.Revision != created.Revision+1 {
		t.Fatalf("revision=%d, want %d", updated.Revision, created.Revision+1)
	}

	if err := st.DeleteEntry(ctx, userID, entryID); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	deleted, err := st.GetEntryBySyncID(ctx, userID, created.SyncID)
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if deleted.OpID == "" || deleted.OpID == updated.OpID {
		t.Fatalf("OpID=%q, want new non-empty", deleted.OpID)
	}
	if !deleted.Deleted || !deleted.Dirty {
		t.Fatalf("deleted=%t dirty=%t, want true true", deleted.Deleted, deleted.Dirty)
	}

	if err := st.ApplyPulledChange(ctx, userID, domain.PulledChange{
		SyncID:        "pulled-1",
		Kind:          domain.KindText,
		Title:         "from-server",
		Payload:       []byte("payload"),
		ServerVersion: 1,
		ChangeSeq:     2,
	}); err != nil {
		t.Fatalf("ApplyPulledChange: %v", err)
	}
	pulled, err := st.GetEntryBySyncID(ctx, userID, "pulled-1")
	if err != nil {
		t.Fatalf("GetEntryBySyncID: %v", err)
	}
	if pulled.OpID != "" || pulled.Dirty {
		t.Fatalf("OpID=%q dirty=%t, want empty false", pulled.OpID, pulled.Dirty)
	}
}
