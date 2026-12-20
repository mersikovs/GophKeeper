package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

type fakeEntryRepo struct {
	id            int64
	err           error
	called        bool
	userID        int64
	kind          string
	title         string
	payload       []byte
	meta          map[string]string
	updateErr     error
	updateCalled  bool
	updateEntryID int64
	updateKind    string
	updateTitle   string
	updatePayload []byte
	updateMeta    map[string]string
	deleteErr     error
	deleteCalled  bool
	deleteUserID  int64
	deleteEntryID int64
	listEntries   []domain.Entry
	listErr       error
	listCalled    bool
	listUserID    int64
	dirtyEntries  []domain.Entry
	dirtyErr      error
	dirtyCalled   bool
	dirtyUserID   int64
	hasEntries    bool
	hasErr        error
	hasCalled     bool
	hasUserID     int64
}

func (f *fakeEntryRepo) CreateEntry(ctx context.Context, userID int64, kind, title string, payload []byte, meta map[string]string) (int64, error) {
	f.called = true
	f.userID = userID
	f.kind = kind
	f.title = title
	f.payload = payload
	f.meta = meta
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if f.err != nil {
		return 0, f.err
	}
	return f.id, nil
}

func (f *fakeEntryRepo) UpdateEntry(ctx context.Context, userID, entryID int64, kind, title string, payload []byte, meta map[string]string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.updateCalled = true
	f.userID = userID
	f.updateEntryID = entryID
	f.updateKind = kind
	f.updateTitle = title
	f.updatePayload = payload
	f.updateMeta = meta
	return f.updateErr
}

func (f *fakeEntryRepo) DeleteEntry(ctx context.Context, userID, entryID int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.deleteCalled = true
	f.deleteUserID = userID
	f.deleteEntryID = entryID
	return f.deleteErr
}

func (f *fakeEntryRepo) ListEntries(_ context.Context, userID int64) ([]domain.Entry, error) {
	f.listCalled = true
	f.listUserID = userID
	return f.listEntries, f.listErr
}

func (f *fakeEntryRepo) ListDirtyEntries(_ context.Context, userID int64) ([]domain.Entry, error) {
	f.dirtyCalled = true
	f.dirtyUserID = userID
	return f.dirtyEntries, f.dirtyErr
}

func (f *fakeEntryRepo) HasEntries(_ context.Context, userID int64) (bool, error) {
	f.hasCalled = true
	f.hasUserID = userID
	return f.hasEntries, f.hasErr
}

type fakeActivityRepo struct {
	err            error
	called         bool
	userID         int64
	action         string
	entryKind      string
	listActivities []domain.Activity
	listErr        error
	listCalled     bool
	listUserID     int64
}

func (f *fakeActivityRepo) AddActivity(_ context.Context, userID int64, action, entryKind string) error {
	f.called = true
	f.userID = userID
	f.action = action
	f.entryKind = entryKind
	return f.err
}

func (f *fakeActivityRepo) ListActivities(_ context.Context, userID int64) ([]domain.Activity, error) {
	f.listCalled = true
	f.listUserID = userID
	return f.listActivities, f.listErr
}

func testSymKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

type testCodecImpl struct{}

func (testCodecImpl) MarshalEntryPayload(p domain.EntryPayload) ([]byte, error) {
	return json.Marshal(p)
}

func (testCodecImpl) UnmarshalEntryPayload(raw []byte) (domain.EntryPayload, error) {
	var p domain.EntryPayload
	err := json.Unmarshal(raw, &p)
	return p, err
}

func (testCodecImpl) MarshalSyncEnvelope(e domain.SyncEnvelope) ([]byte, error) {
	return json.Marshal(e)
}

func (testCodecImpl) UnmarshalSyncEnvelope(raw []byte) (domain.SyncEnvelope, error) {
	var e domain.SyncEnvelope
	err := json.Unmarshal(raw, &e)
	return e, err
}

func (testCodecImpl) MarshalTransferPayload(p domain.TransferPayload) ([]byte, error) {
	return json.Marshal(p)
}

func (testCodecImpl) UnmarshalTransferPayload(raw []byte) (domain.TransferPayload, error) {
	var p domain.TransferPayload
	err := json.Unmarshal(raw, &p)
	return p, err
}

func testCodec() Codec {
	return testCodecImpl{}
}

func TestEntryServiceCreate(t *testing.T) {
	entries := &fakeEntryRepo{id: 42}
	activity := &fakeActivityRepo{}
	payload := domain.EntryPayload{
		Text: &domain.TextPayload{Value: "secret-data"},
	}
	meta := map[string]string{"env": "prod"}
	symKey := testSymKey()

	id, err := NewEntryService(entries, activity, testCodec()).Create(context.Background(), 7, domain.KindText, "title", payload, meta, symKey)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if id != 42 {
		t.Fatalf("id = %d, want 42", id)
	}
	if !entries.called || entries.userID != 7 || entries.kind != domain.KindText || entries.title != "title" {
		t.Fatal("entry was not persisted with expected fields")
	}
	if entries.meta["env"] != "prod" {
		t.Fatal("metadata was not passed")
	}
	raw, err := crypto.Decrypt(symKey, entries.payload, nil)
	if err != nil {
		t.Fatalf("Decrypt payload: %v", err)
	}
	got, err := testCodec().UnmarshalEntryPayload(raw)
	if err != nil {
		t.Fatalf("Unmarshal payload: %v", err)
	}
	if got.Text.Value != payload.Text.Value {
		t.Fatal("decrypted payload does not match original")
	}
	if !activity.called || activity.userID != 7 || activity.action != domain.ActionEntryCreated || activity.entryKind != domain.KindText {
		t.Fatal("activity was not recorded")
	}
}

func TestEntryServiceCreateCanceledAndEmptyMetadata(t *testing.T) {
	symKey := testSymKey()
	payload := domain.EntryPayload{
		Text: &domain.TextPayload{Value: "secret-data"},
	}

	tests := []struct {
		name         string
		ctx          func() context.Context
		meta         map[string]string
		wantErr      error
		wantActivity bool
	}{
		{
			name:         "nil metadata",
			ctx:          func() context.Context { return context.Background() },
			meta:         nil,
			wantActivity: true,
		},
		{
			name:         "empty metadata map",
			ctx:          func() context.Context { return context.Background() },
			meta:         map[string]string{},
			wantActivity: true,
		},
		{
			name: "canceled context",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			meta:         map[string]string{"env": "prod"},
			wantErr:      context.Canceled,
			wantActivity: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := &fakeEntryRepo{id: 42}
			activity := &fakeActivityRepo{}

			id, err := NewEntryService(entries, activity, testCodec()).Create(
				tt.ctx(), 7, domain.KindText, "title", payload, tt.meta, symKey,
			)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if id != 0 {
					t.Fatalf("id = %d, want 0", id)
				}
				if activity.called != tt.wantActivity {
					t.Fatalf("activity.called = %v, want %v", activity.called, tt.wantActivity)
				}
				return
			}
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			if id != 42 {
				t.Fatalf("id = %d, want 42", id)
			}
			if !entries.called {
				t.Fatal("entry was not persisted")
			}
			if len(entries.meta) != 0 {
				t.Fatalf("metadata = %v, want empty", entries.meta)
			}
			if activity.called != tt.wantActivity {
				t.Fatalf("activity.called = %v, want %v", activity.called, tt.wantActivity)
			}
		})
	}
}

func TestEntryServiceCreateRepoError(t *testing.T) {
	entries := &fakeEntryRepo{err: errors.New("db failed")}
	activity := &fakeActivityRepo{}

	_, err := NewEntryService(entries, activity, testCodec()).Create(context.Background(), 7, domain.KindText, "title", domain.EntryPayload{}, nil, testSymKey())
	if err == nil {
		t.Fatal("expected repository error")
	}
	if activity.called {
		t.Fatal("activity should not be recorded when entry creation fails")
	}
}

func TestEntryServiceCreateActivityErrorIsBestEffort(t *testing.T) {
	entries := &fakeEntryRepo{id: 5}
	activity := &fakeActivityRepo{err: errors.New("activity failed")}

	id, err := NewEntryService(entries, activity, testCodec()).Create(context.Background(), 7, domain.KindText, "title", domain.EntryPayload{}, nil, testSymKey())
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if id != 5 {
		t.Fatalf("id = %d, want 5", id)
	}
}

func TestEntryServiceCreateEncryptError(t *testing.T) {
	entries := &fakeEntryRepo{id: 5}
	activity := &fakeActivityRepo{}

	_, err := NewEntryService(entries, activity, testCodec()).Create(context.Background(), 7, domain.KindText, "title", domain.EntryPayload{}, nil, []byte{1, 2, 3})
	if err == nil {
		t.Fatal("expected encryption error")
	}
	if entries.called {
		t.Fatal("entry should not be persisted when encryption fails")
	}
}

func TestEntryServiceUpdate(t *testing.T) {
	entries := &fakeEntryRepo{}
	activity := &fakeActivityRepo{}
	payload := domain.EntryPayload{
		Text: &domain.TextPayload{Value: "new-data"},
	}
	meta := map[string]string{"env": "stage"}
	symKey := testSymKey()

	err := NewEntryService(entries, activity, testCodec()).Update(context.Background(), 7, 42, domain.KindText, "new-title", payload, meta, symKey)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !entries.updateCalled || entries.userID != 7 || entries.updateEntryID != 42 ||
		entries.updateKind != domain.KindText || entries.updateTitle != "new-title" {
		t.Fatal("entry was not updated with expected fields")
	}
	if entries.updateMeta["env"] != "stage" {
		t.Fatal("metadata was not passed")
	}
	raw, err := crypto.Decrypt(symKey, entries.updatePayload, nil)
	if err != nil {
		t.Fatalf("Decrypt payload: %v", err)
	}
	got, err := testCodec().UnmarshalEntryPayload(raw)
	if err != nil {
		t.Fatalf("Unmarshal payload: %v", err)
	}
	if got.Text.Value != payload.Text.Value {
		t.Fatal("decrypted payload does not match original")
	}
	if !activity.called || activity.action != domain.ActionEntryUpdated || activity.entryKind != domain.KindText {
		t.Fatal("update activity was not recorded")
	}
}

func TestEntryServiceUpdateEdgeCases(t *testing.T) {
	payload := domain.EntryPayload{
		Text: &domain.TextPayload{Value: "new-data"},
	}
	meta := map[string]string{"env": "stage"}

	tests := []struct {
		name         string
		ctx          func() context.Context
		symKey       []byte
		activityErr  error
		wantErr      error
		wantAnyErr   bool
		wantUpdated  bool
		wantActivity bool
	}{
		{
			name:       "encryption error",
			ctx:        func() context.Context { return context.Background() },
			symKey:     []byte{1, 2, 3},
			wantAnyErr: true,
		},
		{
			name:         "activity error is best effort",
			ctx:          func() context.Context { return context.Background() },
			symKey:       testSymKey(),
			activityErr:  errors.New("activity failed"),
			wantUpdated:  true,
			wantActivity: true,
		},
		{
			name: "canceled context",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			symKey:  testSymKey(),
			wantErr: context.Canceled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := &fakeEntryRepo{}
			activity := &fakeActivityRepo{err: tt.activityErr}

			err := NewEntryService(entries, activity, testCodec()).Update(
				tt.ctx(), 7, 42, domain.KindText, "new-title", payload, meta, tt.symKey,
			)
			if tt.wantAnyErr {
				if err == nil {
					t.Fatal("expected encryption error")
				}
			} else if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Update: %v", err)
			}
			if entries.updateCalled != tt.wantUpdated {
				t.Fatalf("updateCalled = %v, want %v", entries.updateCalled, tt.wantUpdated)
			}
			if activity.called != tt.wantActivity {
				t.Fatalf("activity.called = %v, want %v", activity.called, tt.wantActivity)
			}
		})
	}
}

func TestEntryServiceUpdateRepoError(t *testing.T) {
	entries := &fakeEntryRepo{updateErr: errors.New("update failed")}
	activity := &fakeActivityRepo{}

	err := NewEntryService(entries, activity, testCodec()).Update(context.Background(), 7, 42, domain.KindText, "title", domain.EntryPayload{}, nil, testSymKey())
	if err == nil {
		t.Fatal("expected repository error")
	}
	if activity.called {
		t.Fatal("activity should not be recorded when update fails")
	}
}

func TestEntryServiceDelete(t *testing.T) {
	entries := &fakeEntryRepo{}
	activity := &fakeActivityRepo{}

	err := NewEntryService(entries, activity, testCodec()).Delete(context.Background(), 7, 42, domain.KindText)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !entries.deleteCalled || entries.deleteUserID != 7 || entries.deleteEntryID != 42 {
		t.Fatal("entry was not deleted with expected ids")
	}
	if !activity.called || activity.userID != 7 || activity.action != domain.ActionEntryDeleted || activity.entryKind != domain.KindText {
		t.Fatal("delete activity was not recorded")
	}
}

func TestEntryServiceDeleteRepoError(t *testing.T) {
	entries := &fakeEntryRepo{deleteErr: errors.New("delete failed")}
	activity := &fakeActivityRepo{}

	err := NewEntryService(entries, activity, testCodec()).Delete(context.Background(), 7, 42, domain.KindText)
	if err == nil {
		t.Fatal("expected repository error")
	}
	if activity.called {
		t.Fatal("activity should not be recorded when delete fails")
	}
}

func TestEntryServiceDeleteEdgeCases(t *testing.T) {
	tests := []struct {
		name             string
		ctx              func() context.Context
		deleteErr        error
		activityErr      error
		wantErr          error
		wantDeleteCalled bool
		wantActivity     bool
	}{
		{
			name:             "activity error is best effort",
			ctx:              func() context.Context { return context.Background() },
			activityErr:      errors.New("activity failed"),
			wantDeleteCalled: true,
			wantActivity:     true,
		},
		{
			name:             "entry not found error is propagated",
			ctx:              func() context.Context { return context.Background() },
			deleteErr:        domain.ErrEntryNotFound,
			wantErr:          domain.ErrEntryNotFound,
			wantDeleteCalled: true,
		},
		{
			name: "canceled context",
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entries := &fakeEntryRepo{deleteErr: tt.deleteErr}
			activity := &fakeActivityRepo{err: tt.activityErr}

			err := NewEntryService(entries, activity, testCodec()).Delete(tt.ctx(), 7, 42, domain.KindText)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Delete: %v", err)
			}
			if entries.deleteCalled != tt.wantDeleteCalled {
				t.Fatalf("deleteCalled = %v, want %v", entries.deleteCalled, tt.wantDeleteCalled)
			}
			if activity.called != tt.wantActivity {
				t.Fatalf("activity.called = %v, want %v", activity.called, tt.wantActivity)
			}
		})
	}
}

func TestEntryServiceList(t *testing.T) {
	want := []domain.Entry{{ID: 1, Title: "one"}, {ID: 2, Title: "two"}}
	entries := &fakeEntryRepo{listEntries: want}
	activity := &fakeActivityRepo{}

	got, err := NewEntryService(entries, activity, testCodec()).List(context.Background(), 7)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !entries.listCalled || entries.listUserID != 7 {
		t.Fatal("ListEntries was not called with userID")
	}
	if len(got) != len(want) || got[0].ID != want[0].ID || got[1].ID != want[1].ID {
		t.Fatal("returned entries do not match")
	}
}

func TestEntryServiceListError(t *testing.T) {
	entries := &fakeEntryRepo{listErr: errors.New("list failed")}
	activity := &fakeActivityRepo{}

	_, err := NewEntryService(entries, activity, testCodec()).List(context.Background(), 7)
	if err == nil {
		t.Fatal("expected repository error")
	}
}

func TestActivityServiceList(t *testing.T) {
	want := []domain.Activity{{ID: 1, Action: domain.ActionLogin}, {ID: 2, Action: domain.ActionLogout}}
	activity := &fakeActivityRepo{listActivities: want}

	got, err := NewActivityService(activity).List(context.Background(), 7)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !activity.listCalled || activity.listUserID != 7 {
		t.Fatal("ListActivities was not called with userID")
	}
	if len(got) != len(want) || got[0].Action != want[0].Action || got[1].Action != want[1].Action {
		t.Fatal("returned activities do not match")
	}
}

func TestActivityServiceListError(t *testing.T) {
	activity := &fakeActivityRepo{listErr: errors.New("list failed")}

	_, err := NewActivityService(activity).List(context.Background(), 7)
	if err == nil {
		t.Fatal("expected repository error")
	}
}
