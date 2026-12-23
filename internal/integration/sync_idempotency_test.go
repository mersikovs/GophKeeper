package integration

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/protocodec"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/store"
	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

type staticDeviceIDProvider struct {
	id string
}

func (p staticDeviceIDProvider) EnsureDeviceID(int64) (string, error) {
	return p.id, nil
}

type flakyMarkSyncedRepo struct {
	*store.Store
	failRemaining int
}

var _ app.SyncRepo = (*flakyMarkSyncedRepo)(nil)

func (r *flakyMarkSyncedRepo) MarkSynced(ctx context.Context, userID int64, acks []domain.SyncAck) error {
	if r.failRemaining > 0 {
		r.failRemaining--
		return errors.New("simulated MarkSynced failure")
	}
	return r.Store.MarkSynced(ctx, userID, acks)
}

func idempotencySymKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

func openLocalStoreAt(t *testing.T, path string) *store.Store {
	t.Helper()
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	return st
}

func createLocalUser(t *testing.T, st *store.Store, login string) int64 {
	t.Helper()
	userID, err := st.CreateUser(context.Background(), login, "salt", "protected")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	return userID
}

func registerIdempotencyUser(t *testing.T, client *grpcclient.Client) string {
	t.Helper()
	token, _, err := client.Register(context.Background(), unique("idempotency"), "correct horse battery staple")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return token
}

func activeEntryBySyncID(t *testing.T, st *store.Store, userID int64, syncID string) domain.Entry {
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

func newLocalSync(repo app.SyncRepo, client *grpcclient.Client, deviceID string) *app.Sync {
	return app.NewSync(repo, client, staticDeviceIDProvider{id: deviceID}, protocodec.Codec{})
}

func TestSyncRetryMarkSyncedCreate(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token := registerIdempotencyUser(t, client)
	symKey := idempotencySymKey()
	dbPath := filepath.Join(t.TempDir(), "retry-after-mark-synced.db")
	st := openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })
	userID := createLocalUser(t, st, "local-retry-create")
	if _, err := st.CreateEntry(ctx, userID, domain.KindText, "v1", []byte("payload-v1"), nil); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	active, err := st.ListEntries(ctx, userID)
	if err != nil || len(active) != 1 {
		t.Fatalf("entries=%d err=%v, want 1", len(active), err)
	}
	syncID := active[0].SyncID
	deviceID := unique("device-retry-create")
	session := app.SyncSession{UserID: userID, Token: token, SymKey: symKey}

	firstRes, firstErr := newLocalSync(&flakyMarkSyncedRepo{Store: st, failRemaining: 1}, client, deviceID).Run(ctx, session)
	if firstErr == nil {
		t.Fatalf("Run=%+v, want MarkSynced error", firstRes)
	}
	page, state := serverState(t, ctx, client, token, deviceID)
	if len(page.Records) != 1 {
		t.Fatalf("server records=%d, want 1", len(page.Records))
	}
	firstRecord := page.Records[0]
	if firstRecord.RecordID != syncID || firstRecord.Version != 1 || firstRecord.Deleted {
		t.Fatalf("server record=%+v", firstRecord)
	}
	firstSeq := firstRecord.ChangeSeq
	if state.LatestChangeSeq != firstSeq {
		t.Fatalf("latest_seq=%d, want %d", state.LatestChangeSeq, firstSeq)
	}
	dirty, err := st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 1 {
		t.Fatalf("dirty=%d err=%v, want 1", len(dirty), err)
	}
	if !dirty[0].Dirty || dirty[0].ServerVersion != 0 || dirty[0].ChangeSeq != 0 {
		t.Fatalf("local dirty entry=%+v", dirty[0])
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st = openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 1 || !dirty[0].Dirty || dirty[0].ServerVersion != 0 {
		t.Fatalf("dirty after reopen=%+v err=%v", dirty, err)
	}

	secondRes, secondErr := newLocalSync(&flakyMarkSyncedRepo{Store: st}, client, deviceID).Run(ctx, session)
	if secondErr != nil {
		t.Fatalf("Run: %v", secondErr)
	}
	if secondRes.Notice != app.SyncNoticeComplete || len(secondRes.Conflicts) != 0 {
		t.Fatalf("result=%+v, want complete", secondRes)
	}
	page, state = serverState(t, ctx, client, token, deviceID)
	if len(page.Records) != 1 {
		t.Fatalf("server records=%d, want 1", len(page.Records))
	}
	retried := page.Records[0]
	if retried.Version != firstRecord.Version || retried.ChangeSeq != firstSeq || state.LatestChangeSeq != firstSeq {
		t.Fatalf("server changed on retry: %+v latest=%d", retried, state.LatestChangeSeq)
	}
	if retried.RecordID != syncID || retried.Deleted || !bytes.Equal(retried.Ciphertext, firstRecord.Ciphertext) {
		t.Fatalf("server record=%+v", retried)
	}
	active, err = st.ListEntries(ctx, userID)
	if err != nil || len(active) != 1 {
		t.Fatalf("entries=%d err=%v, want 1", len(active), err)
	}
	if active[0].Dirty || active[0].ServerVersion != firstRecord.Version ||
		active[0].ChangeSeq != firstSeq || active[0].Title != "v1" {
		t.Fatalf("local entry=%+v", active[0])
	}
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 0 {
		t.Fatalf("dirty=%d err=%v, want 0", len(dirty), err)
	}
}

func TestSyncRetryMarkSyncedUpdate(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token := registerIdempotencyUser(t, client)
	symKey := idempotencySymKey()
	dbPath := filepath.Join(t.TempDir(), "retry-update.db")
	st := openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })
	userID := createLocalUser(t, st, "local-retry-update")
	entryID, err := st.CreateEntry(ctx, userID, domain.KindText, "v1", []byte("payload-v1"), nil)
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	deviceID := unique("device-retry-update")
	session := app.SyncSession{UserID: userID, Token: token, SymKey: symKey}
	if _, err := newLocalSync(&flakyMarkSyncedRepo{Store: st}, client, deviceID).Run(ctx, session); err != nil {
		t.Fatalf("Run: %v", err)
	}
	page, _ := serverState(t, ctx, client, token, deviceID)
	active, err := st.ListEntries(ctx, userID)
	if err != nil || len(page.Records) != 1 || len(active) != 1 {
		t.Fatalf("local=%d server=%d err=%v", len(active), len(page.Records), err)
	}
	syncID := active[0].SyncID
	firstSeq := page.Records[0].ChangeSeq

	if err := st.UpdateEntry(ctx, userID, entryID, domain.KindText, "v2", []byte("payload-v2"), nil); err != nil {
		t.Fatalf("UpdateEntry: %v", err)
	}
	firstRes, firstErr := newLocalSync(&flakyMarkSyncedRepo{Store: st, failRemaining: 1}, client, deviceID).Run(ctx, session)
	if firstErr == nil {
		t.Fatalf("Run=%+v, want MarkSynced error", firstRes)
	}
	page, state := serverState(t, ctx, client, token, deviceID)
	if len(page.Records) != 1 || page.Records[0].RecordID != syncID || page.Records[0].Version != 2 {
		t.Fatalf("server=%+v", page.Records)
	}
	updateSeq := page.Records[0].ChangeSeq
	if updateSeq <= firstSeq || state.LatestChangeSeq != updateSeq {
		t.Fatalf("update seq=%d first=%d latest=%d", updateSeq, firstSeq, state.LatestChangeSeq)
	}
	dirty, err := st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 1 {
		t.Fatalf("dirty=%d err=%v, want 1", len(dirty), err)
	}
	if !dirty[0].Dirty || dirty[0].Title != "v2" || dirty[0].ServerVersion != 1 {
		t.Fatalf("dirty entry=%+v", dirty[0])
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st = openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })

	secondRes, secondErr := newLocalSync(&flakyMarkSyncedRepo{Store: st}, client, deviceID).Run(ctx, session)
	if secondErr != nil {
		t.Fatalf("Run: %v", secondErr)
	}
	if secondRes.Notice != app.SyncNoticeComplete || len(secondRes.Conflicts) != 0 {
		t.Fatalf("result=%+v, want complete", secondRes)
	}
	page, state = serverState(t, ctx, client, token, deviceID)
	if len(page.Records) != 1 {
		t.Fatalf("server records=%d, want 1", len(page.Records))
	}
	retried := page.Records[0]
	if retried.Version != 2 || retried.ChangeSeq != updateSeq || state.LatestChangeSeq != updateSeq {
		t.Fatalf("server record=%+v latest=%d", retried, state.LatestChangeSeq)
	}
	active, err = st.ListEntries(ctx, userID)
	if err != nil || len(active) != 1 {
		t.Fatalf("entries=%d err=%v", len(active), err)
	}
	if active[0].Dirty || active[0].ServerVersion != 2 || active[0].ChangeSeq != updateSeq || active[0].Title != "v2" {
		t.Fatalf("local entry=%+v", active[0])
	}
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 0 {
		t.Fatalf("dirty=%d err=%v, want 0", len(dirty), err)
	}
}

func TestSyncRetryMarkSyncedDelete(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token := registerIdempotencyUser(t, client)
	symKey := idempotencySymKey()
	dbPath := filepath.Join(t.TempDir(), "retry-tombstone.db")
	st := openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })
	userID := createLocalUser(t, st, "local-retry-tombstone")
	entryID, err := st.CreateEntry(ctx, userID, domain.KindText, "to-delete", []byte("payload-v1"), nil)
	if err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	deviceID := unique("device-retry-tombstone")
	session := app.SyncSession{UserID: userID, Token: token, SymKey: symKey}
	if _, err := newLocalSync(&flakyMarkSyncedRepo{Store: st}, client, deviceID).Run(ctx, session); err != nil {
		t.Fatalf("Run: %v", err)
	}
	page, _ := serverState(t, ctx, client, token, deviceID)
	active, err := st.ListEntries(ctx, userID)
	if err != nil || len(page.Records) != 1 || len(active) != 1 {
		t.Fatalf("local=%d server=%d err=%v", len(active), len(page.Records), err)
	}
	syncID := active[0].SyncID
	firstSeq := page.Records[0].ChangeSeq

	if err := st.DeleteEntry(ctx, userID, entryID); err != nil {
		t.Fatalf("DeleteEntry: %v", err)
	}
	active, err = st.ListEntries(ctx, userID)
	dirty, err2 := st.ListDirtyEntries(ctx, userID)
	if err != nil || err2 != nil || len(active) != 0 || len(dirty) != 1 ||
		!dirty[0].Deleted || !dirty[0].Dirty || dirty[0].ServerVersion != 1 {
		t.Fatalf("active=%+v dirty=%+v", active, dirty)
	}

	firstRes, firstErr := newLocalSync(&flakyMarkSyncedRepo{Store: st, failRemaining: 1}, client, deviceID).Run(ctx, session)
	if firstErr == nil {
		t.Fatalf("Run=%+v, want MarkSynced error", firstRes)
	}
	page, state := serverState(t, ctx, client, token, deviceID)
	if len(page.Records) != 1 {
		t.Fatalf("server records=%d, want 1", len(page.Records))
	}
	firstDelete := page.Records[0]
	if firstDelete.RecordID != syncID || firstDelete.Version != 2 || !firstDelete.Deleted {
		t.Fatalf("server record=%+v", firstDelete)
	}
	deleteSeq := firstDelete.ChangeSeq
	if deleteSeq <= firstSeq || state.LatestChangeSeq != deleteSeq {
		t.Fatalf("delete seq=%d first=%d latest=%d", deleteSeq, firstSeq, state.LatestChangeSeq)
	}
	dirty, err = st.ListDirtyEntries(ctx, userID)
	if err != nil || len(dirty) != 1 || !dirty[0].Deleted || !dirty[0].Dirty || dirty[0].ServerVersion != 1 {
		t.Fatalf("dirty=%+v err=%v", dirty, err)
	}

	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	st = openLocalStoreAt(t, dbPath)
	t.Cleanup(func() { _ = st.Close() })

	secondRes, secondErr := newLocalSync(&flakyMarkSyncedRepo{Store: st}, client, deviceID).Run(ctx, session)
	if secondErr != nil {
		t.Fatalf("Run: %v", secondErr)
	}
	if secondRes.Notice != app.SyncNoticeComplete || len(secondRes.Conflicts) != 0 {
		t.Fatalf("result=%+v, want complete", secondRes)
	}
	page, state = serverState(t, ctx, client, token, deviceID)
	if len(page.Records) > 1 {
		t.Fatalf("server records=%d, want <= 1", len(page.Records))
	}
	if len(page.Records) == 1 {
		retried := page.Records[0]
		if retried.Version != 2 || retried.ChangeSeq != deleteSeq || !retried.Deleted || len(retried.Ciphertext) != 0 {
			t.Fatalf("server record=%+v", retried)
		}
	}
	if state.ServerTotalRecords == 0 {
		if state.ServerActiveRecords != 0 || state.LatestChangeSeq != 0 {
			t.Fatalf("server state=%+v", state)
		}
	} else if state.ServerActiveRecords != 0 || state.ServerTotalRecords != 1 || state.LatestChangeSeq != deleteSeq {
		t.Fatalf("server state=%+v", state)
	}
	active, err = st.ListEntries(ctx, userID)
	dirty, err2 = st.ListDirtyEntries(ctx, userID)
	if err != nil || err2 != nil || len(active) != 0 || len(dirty) != 0 {
		t.Fatalf("active=%+v dirty=%+v", active, dirty)
	}
	hasEntries, err := st.HasEntries(ctx, userID)
	if err != nil || !hasEntries {
		t.Fatalf("hasEntries=%t err=%v, want true", hasEntries, err)
	}
}

func TestSyncRetryAnotherDeviceConflicts(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token := registerIdempotencyUser(t, client)
	symKey := idempotencySymKey()

	stA := openLocalStoreAt(t, filepath.Join(t.TempDir(), "device-a.db"))
	t.Cleanup(func() { _ = stA.Close() })
	userA := createLocalUser(t, stA, "device-a")
	if _, err := stA.CreateEntry(ctx, userA, domain.KindText, "v1", []byte("payload-v1"), nil); err != nil {
		t.Fatalf("CreateEntry: %v", err)
	}
	deviceA := unique("device-a")
	sessionA := app.SyncSession{UserID: userA, Token: token, SymKey: symKey}
	firstARes, firstAErr := newLocalSync(&flakyMarkSyncedRepo{Store: stA, failRemaining: 1}, client, deviceA).Run(ctx, sessionA)
	if firstAErr == nil {
		t.Fatalf("Run A=%+v, want MarkSynced error", firstARes)
	}
	page, _ := serverState(t, ctx, client, token, deviceA)
	activeA, err := stA.ListEntries(ctx, userA)
	if err != nil || len(page.Records) != 1 || len(activeA) != 1 {
		t.Fatalf("local=%d server=%d err=%v", len(activeA), len(page.Records), err)
	}
	syncID := activeA[0].SyncID
	firstSeq := page.Records[0].ChangeSeq

	stB := openLocalStoreAt(t, filepath.Join(t.TempDir(), "device-b.db"))
	t.Cleanup(func() { _ = stB.Close() })
	userB := createLocalUser(t, stB, "device-b")
	deviceB := unique("device-b")
	sessionB := app.SyncSession{UserID: userB, Token: token, SymKey: symKey}
	if _, err := newLocalSync(&flakyMarkSyncedRepo{Store: stB}, client, deviceB).Run(ctx, sessionB); err != nil {
		t.Fatalf("Run B: %v", err)
	}
	activeB, err := stB.ListEntries(ctx, userB)
	if err != nil || len(activeB) != 1 {
		t.Fatalf("entries B=%d err=%v", len(activeB), err)
	}
	entryB := activeEntryBySyncID(t, stB, userB, syncID)
	if entryB.Title != "v1" || entryB.Dirty || entryB.ServerVersion != 1 {
		t.Fatalf("entry B=%+v", entryB)
	}

	if err := stB.UpdateEntry(ctx, userB, entryB.ID, domain.KindText, "from-device-b", []byte("payload-from-b"), nil); err != nil {
		t.Fatalf("UpdateEntry B: %v", err)
	}
	updateBRes, updateBErr := newLocalSync(&flakyMarkSyncedRepo{Store: stB}, client, deviceB).Run(ctx, sessionB)
	if updateBErr != nil || len(updateBRes.Conflicts) != 0 {
		t.Fatalf("Run B=%+v err=%v", updateBRes, updateBErr)
	}
	page, _ = serverState(t, ctx, client, token, deviceB)
	if len(page.Records) != 1 || page.Records[0].Version != 2 || page.Records[0].ChangeSeq <= firstSeq {
		t.Fatalf("server=%+v", page.Records)
	}
	secondRecord := page.Records[0]
	secondSeq := secondRecord.ChangeSeq
	activeB, err = stB.ListEntries(ctx, userB)
	if err != nil || len(activeB) != 1 || activeB[0].Title != "from-device-b" ||
		activeB[0].Dirty || activeB[0].ServerVersion != 2 || activeB[0].ChangeSeq != secondSeq {
		t.Fatalf("entry B=%+v err=%v", activeB, err)
	}

	retryARes, retryAErr := newLocalSync(&flakyMarkSyncedRepo{Store: stA}, client, deviceA).Run(ctx, sessionA)
	if retryAErr != nil {
		t.Fatalf("Run A: %v", retryAErr)
	}
	if len(retryARes.Conflicts) != 1 {
		t.Fatalf("conflicts=%d, want 1", len(retryARes.Conflicts))
	}
	page, state := serverState(t, ctx, client, token, deviceA)
	if len(page.Records) != 1 {
		t.Fatalf("server records=%d, want 1", len(page.Records))
	}
	after := page.Records[0]
	if after.Version != 2 || after.ChangeSeq != secondSeq || state.LatestChangeSeq != secondSeq ||
		!bytes.Equal(after.Ciphertext, secondRecord.Ciphertext) {
		t.Fatalf("server changed: %+v latest=%d", after, state.LatestChangeSeq)
	}
	activeA, err = stA.ListEntries(ctx, userA)
	if err != nil || len(activeA) != 1 || activeA[0].Title != "v1" ||
		!activeA[0].Dirty || activeA[0].ServerVersion != 0 {
		t.Fatalf("entry A=%+v err=%v", activeA, err)
	}
	dirtyA, err := stA.ListDirtyEntries(ctx, userA)
	if err != nil || len(dirtyA) != 1 {
		t.Fatalf("dirty A=%d err=%v", len(dirtyA), err)
	}
}

func TestPushChangesIdempotentByOpID(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	userID, err := store.CreateUser(ctx, unique("store-idempotency"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	recordID := unique("record")
	opCreate := unique("op-create")
	opUpdate := unique("op-update")
	opDelete := unique("op-delete")
	opOther := unique("op-other")

	created, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  []byte("v1"),
		OpID:        opCreate,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(created) != 1 || !created[0].Accepted || created[0].Version != 1 {
		t.Fatalf("PushChanges=%+v, want accepted version 1", created)
	}
	firstSeq := created[0].ChangeSeq

	replay, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  []byte("v1"),
		OpID:        opCreate,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(replay) != 1 || !replay[0].Accepted || replay[0].Version != 1 || replay[0].ChangeSeq != firstSeq {
		t.Fatalf("PushChanges=%+v, want accepted version 1 seq %d", replay, firstSeq)
	}
	pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 1 || pulled.Records[0].Version != 1 ||
		pulled.Records[0].ChangeSeq != firstSeq ||
		!bytes.Equal(pulled.Records[0].Ciphertext, []byte("v1")) || pulled.NextSeq != firstSeq {
		t.Fatalf("Pull=%+v next=%d", pulled.Records, pulled.NextSeq)
	}

	replayPayload, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  []byte("v1-hacked"),
		OpID:        opCreate,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(replayPayload) != 1 || !replayPayload[0].Accepted ||
		replayPayload[0].Version != 1 || replayPayload[0].ChangeSeq != firstSeq {
		t.Fatalf("PushChanges=%+v", replayPayload)
	}
	pulled, err = store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 1 || !bytes.Equal(pulled.Records[0].Ciphertext, []byte("v1")) {
		t.Fatalf("Pull=%+v, want original ciphertext", pulled.Records)
	}

	conflict, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  []byte("other-device"),
		OpID:        opOther,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(conflict) != 1 || conflict[0].Accepted || conflict[0].Version != 1 ||
		conflict[0].ChangeSeq != firstSeq || !bytes.Equal(conflict[0].Ciphertext, []byte("v1")) {
		t.Fatalf("PushChanges=%+v, want conflict", conflict)
	}

	updated, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 1,
		Ciphertext:  []byte("v2"),
		OpID:        opUpdate,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(updated) != 1 || !updated[0].Accepted || updated[0].Version != 2 || updated[0].ChangeSeq <= firstSeq {
		t.Fatalf("PushChanges=%+v", updated)
	}
	secondSeq := updated[0].ChangeSeq
	replayUpdate, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 1,
		Ciphertext:  []byte("v2"),
		OpID:        opUpdate,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(replayUpdate) != 1 || !replayUpdate[0].Accepted ||
		replayUpdate[0].Version != 2 || replayUpdate[0].ChangeSeq != secondSeq {
		t.Fatalf("PushChanges=%+v", replayUpdate)
	}

	deleted, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 2,
		Deleted:     true,
		OpID:        opDelete,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(deleted) != 1 || !deleted[0].Accepted || deleted[0].Version != 3 || !deleted[0].Deleted {
		t.Fatalf("PushChanges=%+v, want accepted tombstone", deleted)
	}
	deleteSeq := deleted[0].ChangeSeq
	replayDelete, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 2,
		Deleted:     true,
		OpID:        opDelete,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(replayDelete) != 1 || !replayDelete[0].Accepted || replayDelete[0].Version != 3 ||
		replayDelete[0].ChangeSeq != deleteSeq || !replayDelete[0].Deleted {
		t.Fatalf("PushChanges=%+v", replayDelete)
	}
	pulled, err = store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 1 || pulled.Records[0].Version != 3 ||
		pulled.Records[0].ChangeSeq != deleteSeq || !pulled.Records[0].Deleted ||
		len(pulled.Records[0].Ciphertext) != 0 {
		t.Fatalf("Pull=%+v", pulled.Records)
	}
}

func serverState(t *testing.T, ctx context.Context, client *grpcclient.Client, token, deviceID string) (domain.PullPage, domain.SyncStateResponse) {
	t.Helper()
	page, err := client.Pull(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	state, err := client.State(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	return page, state
}
