package integration

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

func TestStoreUsersAndSessions(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	login := unique("user")
	userID, err := store.CreateUser(ctx, login, nil)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	if userID <= 0 {
		t.Fatalf("CreateUser() id = %d, want positive", userID)
	}

	user, err := store.GetUserByLogin(ctx, login)
	if err != nil {
		t.Fatalf("GetUserByLogin() error = %v", err)
	}
	if user.ID != userID || user.Login != login || len(user.OpaqueRecord) != 0 {
		t.Fatalf("GetUserByLogin() = %+v, want id %d login %q empty record", user, userID, login)
	}

	recordLogin := unique("user")
	record := []byte("opaque-record")
	recordID, err := store.CreateUser(ctx, recordLogin, record)
	if err != nil {
		t.Fatalf("CreateUser(record) error = %v", err)
	}
	recordUser, err := store.GetUserByLogin(ctx, recordLogin)
	if err != nil {
		t.Fatalf("GetUserByLogin(record) error = %v", err)
	}
	if recordUser.ID != recordID || !bytes.Equal(recordUser.OpaqueRecord, record) {
		t.Fatalf("GetUserByLogin(record) = %+v, want record", recordUser)
	}

	errorTests := []struct {
		name string
		run  func() error
		want error
	}{
		{
			name: "duplicate login",
			run: func() error {
				_, err := store.CreateUser(ctx, login, []byte("dup"))
				return err
			},
			want: postgresadapter.ErrUserExists,
		},
		{
			name: "missing login",
			run: func() error {
				_, err := store.GetUserByLogin(ctx, unique("missing"))
				return err
			},
			want: postgresadapter.ErrUserNotFound,
		},
		{
			name: "missing session",
			run: func() error {
				_, err := store.GetUserBySession(ctx, []byte(unique("missing-token")), time.Now())
				return err
			},
			want: postgresadapter.ErrUserNotFound,
		},
	}
	for _, tt := range errorTests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}

	tokenHash := []byte(unique("session-token"))
	expiresAt := time.Now().Add(time.Hour)
	if err := store.CreateSession(ctx, userID, tokenHash, expiresAt); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	sessionUser, err := store.GetUserBySession(ctx, tokenHash, time.Now())
	if err != nil {
		t.Fatalf("GetUserBySession() error = %v", err)
	}
	if sessionUser.ID != userID || sessionUser.Login != login {
		t.Fatalf("GetUserBySession() = %+v, want user %d", sessionUser, userID)
	}
	if _, err := store.GetUserBySession(ctx, tokenHash, expiresAt.Add(time.Second)); !errors.Is(err, postgresadapter.ErrUserNotFound) {
		t.Fatalf("GetUserBySession(expired) error = %v, want ErrUserNotFound", err)
	}

	if err := store.DeleteSession(ctx, tokenHash); err != nil {
		t.Fatalf("DeleteSession() error = %v", err)
	}
	if err := store.DeleteSession(ctx, tokenHash); err != nil {
		t.Fatalf("DeleteSession(missing) error = %v", err)
	}
	if _, err := store.GetUserBySession(ctx, tokenHash, time.Now()); !errors.Is(err, postgresadapter.ErrUserNotFound) {
		t.Fatalf("GetUserBySession(deleted) error = %v, want ErrUserNotFound", err)
	}

	firstHash := []byte(unique("first-token"))
	secondHash := []byte(unique("second-token"))
	if err := store.CreateSession(ctx, userID, firstHash, expiresAt); err != nil {
		t.Fatalf("CreateSession(first) error = %v", err)
	}
	if err := store.CreateSession(ctx, userID, secondHash, expiresAt); err != nil {
		t.Fatalf("CreateSession(second) error = %v", err)
	}
	if err := store.DeleteSessionsByUser(ctx, userID); err != nil {
		t.Fatalf("DeleteSessionsByUser() error = %v", err)
	}
	for name, hash := range map[string][]byte{"first": firstHash, "second": secondHash} {
		t.Run("deleted by user "+name, func(t *testing.T) {
			if _, err := store.GetUserBySession(ctx, hash, time.Now()); !errors.Is(err, postgresadapter.ErrUserNotFound) {
				t.Fatalf("GetUserBySession() error = %v, want ErrUserNotFound", err)
			}
		})
	}
}

func TestStoreDevices(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	login := unique("device-user")
	userID, err := store.CreateUser(ctx, login, nil)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}
	now := time.Now()

	minSeq, ok, err := store.MinActiveDeviceSeq(ctx, userID)
	if err != nil || ok || minSeq != 0 {
		t.Fatalf("MinActiveDeviceSeq(empty) = (%d, %t, %v), want (0, false, nil)", minSeq, ok, err)
	}

	if err := store.EnsureDevice(ctx, userID, "dev-a", now); err != nil {
		t.Fatalf("EnsureDevice(dev-a) error = %v", err)
	}
	if err := store.EnsureDevice(ctx, userID, "dev-a", now.Add(time.Minute)); err != nil {
		t.Fatalf("EnsureDevice(dev-a update) error = %v", err)
	}
	if err := store.AckDevice(ctx, userID, "dev-a", 5); err != nil {
		t.Fatalf("AckDevice(dev-a, 5) error = %v", err)
	}
	if err := store.AckDevice(ctx, userID, "dev-a", 3); err != nil {
		t.Fatalf("AckDevice(dev-a, 3) error = %v", err)
	}
	if err := store.EnsureDevice(ctx, userID, "dev-b", now); err != nil {
		t.Fatalf("EnsureDevice(dev-b) error = %v", err)
	}
	if err := store.AckDevice(ctx, userID, "dev-b", 7); err != nil {
		t.Fatalf("AckDevice(dev-b, 7) error = %v", err)
	}

	minSeq, ok, err = store.MinActiveDeviceSeq(ctx, userID)
	if err != nil || !ok || minSeq != 5 {
		t.Fatalf("MinActiveDeviceSeq() = (%d, %t, %v), want (5, true, nil)", minSeq, ok, err)
	}

	devices, err := store.ListDevices(ctx, userID)
	if err != nil {
		t.Fatalf("ListDevices() error = %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("ListDevices() len = %d, want 2", len(devices))
	}
	gotSeq := map[string]int64{}
	for _, d := range devices {
		gotSeq[d.DeviceID] = d.LastAppliedSeq
	}
	if gotSeq["dev-a"] != 5 || gotSeq["dev-b"] != 7 {
		t.Fatalf("ListDevices() seq = %v, want dev-a=5 dev-b=7", gotSeq)
	}

	if err := store.RevokeDevice(ctx, userID, "dev-a", now); err != nil {
		t.Fatalf("RevokeDevice(dev-a) error = %v", err)
	}
	if err := store.RevokeDevice(ctx, userID, "dev-a", now.Add(time.Minute)); err != nil {
		t.Fatalf("RevokeDevice(dev-a again) error = %v", err)
	}
	minSeq, ok, err = store.MinActiveDeviceSeq(ctx, userID)
	if err != nil || !ok || minSeq != 7 {
		t.Fatalf("MinActiveDeviceSeq(after revoke) = (%d, %t, %v), want (7, true, nil)", minSeq, ok, err)
	}
	devices, err = store.ListDevices(ctx, userID)
	if err != nil {
		t.Fatalf("ListDevices(after revoke) error = %v", err)
	}
	if len(devices) != 1 || devices[0].DeviceID != "dev-b" {
		t.Fatalf("ListDevices(after revoke) = %+v, want only dev-b", devices)
	}

	errorTests := []struct {
		name string
		run  func() error
		want error
	}{
		{
			name: "ensure revoked device",
			run: func() error {
				return store.EnsureDevice(ctx, userID, "dev-a", now)
			},
			want: postgresadapter.ErrDeviceRevoked,
		},
		{
			name: "ack revoked device",
			run: func() error {
				return store.AckDevice(ctx, userID, "dev-a", 10)
			},
			want: postgresadapter.ErrDeviceRevoked,
		},
		{
			name: "ack unknown device",
			run: func() error {
				return store.AckDevice(ctx, userID, "missing", 10)
			},
			want: postgresadapter.ErrDeviceRevoked,
		},
		{
			name: "revoke unknown device",
			run: func() error {
				return store.RevokeDevice(ctx, userID, "missing", now)
			},
			want: postgresadapter.ErrDeviceNotFound,
		},
	}
	for _, tt := range errorTests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.run(); !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}

	if err := store.RevokeDevice(ctx, userID, "dev-b", now); err != nil {
		t.Fatalf("RevokeDevice(dev-b) error = %v", err)
	}
	minSeq, ok, err = store.MinActiveDeviceSeq(ctx, userID)
	if err != nil || ok || minSeq != 0 {
		t.Fatalf("MinActiveDeviceSeq(all revoked) = (%d, %t, %v), want (0, false, nil)", minSeq, ok, err)
	}
}

func TestStoreSyncAndBlobs(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	login := unique("sync-user")
	userID, err := store.CreateUser(ctx, login, nil)
	if err != nil {
		t.Fatalf("CreateUser() error = %v", err)
	}

	for _, blobID := range []string{"blob-a", "blob-b", "blob-c"} {
		if err := store.SaveBlob(ctx, userID, blobID, 100); err != nil {
			t.Fatalf("SaveBlob(%s) error = %v", blobID, err)
		}
	}
	if err := store.SaveBlob(ctx, userID, "blob-a", 200); err != nil {
		t.Fatalf("SaveBlob(update) error = %v", err)
	}
	if size, err := store.GetBlobSize(ctx, userID, "blob-a"); err != nil || size != 200 {
		t.Fatalf("GetBlobSize(blob-a) = (%d, %v), want (200, nil)", size, err)
	}
	if _, err := store.GetBlobSize(ctx, userID, "missing"); !errors.Is(err, postgresadapter.ErrBlobNotFound) {
		t.Fatalf("GetBlobSize(missing) error = %v, want ErrBlobNotFound", err)
	}
	if err := store.DeleteBlobMeta(ctx, userID, "missing"); !errors.Is(err, postgresadapter.ErrBlobNotFound) {
		t.Fatalf("DeleteBlobMeta(missing) error = %v, want ErrBlobNotFound", err)
	}

	pushed, err := store.PushChanges(ctx, userID, []postgresadapter.Change{
		{RecordID: "rec-1", BaseVersion: 0, Ciphertext: []byte("a"), BlobID: "blob-a"},
		{RecordID: "rec-2", BaseVersion: 0, Ciphertext: []byte("b")},
	})
	if err != nil {
		t.Fatalf("PushChanges() error = %v", err)
	}
	if len(pushed) != 2 || !pushed[0].Accepted || !pushed[1].Accepted {
		t.Fatalf("PushChanges() = %+v, want two accepted results", pushed)
	}
	firstSeq := pushed[0].ChangeSeq
	secondSeq := pushed[1].ChangeSeq
	if firstSeq <= 0 || secondSeq <= firstSeq || pushed[0].Version != 1 || pushed[0].BlobID != "blob-a" || pushed[1].BlobID != "" {
		t.Fatalf("PushChanges() results = %+v, unexpected", pushed)
	}

	conflict, err := store.PushChanges(ctx, userID, []postgresadapter.Change{
		{RecordID: "rec-1", BaseVersion: 0, Ciphertext: []byte("stale")},
	})
	if err != nil {
		t.Fatalf("PushChanges(conflict) error = %v", err)
	}
	if len(conflict) != 1 || conflict[0].Accepted || conflict[0].Version != 1 || conflict[0].ChangeSeq != firstSeq || !bytes.Equal(conflict[0].Ciphertext, []byte("a")) || conflict[0].BlobID != "blob-a" {
		t.Fatalf("PushChanges(conflict) = %+v, want current record", conflict)
	}

	updated, err := store.PushChanges(ctx, userID, []postgresadapter.Change{
		{RecordID: "rec-1", BaseVersion: 1, Ciphertext: []byte("a2"), BlobID: "blob-b"},
	})
	if err != nil {
		t.Fatalf("PushChanges(update) error = %v", err)
	}
	if len(updated) != 1 || !updated[0].Accepted || updated[0].Version != 2 || updated[0].BlobID != "blob-b" {
		t.Fatalf("PushChanges(update) = %+v, want version 2", updated)
	}
	updateSeq := updated[0].ChangeSeq

	orphans, err := store.ListOrphanBlobs(ctx, userID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("ListOrphanBlobs() error = %v", err)
	}
	if len(orphans) != 1 || orphans[0] != "blob-c" {
		t.Fatalf("ListOrphanBlobs() = %v, want [blob-c]", orphans)
	}
	orphans, err = store.ListOrphanBlobs(ctx, userID, time.Now().Add(-time.Hour))
	if err != nil || len(orphans) != 0 {
		t.Fatalf("ListOrphanBlobs(young) = (%v, %v), want empty", orphans, err)
	}

	deleted, err := store.PushChanges(ctx, userID, []postgresadapter.Change{
		{RecordID: "rec-2", BaseVersion: 1, Deleted: true},
	})
	if err != nil {
		t.Fatalf("PushChanges(delete) error = %v", err)
	}
	if len(deleted) != 1 || !deleted[0].Accepted || deleted[0].Version != 2 || deleted[0].BlobID != "" {
		t.Fatalf("PushChanges(delete) = %+v, want accepted version 2 without blob", deleted)
	}
	deleteSeq := deleted[0].ChangeSeq

	retired, err := store.ListRetiredBlobs(ctx, userID, updateSeq)
	if err != nil {
		t.Fatalf("ListRetiredBlobs() error = %v", err)
	}
	if len(retired) != 1 || retired[0] != "blob-a" {
		t.Fatalf("ListRetiredBlobs() = %v, want [blob-a]", retired)
	}
	retired, err = store.ListRetiredBlobs(ctx, userID, updateSeq-1)
	if err != nil || len(retired) != 0 {
		t.Fatalf("ListRetiredBlobs(less) = (%v, %v), want empty", retired, err)
	}

	if err := store.SaveBlob(ctx, userID, "blob-a", 300); err != nil {
		t.Fatalf("SaveBlob(reset retired) error = %v", err)
	}
	retired, err = store.ListRetiredBlobs(ctx, userID, deleteSeq)
	if err != nil || len(retired) != 0 {
		t.Fatalf("ListRetiredBlobs(after save) = (%v, %v), want empty", retired, err)
	}
	orphans, err = store.ListOrphanBlobs(ctx, userID, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("ListOrphanBlobs(after save) error = %v", err)
	}
	if len(orphans) != 2 || orphans[0] != "blob-a" || orphans[1] != "blob-c" {
		t.Fatalf("ListOrphanBlobs(after save) = %v, want [blob-a blob-c]", orphans)
	}

	pullAllPage, err := store.PullChanges(ctx, userID, 0, 0, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges() error = %v", err)
	}
	pullAll, nextSeq := pullAllPage.Records, pullAllPage.NextSeq
	if len(pullAll) != 2 || pullAll[0].RecordID != "rec-1" || pullAll[1].RecordID != "rec-2" || nextSeq != deleteSeq || pullAllPage.HasMore {
		t.Fatalf("PullChanges() = (%+v, %d, hasMore=%v), want two records ending at %d", pullAll, nextSeq, pullAllPage.HasMore, deleteSeq)
	}
	if !pullAll[1].Deleted || pullAll[0].Version != 2 || !bytes.Equal(pullAll[0].Ciphertext, []byte("a2")) || pullAll[0].BlobID != "blob-b" {
		t.Fatalf("PullChanges() records = %+v, unexpected", pullAll)
	}

	pullLimitedPage, err := store.PullChanges(ctx, userID, firstSeq, 1, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges(limit 1) error = %v", err)
	}
	pullLimited, nextSeq := pullLimitedPage.Records, pullLimitedPage.NextSeq
	if len(pullLimited) != 1 || pullLimited[0].RecordID != "rec-1" || nextSeq != updateSeq || !pullLimitedPage.HasMore {
		t.Fatalf("PullChanges(limit 1) = (%+v, %d, hasMore=%v), want rec-1 at %d with more",
			pullLimited, nextSeq, pullLimitedPage.HasMore, updateSeq)
	}
	if clamped, err := store.PullChanges(ctx, userID, 0, 5000, testPullBudgetSize); err != nil || len(clamped.Records) != 2 {
		t.Fatalf("PullChanges(clamped) = (%d, %v), want 2 records", len(clamped.Records), err)
	}
	pullAfterPage, err := store.PullChanges(ctx, userID, deleteSeq, 100, testPullBudgetSize)
	if err != nil || len(pullAfterPage.Records) != 0 || pullAfterPage.NextSeq != deleteSeq || pullAfterPage.HasMore {
		t.Fatalf("PullChanges(after) = (%+v, %v), want empty at %d", pullAfterPage, err, deleteSeq)
	}

	active, total, latest, changesSince, err := store.GetSyncState(ctx, userID, firstSeq)
	if err != nil {
		t.Fatalf("GetSyncState() error = %v", err)
	}
	if active != 1 || total != 2 || latest != deleteSeq || changesSince != 2 {
		t.Fatalf("GetSyncState() = (%d, %d, %d, %d), want (1, 2, %d, 2)", active, total, latest, changesSince, deleteSeq)
	}

	finalUpdate, err := store.PushChanges(ctx, userID, []postgresadapter.Change{
		{RecordID: "rec-1", BaseVersion: 2, Ciphertext: []byte("a3"), BlobID: "blob-c"},
	})
	if err != nil {
		t.Fatalf("PushChanges(final update) error = %v", err)
	}
	if len(finalUpdate) != 1 || !finalUpdate[0].Accepted || finalUpdate[0].Version != 3 {
		t.Fatalf("PushChanges(final update) = %+v, want version 3", finalUpdate)
	}
	finalSeq := finalUpdate[0].ChangeSeq

	retired, err = store.ListRetiredBlobs(ctx, userID, finalSeq)
	if err != nil || len(retired) != 1 || retired[0] != "blob-b" {
		t.Fatalf("ListRetiredBlobs(final) = (%v, %v), want [blob-b]", retired, err)
	}
	if err := store.DeleteBlobMeta(ctx, userID, "blob-b"); err != nil {
		t.Fatalf("DeleteBlobMeta(blob-b) error = %v", err)
	}
	if _, err := store.GetBlobSize(ctx, userID, "blob-b"); !errors.Is(err, postgresadapter.ErrBlobNotFound) {
		t.Fatalf("GetBlobSize(deleted) error = %v, want ErrBlobNotFound", err)
	}
	if err := store.DeleteRetiredTombstones(ctx, userID, deleteSeq); err != nil {
		t.Fatalf("DeleteRetiredTombstones() error = %v", err)
	}

	active, total, latest, changesSince, err = store.GetSyncState(ctx, userID, deleteSeq)
	if err != nil {
		t.Fatalf("GetSyncState(after GC) error = %v", err)
	}
	if active != 1 || total != 1 || latest != finalSeq || changesSince != 1 {
		t.Fatalf("GetSyncState(after GC) = (%d, %d, %d, %d), want (1, 1, %d, 1)", active, total, latest, changesSince, finalSeq)
	}
}

func TestStoreLoginPending(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()
	now := time.Now()

	loginA := unique("pending-a")
	loginB := unique("pending-b")
	ip1 := unique("ip-1")
	ip2 := unique("ip-2")
	expiresAt := now.Add(time.Hour)

	p1 := postgresadapter.LoginPending{
		ExchangeID:    unique("exchange"),
		Login:         loginA,
		ClientIP:      ip1,
		UserID:        7,
		ClientMAC:     []byte{1, 2, 3},
		SessionSecret: []byte{4, 5, 6},
		ExpiresAt:     expiresAt,
	}
	p2 := postgresadapter.LoginPending{
		ExchangeID:    unique("exchange"),
		Login:         loginA,
		ClientIP:      ip2,
		ClientMAC:     []byte{7},
		SessionSecret: []byte{7},
		ExpiresAt:     expiresAt,
	}
	p3 := postgresadapter.LoginPending{
		ExchangeID:    unique("exchange"),
		Login:         loginB,
		ClientIP:      ip1,
		ClientMAC:     []byte{8},
		SessionSecret: []byte{8},
		ExpiresAt:     expiresAt,
	}
	expired := postgresadapter.LoginPending{
		ExchangeID:    unique("exchange"),
		Login:         loginA,
		ClientIP:      ip1,
		ClientMAC:     []byte{9},
		SessionSecret: []byte{9},
		ExpiresAt:     now.Add(-time.Minute),
	}
	for _, p := range []postgresadapter.LoginPending{p1, p2, p3, expired} {
		if err := store.CreateLoginPending(ctx, p); err != nil {
			t.Fatalf("CreateLoginPending(%s) error = %v", p.ExchangeID, err)
		}
	}

	got, err := store.GetLoginPending(ctx, p1.ExchangeID)
	if err != nil {
		t.Fatalf("GetLoginPending() error = %v", err)
	}
	if got.ExchangeID != p1.ExchangeID || got.UserID != p1.UserID || !bytes.Equal(got.ClientMAC, p1.ClientMAC) || !bytes.Equal(got.SessionSecret, p1.SessionSecret) {
		t.Fatalf("GetLoginPending() = %+v, want %+v", got, p1)
	}
	if diff := got.ExpiresAt.Sub(expiresAt); diff < -time.Millisecond || diff > time.Millisecond {
		t.Fatalf("GetLoginPending() expiresAt = %v, want %v", got.ExpiresAt, expiresAt)
	}
	if _, err := store.GetLoginPending(ctx, unique("missing-exchange")); !errors.Is(err, postgresadapter.ErrLoginPendingNotFound) {
		t.Fatalf("GetLoginPending(missing) error = %v, want ErrLoginPendingNotFound", err)
	}

	byLogin, byIP, err := store.CountLoginPending(ctx, loginA, ip1, now)
	if err != nil {
		t.Fatalf("CountLoginPending() error = %v", err)
	}
	if byLogin != 2 || byIP != 2 {
		t.Fatalf("CountLoginPending() = (%d, %d), want (2, 2)", byLogin, byIP)
	}

	if err := store.DeleteLoginPending(ctx, p2.ExchangeID); err != nil {
		t.Fatalf("DeleteLoginPending() error = %v", err)
	}
	if err := store.DeleteLoginPending(ctx, unique("missing")); err != nil {
		t.Fatalf("DeleteLoginPending(missing) error = %v", err)
	}
	if _, err := store.GetLoginPending(ctx, p2.ExchangeID); !errors.Is(err, postgresadapter.ErrLoginPendingNotFound) {
		t.Fatalf("GetLoginPending(deleted) error = %v, want ErrLoginPendingNotFound", err)
	}
	byLogin, byIP, err = store.CountLoginPending(ctx, loginA, ip1, now)
	if err != nil {
		t.Fatalf("CountLoginPending(after delete) error = %v", err)
	}
	if byLogin != 1 || byIP != 2 {
		t.Fatalf("CountLoginPending(after delete) = (%d, %d), want (1, 2)", byLogin, byIP)
	}

	removed, err := store.DeleteExpiredLoginPending(ctx, now)
	if err != nil {
		t.Fatalf("DeleteExpiredLoginPending() error = %v", err)
	}
	if removed < 1 {
		t.Fatalf("DeleteExpiredLoginPending() removed %d, want at least 1", removed)
	}
	if _, err := store.GetLoginPending(ctx, expired.ExchangeID); !errors.Is(err, postgresadapter.ErrLoginPendingNotFound) {
		t.Fatalf("GetLoginPending(expired) error = %v, want ErrLoginPendingNotFound", err)
	}
}
