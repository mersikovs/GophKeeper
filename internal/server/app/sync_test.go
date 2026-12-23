package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

type fakeSyncStore struct {
	ensureErr       error
	ensureDeviceIDs []string

	pushResults   []domain.PushResult
	pushErr       error
	pushedChanges []domain.Change

	pullRecords  []domain.Record
	pullNextSeq  int64
	pullHasMore  bool
	pullErr      error
	pullSinceSeq int64
	pullLimit    int
	pullMaxBytes int

	ackErr        error
	ackDeviceID   string
	ackAppliedSeq int64

	stateActive       int64
	stateTotal        int64
	stateLatest       int64
	stateChangesSince int64
	stateErr          error

	minSeq int64
	minOK  bool
	minErr error

	revokedDeviceID string
	revokeErr       error

	listDevices    []domain.Device
	listDevicesErr error

	retiredBlobs    []string
	listBlobsErr    error
	orphanBlobs     []string
	orphanOlderThan time.Time
	orphanCalls     int
	listOrphansErr  error
	deletedBlobIDs  []string
	deletedMetaIDs  []string
	deleteMetaErr   error

	tombstoneMinSeq int64
	tombstoneErr    error
	tombstoneCh     chan int64
	deleteHook      func(ctx context.Context, blobID string) error
}

func (f *fakeSyncStore) EnsureDevice(_ context.Context, _ int64, deviceID string, _ time.Time) error {
	f.ensureDeviceIDs = append(f.ensureDeviceIDs, deviceID)
	return f.ensureErr
}

func (f *fakeSyncStore) PushChanges(_ context.Context, _ int64, changes []domain.Change) ([]domain.PushResult, error) {
	f.pushedChanges = append([]domain.Change(nil), changes...)
	return f.pushResults, f.pushErr
}

func (f *fakeSyncStore) PullChanges(_ context.Context, _ int64, sinceSeq int64, limit int, maxBytes int) (domain.PullPage, error) {
	f.pullSinceSeq = sinceSeq
	f.pullLimit = limit
	f.pullMaxBytes = maxBytes
	return domain.PullPage{
		Records: f.pullRecords,
		NextSeq: f.pullNextSeq,
		HasMore: f.pullHasMore,
	}, f.pullErr
}

func (f *fakeSyncStore) AckDevice(_ context.Context, _ int64, deviceID string, appliedSeq int64) error {
	f.ackDeviceID = deviceID
	f.ackAppliedSeq = appliedSeq
	return f.ackErr
}

func (f *fakeSyncStore) GetSyncState(context.Context, int64, int64) (int64, int64, int64, int64, error) {
	return f.stateActive, f.stateTotal, f.stateLatest, f.stateChangesSince, f.stateErr
}

func (f *fakeSyncStore) MinActiveDeviceSeq(context.Context, int64) (int64, bool, error) {
	return f.minSeq, f.minOK, f.minErr
}

func (f *fakeSyncStore) RevokeDevice(_ context.Context, _ int64, deviceID string, _ time.Time) error {
	f.revokedDeviceID = deviceID
	return f.revokeErr
}

func (f *fakeSyncStore) ListDevices(context.Context, int64) ([]domain.Device, error) {
	return f.listDevices, f.listDevicesErr
}

func (f *fakeSyncStore) DeleteRetiredTombstones(_ context.Context, _ int64, minSeq int64) error {
	f.tombstoneMinSeq = minSeq
	if f.tombstoneCh != nil {
		f.tombstoneCh <- minSeq
	}
	return f.tombstoneErr
}

func (f *fakeSyncStore) SaveBlob(context.Context, int64, string, int64) error {
	return nil
}

func (f *fakeSyncStore) GetBlobSize(context.Context, int64, string) (int64, error) {
	return 0, nil
}

func (f *fakeSyncStore) DeleteBlobMeta(_ context.Context, _ int64, blobID string) error {
	f.deletedMetaIDs = append(f.deletedMetaIDs, blobID)
	return f.deleteMetaErr
}

func (f *fakeSyncStore) ListRetiredBlobs(context.Context, int64, int64) ([]string, error) {
	return f.retiredBlobs, f.listBlobsErr
}

func (f *fakeSyncStore) ListOrphanBlobs(_ context.Context, _ int64, olderThan time.Time) ([]string, error) {
	f.orphanCalls++
	f.orphanOlderThan = olderThan
	return f.orphanBlobs, f.listOrphansErr
}

func (f *fakeSyncStore) Delete(ctx context.Context, _ int64, blobID string) error {
	f.deletedBlobIDs = append(f.deletedBlobIDs, blobID)
	if f.deleteHook != nil {
		return f.deleteHook(ctx, blobID)
	}
	return nil
}

func TestSyncPush(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		pushResults: []domain.PushResult{{RecordID: "rec-1", Accepted: true, Version: 2, ChangeSeq: 9}},
	}
	sync := NewSync(st, st, st)

	results, err := sync.Push(ctx, 7, " device-1 ", []domain.Change{{
		RecordID:    "rec-1",
		BaseVersion: 1,
		Ciphertext:  []byte("ciphertext"),
		BlobID:      " blob-1 ",
	}})
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if len(results) != 1 || results[0].RecordID != "rec-1" {
		t.Fatalf("results = %+v", results)
	}
	if len(st.ensureDeviceIDs) != 1 || st.ensureDeviceIDs[0] != "device-1" {
		t.Fatalf("ensureDeviceIDs = %v", st.ensureDeviceIDs)
	}
	if len(st.pushedChanges) != 1 || st.pushedChanges[0].BlobID != "blob-1" {
		t.Fatalf("pushedChanges = %+v", st.pushedChanges)
	}

	_, err = sync.Push(ctx, 7, " ", nil)
	requireAppError(t, err, CodeInvalidArgument, "не указан идентификатор устройства (device_id)")

	st.ensureErr = domain.ErrDeviceRevoked
	_, err = sync.Push(ctx, 7, "device-1", nil)
	requireAppError(t, err, CodePermissionDenied, "устройство отозвано")

	st.ensureErr = errBoom
	_, err = sync.Push(ctx, 7, "device-1", nil)
	requireAppError(t, err, CodeInternal, "не удалось зарегистрировать устройство")
	st.ensureErr = nil

	tooMany := make([]domain.Change, maxPushChanges+1)
	_, err = sync.Push(ctx, 7, "device-1", tooMany)
	requireAppError(t, err, CodeInvalidArgument, fmt.Sprintf("слишком много изменений в одном запросе: максимум %d", maxPushChanges))

	_, err = sync.Push(ctx, 7, "device-1", []domain.Change{{Ciphertext: []byte("ct")}})
	requireAppError(t, err, CodeInvalidArgument, "не указан идентификатор записи (record_id)")

	big := make([]byte, maxCiphertextSize+1)
	_, err = sync.Push(ctx, 7, "device-1", []domain.Change{{RecordID: "r", Ciphertext: big}})
	requireAppError(t, err, CodeInvalidArgument, fmt.Sprintf("шифротекст слишком большой: максимум %d байт", maxCiphertextSize))

	chunk := make([]byte, maxCiphertextSize)
	_, err = sync.Push(ctx, 7, "device-1", []domain.Change{
		{RecordID: "r1", Ciphertext: chunk},
		{RecordID: "r2", Ciphertext: chunk},
		{RecordID: "r3", Ciphertext: chunk},
	})
	requireAppError(t, err, CodeInvalidArgument, fmt.Sprintf("тело запроса слишком большое: максимум %d байт", maxPushBatchBytes))

	_, err = sync.Push(ctx, 7, "device-1", []domain.Change{{RecordID: "r"}})
	requireAppError(t, err, CodeInvalidArgument, "для неудалённой записи требуется шифротекст")

	st.pushErr = errBoom
	_, err = sync.Push(ctx, 7, "device-1", []domain.Change{{RecordID: "r", Ciphertext: []byte("ct")}})
	requireAppError(t, err, CodeInternal, "не удалось отправить изменения")
}

func TestSyncPushTombstoneCiphertext(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		ciphertext []byte
	}{
		{name: "nil", ciphertext: nil},
		{name: "empty", ciphertext: []byte{}},
		{name: "legacy", ciphertext: []byte("tomb")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := &fakeSyncStore{
				pushResults: []domain.PushResult{
					{RecordID: "rec-tomb", Accepted: true, Version: 2, ChangeSeq: 5},
					{RecordID: "rec-live", Accepted: true, Version: 1, ChangeSeq: 6},
				},
			}
			sync := NewSync(st, st, st)

			_, err := sync.Push(ctx, 7, "device-1", []domain.Change{
				{RecordID: "rec-tomb", BaseVersion: 1, Ciphertext: tt.ciphertext, Deleted: true},
				{RecordID: "rec-live", BaseVersion: 0, Ciphertext: []byte("live")},
			})
			if err != nil {
				t.Fatalf("Push: %v", err)
			}
			if len(st.pushedChanges) != 2 {
				t.Fatalf("pushedChanges = %+v, want 2 changes", st.pushedChanges)
			}
			if got := st.pushedChanges[0].Ciphertext; got == nil || len(got) != 0 {
				t.Fatalf("tombstone ciphertext=%#v, want non-nil empty", got)
			}
			if got := st.pushedChanges[1].Ciphertext; string(got) != "live" {
				t.Fatalf("live ciphertext = %q, want %q", got, "live")
			}
		})
	}
}

func TestSyncPull(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		pullRecords: []domain.Record{{RecordID: "rec-1", Version: 3, ChangeSeq: 5}},
		pullNextSeq: 5,
		pullHasMore: true,
	}
	sync := NewSync(st, st, st)

	page, err := sync.Pull(ctx, 7, "device-1", 2, 50)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(page.Records) != 1 || page.Records[0].RecordID != "rec-1" || page.NextSeq != 5 || !page.HasMore {
		t.Fatalf("page = %+v, want rec-1 nextSeq 5 hasMore true", page)
	}
	if st.pullSinceSeq != 2 || st.pullLimit != 50 || st.pullMaxBytes != pullPageByteBudget {
		t.Fatalf("sinceSeq = %d, limit = %d, maxBytes = %d, want 2, 50, %d",
			st.pullSinceSeq, st.pullLimit, st.pullMaxBytes, pullPageByteBudget)
	}

	st.ensureErr = errBoom
	_, err = sync.Pull(ctx, 7, "device-1", 2, 50)
	requireAppError(t, err, CodeInternal, "не удалось зарегистрировать устройство")
	st.ensureErr = nil

	st.pullErr = errBoom
	_, err = sync.Pull(ctx, 7, "device-1", 2, 50)
	requireAppError(t, err, CodeInternal, "не удалось получить изменения")
}

func TestSyncGCOrphanBlobs(t *testing.T) {
	ctx := context.Background()
	fixedNow := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	st := &fakeSyncStore{
		minSeq:       5,
		minOK:        true,
		retiredBlobs: []string{"retired-1"},
		orphanBlobs:  []string{"orphan-1"},
	}
	sync := NewSync(st, st, st)
	sync.now = func() time.Time { return fixedNow }

	if err := sync.runGC(ctx, 7); err != nil {
		t.Fatalf("runGC() error = %v", err)
	}
	if st.orphanCalls != 1 {
		t.Fatalf("ListOrphanBlobs calls = %d, want 1", st.orphanCalls)
	}
	wantCutoff := fixedNow.Add(-orphanBlobGrace)
	if !st.orphanOlderThan.Equal(wantCutoff) {
		t.Fatalf("orphan cutoff = %v, want %v", st.orphanOlderThan, wantCutoff)
	}
	if got := strings.Join(st.deletedBlobIDs, ","); got != "retired-1,orphan-1" {
		t.Fatalf("deletedBlobIDs = %q, want retired-1,orphan-1", got)
	}
	if got := strings.Join(st.deletedMetaIDs, ","); got != "retired-1,orphan-1" {
		t.Fatalf("deletedMetaIDs = %q, want retired-1,orphan-1", got)
	}
	if st.tombstoneMinSeq != 5 {
		t.Fatalf("tombstoneMinSeq = %d, want 5", st.tombstoneMinSeq)
	}
}

func TestSyncGCOrphanBlobDeleteFailureContinues(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		minSeq:      5,
		minOK:       true,
		orphanBlobs: []string{"orphan-1", "orphan-2"},
		deleteHook: func(_ context.Context, blobID string) error {
			if blobID == "orphan-1" {
				return errBoom
			}
			return nil
		},
	}
	sync := NewSync(st, st, st)

	if err := sync.runGC(ctx, 7); err != nil {
		t.Fatalf("runGC() error = %v", err)
	}
	if got := strings.Join(st.deletedBlobIDs, ","); got != "orphan-1,orphan-2" {
		t.Fatalf("deletedBlobIDs = %q, want orphan-1,orphan-2", got)
	}
	if got := strings.Join(st.deletedMetaIDs, ","); got != "orphan-2" {
		t.Fatalf("deletedMetaIDs = %q, want orphan-2", got)
	}
	if st.tombstoneMinSeq != 5 {
		t.Fatalf("tombstoneMinSeq = %d, want 5", st.tombstoneMinSeq)
	}
}

func TestSyncGCListOrphansError(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		minSeq:         5,
		minOK:          true,
		listOrphansErr: errBoom,
	}
	sync := NewSync(st, st, st)

	if err := sync.runGC(ctx, 7); !errors.Is(err, errBoom) {
		t.Fatalf("runGC() error = %v, want %v", err, errBoom)
	}
	if st.tombstoneMinSeq != 0 {
		t.Fatalf("tombstones must not be deleted when listing orphans fails, got minSeq %d", st.tombstoneMinSeq)
	}
}

func TestSyncAck(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		minSeq:       5,
		minOK:        true,
		retiredBlobs: []string{"blob-1", "blob-2"},
		tombstoneCh:  make(chan int64, 1),
	}
	sync := NewSync(st, st, st)

	if err := sync.Ack(ctx, 7, " device-1 ", 12); err != nil {
		t.Fatalf("Ack: %v", err)
	}
	if st.ackDeviceID != "device-1" || st.ackAppliedSeq != 12 {
		t.Fatalf("ack = device %q applied %d", st.ackDeviceID, st.ackAppliedSeq)
	}
	select {
	case minSeq := <-st.tombstoneCh:
		if minSeq != 5 {
			t.Fatalf("tombstoneMinSeq = %d, want 5", minSeq)
		}
	case <-time.After(time.Second):
		t.Fatal("GC did not finish after Ack")
	}
	if strings.Join(st.deletedBlobIDs, ",") != "blob-1,blob-2" {
		t.Fatalf("deletedBlobIDs = %v", st.deletedBlobIDs)
	}
	if strings.Join(st.deletedMetaIDs, ",") != "blob-1,blob-2" {
		t.Fatalf("deletedMetaIDs = %v", st.deletedMetaIDs)
	}

	err := sync.Ack(ctx, 7, " ", 12)
	requireAppError(t, err, CodeInvalidArgument, "не указан идентификатор устройства (device_id)")

	st.ensureErr = errBoom
	err = sync.Ack(ctx, 7, "device-1", 12)
	requireAppError(t, err, CodeInternal, "не удалось зарегистрировать устройство")
	st.ensureErr = nil

	st.ackErr = domain.ErrDeviceRevoked
	err = sync.Ack(ctx, 7, "device-1", 12)
	requireAppError(t, err, CodePermissionDenied, "устройство отозвано")
	st.ackErr = errBoom
	err = sync.Ack(ctx, 7, "device-1", 12)
	requireAppError(t, err, CodeInternal, "не удалось подтвердить изменения устройства")
	st.ackErr = nil

	st.minErr = errBoom
	if err := sync.Ack(ctx, 7, "device-1", 12); err != nil {
		t.Fatalf("Ack with GC error should succeed, got %v", err)
	}
}

func TestSyncRevokeDevice(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{
		stateLatest: 9,
		tombstoneCh: make(chan int64, 1),
	}
	sync := NewSync(st, st, st)

	if err := sync.RevokeDevice(ctx, 7, " device-1 "); err != nil {
		t.Fatalf("RevokeDevice: %v", err)
	}
	if st.revokedDeviceID != "device-1" {
		t.Fatalf("revokedDeviceID = %q, want device-1", st.revokedDeviceID)
	}
	select {
	case minSeq := <-st.tombstoneCh:
		if minSeq != 9 {
			t.Fatalf("GC minSeq = %d, want latest seq 9 when no active devices", minSeq)
		}
	case <-time.After(time.Second):
		t.Fatal("GC did not finish after RevokeDevice")
	}

	err := sync.RevokeDevice(ctx, 7, " ")
	requireAppError(t, err, CodeInvalidArgument, "device_id is required")

	st.revokeErr = domain.ErrDeviceNotFound
	err = sync.RevokeDevice(ctx, 7, "missing")
	requireAppError(t, err, CodeNotFound, "device not found")

	st.revokeErr = errBoom
	err = sync.RevokeDevice(ctx, 7, "device-1")
	requireAppError(t, err, CodeInternal, "failed to revoke device")
}

func TestSyncListDevices(t *testing.T) {
	ctx := context.Background()
	seen := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	st := &fakeSyncStore{listDevices: []domain.Device{
		{DeviceID: "device-1", LastAppliedSeq: 7, LastSeenAt: seen},
	}}
	sync := NewSync(st, st, st)

	devices, err := sync.ListDevices(ctx, 7)
	if err != nil {
		t.Fatalf("ListDevices: %v", err)
	}
	if len(devices) != 1 || devices[0].DeviceID != "device-1" || devices[0].LastAppliedSeq != 7 || !devices[0].LastSeenAt.Equal(seen) {
		t.Fatalf("devices = %+v", devices)
	}

	st.listDevicesErr = errBoom
	_, err = sync.ListDevices(ctx, 7)
	requireAppError(t, err, CodeInternal, "failed to list devices")
}

func TestSyncState(t *testing.T) {
	ctx := context.Background()
	st := &fakeSyncStore{stateActive: 1, stateTotal: 2, stateLatest: 3, stateChangesSince: 4}
	sync := NewSync(st, st, st)

	active, total, latest, changesSince, err := sync.State(ctx, 7, "device-1", 10)
	if err != nil {
		t.Fatalf("State: %v", err)
	}
	if active != 1 || total != 2 || latest != 3 || changesSince != 4 {
		t.Fatalf("state = %d,%d,%d,%d", active, total, latest, changesSince)
	}

	st.ensureErr = domain.ErrDeviceRevoked
	_, _, _, _, err = sync.State(ctx, 7, "device-1", 10)
	requireAppError(t, err, CodePermissionDenied, "устройство отозвано")
	st.ensureErr = nil

	st.stateErr = errBoom
	_, _, _, _, err = sync.State(ctx, 7, "device-1", 10)
	requireAppError(t, err, CodeInternal, "failed to load sync state")
}
