package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

type fakeSyncRepo struct {
	applyCalls      int
	applyUser       int64
	applied         []domain.PulledChange
	applyErr        error
	acceptRev       int64
	entry           domain.Entry
	entryErr        error
	entryCalls      int
	setBlobCalls    int
	setBlobUser     int64
	setBlobEntry    int64
	setBlobID       string
	setBlobRev      int64
	setBlobStale    bool
	setBlobStaleIDs map[int64]bool
	setBlobErr      error
	markCalls       int
	markUser        int64
	marked          [][]domain.SyncAck
	markErr         error
	state           domain.SyncState
	stateErr        error
	savedSeqs       []int64
	setSeqCalls     int
	setSeqErr       error
	dirtyEntries    []domain.Entry
	listDirtyErr    error
	listDirtyFunc   func(call int) ([]domain.Entry, error)
	listCalls       int
}

func (f *fakeSyncRepo) ListDirtyEntries(context.Context, int64) ([]domain.Entry, error) {
	f.listCalls++
	if f.listDirtyFunc != nil {
		return f.listDirtyFunc(f.listCalls)
	}
	return f.dirtyEntries, f.listDirtyErr
}

func (f *fakeSyncRepo) MarkSynced(_ context.Context, userID int64, acks []domain.SyncAck) error {
	f.markCalls++
	f.markUser = userID
	f.marked = append(f.marked, acks)
	return f.markErr
}

func (f *fakeSyncRepo) GetEntryBySyncID(_ context.Context, _ int64, syncID string) (domain.Entry, error) {
	f.entryCalls++
	if f.entryErr != nil {
		return domain.Entry{}, f.entryErr
	}
	if f.entry.SyncID != "" {
		return f.entry, nil
	}
	return domain.Entry{SyncID: syncID}, nil
}

func (f *fakeSyncRepo) ApplyPulledChange(_ context.Context, userID int64, change domain.PulledChange) error {
	f.applyCalls++
	f.applyUser = userID
	f.applied = append(f.applied, change)
	return f.applyErr
}

func (f *fakeSyncRepo) AcceptPulledChange(_ context.Context, userID int64, change domain.PulledChange, expectedRevision int64) error {
	f.applyCalls++
	f.applyUser = userID
	f.applied = append(f.applied, change)
	f.acceptRev = expectedRevision
	return f.applyErr
}

func (f *fakeSyncRepo) GetSyncState(context.Context, int64) (domain.SyncState, error) {
	return f.state, f.stateErr
}

func (f *fakeSyncRepo) GetLocalSyncStats(context.Context, int64) (domain.LocalSyncStats, error) {
	return domain.LocalSyncStats{}, nil
}

func (f *fakeSyncRepo) SetLastPulledSeq(_ context.Context, _ int64, seq int64) error {
	f.setSeqCalls++
	f.savedSeqs = append(f.savedSeqs, seq)
	return f.setSeqErr
}

func (f *fakeSyncRepo) SetEntryBlobID(_ context.Context, userID, entryID int64, blobID string, expectedRevision int64) (bool, error) {
	f.setBlobCalls++
	f.setBlobUser = userID
	f.setBlobEntry = entryID
	f.setBlobID = blobID
	f.setBlobRev = expectedRevision
	if f.setBlobErr != nil {
		return false, f.setBlobErr
	}
	return !f.setBlobStale && !f.setBlobStaleIDs[entryID], nil
}

type uploadedBlob struct {
	token  string
	blobID string
	path   string
}

type fakeRemoteSync struct {
	downloadCalled bool
	downloadToken  string
	downloadBlobID string
	downloadPath   string
	downloadErr    error
	uploads        []uploadedBlob
	uploadErr      error
	pushFunc       func(changes []domain.RecordChange) (domain.PushResult, error)
	pushCalls      int
	pushSizes      []int
	pushToken      string
	pushDeviceID   string
	pushChanges    []domain.RecordChange
	pushErr        error
	pullFunc       func(since int64) (domain.PullPage, error)
	pullSinces     []int64
	pullErr        error
	ackCalls       int
	ackToken       string
	ackDeviceID    string
	ackSeq         int64
	ackErr         error
}

func (f *fakeRemoteSync) Push(_ context.Context, token, deviceID string, changes []domain.RecordChange) (domain.PushResult, error) {
	f.pushCalls++
	f.pushSizes = append(f.pushSizes, len(changes))
	f.pushToken = token
	f.pushDeviceID = deviceID
	f.pushChanges = append([]domain.RecordChange(nil), changes...)
	if f.pushFunc != nil {
		return f.pushFunc(changes)
	}
	if f.pushErr != nil {
		return domain.PushResult{}, f.pushErr
	}
	return domain.PushResult{}, nil
}

func (f *fakeRemoteSync) Pull(_ context.Context, _, _ string, since int64) (domain.PullPage, error) {
	f.pullSinces = append(f.pullSinces, since)
	if f.pullFunc != nil {
		return f.pullFunc(since)
	}
	if f.pullErr != nil {
		return domain.PullPage{}, f.pullErr
	}
	return domain.PullPage{}, nil
}

func (f *fakeRemoteSync) Ack(_ context.Context, token, deviceID string, appliedSeq int64) error {
	f.ackCalls++
	f.ackToken = token
	f.ackDeviceID = deviceID
	f.ackSeq = appliedSeq
	return f.ackErr
}

func (f *fakeRemoteSync) State(context.Context, string, string, int64) (domain.SyncStateResponse, error) {
	return domain.SyncStateResponse{}, nil
}

func (f *fakeRemoteSync) UploadBlob(_ context.Context, token, blobID, path string) error {
	f.uploads = append(f.uploads, uploadedBlob{token: token, blobID: blobID, path: path})
	return f.uploadErr
}

func (f *fakeRemoteSync) DownloadBlob(_ context.Context, token, blobID, finalPath string) error {
	f.downloadCalled = true
	f.downloadToken = token
	f.downloadBlobID = blobID
	f.downloadPath = finalPath
	return f.downloadErr
}

func testSyncSession(symKey []byte) SyncSession {
	return SyncSession{UserID: 7, Token: "token", SymKey: symKey}
}

func testSync(repo SyncRepo, remote RemoteSync) *Sync {
	return NewSync(repo, remote, nil, testCodec())
}

func TestApplyRemoteRecordSuccess(t *testing.T) {
	symKey := testSymKey()
	ciphertext, err := EncryptSyncEnvelope(testCodec(), symKey, domain.Entry{
		SyncID:   "sync-1",
		Kind:     domain.KindText,
		Title:    "note",
		Metadata: map[string]string{"env": "prod"},
		Payload:  []byte("payload"),
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	s := NewSync(repo, remote, nil, testCodec())

	rec := domain.SyncRecord{
		RecordID:   "sync-1",
		Version:    3,
		ChangeSeq:  12,
		Ciphertext: ciphertext,
	}
	err = s.applyRemoteRecord(context.Background(), testSyncSession(symKey), rec)
	if err != nil {
		t.Fatalf("applyRemoteRecord: %v", err)
	}
	if repo.applyCalls != 1 || repo.applyUser != 7 {
		t.Fatal("ApplyPulledChange was not called")
	}
	got := repo.applied[0]
	if got.SyncID != "sync-1" || got.Kind != domain.KindText || got.Title != "note" ||
		got.Metadata["env"] != "prod" || string(got.Payload) != "payload" ||
		got.ServerVersion != 3 || got.ChangeSeq != 12 || got.BlobID != "" || got.Deleted {
		t.Fatalf("unexpected change: %+v", got)
	}
	if remote.downloadCalled {
		t.Fatal("DownloadBlob should not be called for non-file records")
	}
}

func TestApplyRemoteRecordDeleted(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	s := NewSync(repo, remote, nil, testCodec())

	rec := domain.SyncRecord{
		RecordID:  "sync-1",
		Version:   4,
		ChangeSeq: 15,
		Deleted:   true,
		BlobID:    "blob-del",
	}
	err := s.applyRemoteRecord(context.Background(), testSyncSession(testSymKey()), rec)
	if err != nil {
		t.Fatalf("applyRemoteRecord: %v", err)
	}
	if repo.applyCalls != 1 {
		t.Fatal("ApplyPulledChange was not called")
	}
	got := repo.applied[0]
	if !got.Deleted || got.SyncID != "sync-1" || got.ServerVersion != 4 || got.ChangeSeq != 15 || got.BlobID != "blob-del" {
		t.Fatalf("unexpected deleted change: %+v", got)
	}
	if remote.downloadCalled {
		t.Fatal("DownloadBlob should not be called for deleted records")
	}
}

func TestApplyRemoteRecordFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	symKey := testSymKey()
	payload := domain.EntryPayload{
		File: &domain.FilePayload{StoredPath: "old-path", OrigName: "doc.txt", Size: 5},
	}
	encryptedPayload, err := EncryptEntryPayload(testCodec(), payload, symKey)
	if err != nil {
		t.Fatalf("EncryptEntryPayload: %v", err)
	}
	ciphertext, err := EncryptSyncEnvelope(testCodec(), symKey, domain.Entry{
		SyncID:  "sync-file",
		Kind:    domain.KindFile,
		Title:   "doc",
		Payload: encryptedPayload,
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	s := NewSync(repo, remote, nil, testCodec())

	rec := domain.SyncRecord{
		RecordID:   "sync-file",
		Version:    1,
		ChangeSeq:  2,
		Ciphertext: ciphertext,
		BlobID:     "blob-1",
	}
	err = s.applyRemoteRecord(context.Background(), testSyncSession(symKey), rec)
	if err != nil {
		t.Fatalf("applyRemoteRecord: %v", err)
	}
	if !remote.downloadCalled || remote.downloadToken != "token" || remote.downloadBlobID != "blob-1" {
		t.Fatal("DownloadBlob was not called with expected args")
	}
	if filepath.Base(remote.downloadPath) != "blob-1.bin" {
		t.Fatalf("download path = %q, want blob-1.bin", remote.downloadPath)
	}
	if repo.applyCalls != 1 {
		t.Fatal("ApplyPulledChange was not called")
	}
	got := repo.applied[0]
	if got.Kind != domain.KindFile || got.BlobID != "blob-1" {
		t.Fatalf("unexpected change: %+v", got)
	}
	decrypted, err := DecryptEntryPayload(testCodec(), symKey, domain.Entry{Payload: got.Payload})
	if err != nil {
		t.Fatalf("DecryptEntryPayload: %v", err)
	}
	file := decrypted.File
	if file == nil || file.StoredPath != remote.downloadPath || file.OrigName != "doc.txt" {
		t.Fatalf("unexpected file payload: %+v", file)
	}
}

func TestApplyRemoteRecordErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	symKey := testSymKey()
	codec := testCodec()
	validCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{SyncID: "sync-1", Kind: domain.KindText, Title: "note"})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	encryptedFilePayload, err := EncryptEntryPayload(codec, domain.EntryPayload{
		File: &domain.FilePayload{OrigName: "doc.txt"},
	}, symKey)
	if err != nil {
		t.Fatalf("EncryptEntryPayload: %v", err)
	}
	fileCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:  "sync-1",
		Kind:    domain.KindFile,
		Payload: encryptedFilePayload,
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	badPayload, err := crypto.Encrypt(symKey, []byte("not protobuf"), nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	corruptedFileCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:  "sync-1",
		Kind:    domain.KindFile,
		Payload: badPayload,
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	unreadableFileCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:  "sync-1",
		Kind:    domain.KindFile,
		Payload: []byte("not encrypted"),
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	emptyFilePayload, err := EncryptEntryPayload(codec, domain.EntryPayload{}, symKey)
	if err != nil {
		t.Fatalf("EncryptEntryPayload: %v", err)
	}
	missingMetadataCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:  "sync-1",
		Kind:    domain.KindFile,
		Payload: emptyFilePayload,
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	marshalErr := errors.New("marshal failed")
	tests := []struct {
		name             string
		codec            Codec
		symKey           []byte
		rec              domain.SyncRecord
		downloadErr      error
		applyErr         error
		wantErr          string
		wantApplied      int
		wantDownloadCall bool
	}{
		{
			name:    "cannot decrypt envelope",
			codec:   codec,
			symKey:  make([]byte, 32),
			rec:     domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: validCiphertext},
			wantErr: "не удалось расшифровать запись с сервера",
		},
		{
			name:    "ciphertext from another record",
			codec:   codec,
			symKey:  symKey,
			rec:     domain.SyncRecord{RecordID: "sync-2", Version: 1, ChangeSeq: 2, Ciphertext: validCiphertext},
			wantErr: "не удалось расшифровать запись с сервера",
		},
		{
			name:             "download blob error",
			codec:            codec,
			symKey:           symKey,
			rec:              domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: fileCiphertext, BlobID: "blob-1"},
			downloadErr:      errors.New("download failed"),
			wantErr:          "download failed",
			wantDownloadCall: true,
		},
		{
			name:        "repository error",
			codec:       codec,
			symKey:      symKey,
			rec:         domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: validCiphertext},
			applyErr:    errors.New("db failed"),
			wantErr:     "db failed",
			wantApplied: 1,
		},
		{
			name:    "corrupted file payload",
			codec:   codec,
			symKey:  symKey,
			rec:     domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: corruptedFileCiphertext, BlobID: "blob-1"},
			wantErr: "повреждён файловый payload",
		},
		{
			name:    "unreadable file payload",
			codec:   codec,
			symKey:  symKey,
			rec:     domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: unreadableFileCiphertext, BlobID: "blob-1"},
			wantErr: "не удалось расшифровать файловый payload",
		},
		{
			name:    "missing file metadata",
			codec:   codec,
			symKey:  symKey,
			rec:     domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: missingMetadataCiphertext, BlobID: "blob-1"},
			wantErr: "повреждены метаданные файла",
		},
		{
			name:             "marshal file payload error",
			codec:            failingEntryPayloadCodec{err: marshalErr},
			symKey:           symKey,
			rec:              domain.SyncRecord{RecordID: "sync-1", Version: 1, ChangeSeq: 2, Ciphertext: fileCiphertext, BlobID: "blob-1"},
			wantErr:          "marshal failed",
			wantDownloadCall: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeSyncRepo{applyErr: tt.applyErr}
			remote := &fakeRemoteSync{downloadErr: tt.downloadErr}
			s := NewSync(repo, remote, nil, tt.codec)

			err := s.applyRemoteRecord(context.Background(), testSyncSession(tt.symKey), tt.rec)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErr)
			}
			if repo.applyCalls != tt.wantApplied {
				t.Fatalf("applyCalls = %d, want %d", repo.applyCalls, tt.wantApplied)
			}
			if remote.downloadCalled != tt.wantDownloadCall {
				t.Fatalf("downloadCalled = %v, want %v", remote.downloadCalled, tt.wantDownloadCall)
			}
		})
	}
}

func mustFileEntry(t *testing.T, symKey []byte, id int64, title, storedPath, blobID string) domain.Entry {
	t.Helper()
	payload := domain.EntryPayload{
		File: &domain.FilePayload{StoredPath: storedPath, OrigName: title + ".txt"},
	}
	encrypted, err := EncryptEntryPayload(testCodec(), payload, symKey)
	if err != nil {
		t.Fatalf("EncryptEntryPayload: %v", err)
	}
	return domain.Entry{
		ID:      id,
		Kind:    domain.KindFile,
		Title:   title,
		Payload: encrypted,
		BlobID:  blobID,
	}
}

func TestUploadDirtyBlobs(t *testing.T) {
	symKey := testSymKey()
	dirty := []domain.Entry{
		{ID: 1, Kind: domain.KindText, Title: "text"},
		{ID: 2, Kind: domain.KindFile, Title: "deleted", Deleted: true},
		mustFileEntry(t, symKey, 3, "existing", "/tmp/a.bin", "blob-existing"),
		mustFileEntry(t, symKey, 4, "new", "/tmp/b.bin", ""),
	}
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	s := NewSync(repo, remote, nil, testCodec())

	filtered, err := s.uploadDirtyBlobs(context.Background(), testSyncSession(symKey), dirty)
	if err != nil {
		t.Fatalf("uploadDirtyBlobs: %v", err)
	}
	if len(filtered) != len(dirty) {
		t.Fatalf("filtered entries = %d, want %d", len(filtered), len(dirty))
	}
	if repo.setBlobCalls != 1 || repo.setBlobUser != 7 || repo.setBlobEntry != 4 {
		t.Fatal("SetEntryBlobID was not called for entry without blob")
	}
	if len(repo.setBlobID) != 32 || filtered[3].BlobID != repo.setBlobID {
		t.Fatalf("generated blob id = %q, entry blob id = %q", repo.setBlobID, filtered[3].BlobID)
	}
	if len(remote.uploads) != 2 {
		t.Fatalf("uploads = %d, want 2", len(remote.uploads))
	}
	if remote.uploads[0] != (uploadedBlob{token: "token", blobID: "blob-existing", path: "/tmp/a.bin"}) {
		t.Fatalf("unexpected first upload: %+v", remote.uploads[0])
	}
	if remote.uploads[1] != (uploadedBlob{token: "token", blobID: repo.setBlobID, path: "/tmp/b.bin"}) {
		t.Fatalf("unexpected second upload: %+v", remote.uploads[1])
	}
}

func TestUploadDirtyBlobsStale(t *testing.T) {
	symKey := testSymKey()
	stale := mustFileEntry(t, symKey, 5, "stale", "/tmp/stale.bin", "")
	stale.Revision = 3
	fresh := mustFileEntry(t, symKey, 6, "fresh", "/tmp/fresh.bin", "")
	fresh.Revision = 4
	dirty := []domain.Entry{stale, fresh}

	repo := &fakeSyncRepo{setBlobStaleIDs: map[int64]bool{5: true}}
	remote := &fakeRemoteSync{}
	s := NewSync(repo, remote, nil, testCodec())

	filtered, err := s.uploadDirtyBlobs(context.Background(), testSyncSession(symKey), dirty)
	if err != nil {
		t.Fatalf("uploadDirtyBlobs: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != 6 {
		t.Fatalf("filtered = %+v, want only entry 6", filtered)
	}
	if repo.setBlobCalls != 2 || repo.setBlobRev != 4 {
		t.Fatalf("setBlobCalls=%d lastRevision=%d, want 2 and 4", repo.setBlobCalls, repo.setBlobRev)
	}
	if len(remote.uploads) != 1 || remote.uploads[0].path != "/tmp/fresh.bin" {
		t.Fatalf("uploads = %+v, want only fresh entry", remote.uploads)
	}
}

func TestUploadDirtyBlobsErrors(t *testing.T) {
	symKey := testSymKey()

	t.Run("corrupted file record", func(t *testing.T) {
		encrypted, err := EncryptEntryPayload(testCodec(), domain.EntryPayload{
			Text: &domain.TextPayload{Value: "not a file"},
		}, symKey)
		if err != nil {
			t.Fatalf("EncryptEntryPayload: %v", err)
		}
		dirty := []domain.Entry{{ID: 1, Kind: domain.KindFile, Title: "doc", Payload: encrypted}}
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{}
		s := NewSync(repo, remote, nil, testCodec())
		_, err = s.uploadDirtyBlobs(context.Background(), testSyncSession(symKey), dirty)
		if err == nil || !strings.Contains(err.Error(), "повреждена запись файла \"doc\"") {
			t.Fatalf("err = %v, want corrupted record error", err)
		}
		if len(remote.uploads) != 0 {
			t.Fatal("upload should not happen for corrupted record")
		}
	})

	t.Run("set blob id error", func(t *testing.T) {
		dirty := []domain.Entry{mustFileEntry(t, symKey, 1, "doc", "/tmp/a.bin", "")}
		repo := &fakeSyncRepo{setBlobErr: errors.New("save blob failed")}
		remote := &fakeRemoteSync{}
		s := NewSync(repo, remote, nil, testCodec())
		_, err := s.uploadDirtyBlobs(context.Background(), testSyncSession(symKey), dirty)
		if err == nil || err.Error() != "save blob failed" {
			t.Fatalf("err = %v, want set blob error", err)
		}
		if len(remote.uploads) != 0 {
			t.Fatal("upload should not happen when saving blob id fails")
		}
	})

	t.Run("upload error", func(t *testing.T) {
		dirty := []domain.Entry{mustFileEntry(t, symKey, 1, "doc", "/tmp/a.bin", "blob-1")}
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{uploadErr: errors.New("upload failed")}
		s := NewSync(repo, remote, nil, testCodec())
		_, err := s.uploadDirtyBlobs(context.Background(), testSyncSession(symKey), dirty)
		if err == nil || !strings.Contains(err.Error(), "ошибка загрузки файла \"doc\": upload failed") {
			t.Fatalf("err = %v, want upload error", err)
		}
	})
}
