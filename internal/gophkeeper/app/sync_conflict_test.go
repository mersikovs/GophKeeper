package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func conflictLocalEntry() domain.Entry {
	return domain.Entry{
		ID:      5,
		SyncID:  "sync-1",
		Kind:    domain.KindText,
		Title:   "local",
		Payload: []byte("payload"),
		BlobID:  "blob-local",
	}
}

func TestSyncResolveLocalAccepted(t *testing.T) {
	symKey := testSymKey()
	c := Conflict{SyncID: "sync-1", Local: conflictLocalEntry(), RemoteVersion: 2}
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pushFunc: func(_ []domain.RecordChange) (domain.PushResult, error) {
		return domain.PushResult{Results: []domain.RecordResult{
			{RecordID: "other", Accepted: true},
			{RecordID: "sync-1", Accepted: true, Version: 3, ChangeSeq: 14},
		}}, nil
	}}
	devices := &fakeDeviceIDProvider{id: "device-1"}

	res, err := NewSync(repo, remote, devices, testCodec()).ResolveLocal(context.Background(), testSyncSession(symKey), c)
	if err != nil {
		t.Fatalf("ResolveLocal: %v", err)
	}
	if res.Notice != ConflictNoticeLocalSaved || res.Updated != nil {
		t.Fatalf("unexpected result: %+v", res)
	}
	if remote.pushCalls != 1 || remote.pushToken != "token" || remote.pushDeviceID != "device-1" {
		t.Fatalf("unexpected Push call: calls=%d token=%q device=%q", remote.pushCalls, remote.pushToken, remote.pushDeviceID)
	}
	if len(remote.pushChanges) != 1 {
		t.Fatalf("changes = %d, want 1", len(remote.pushChanges))
	}
	change := remote.pushChanges[0]
	if change.RecordID != "sync-1" || change.BaseVersion != 2 || change.Deleted || change.BlobID != "blob-local" {
		t.Fatalf("unexpected change: %+v", change)
	}
	envelope, err := DecryptSyncEnvelope(testCodec(), symKey, change.RecordID, change.Ciphertext)
	if err != nil {
		t.Fatalf("DecryptSyncEnvelope: %v", err)
	}
	if envelope.Title != "local" || string(envelope.Payload) != "payload" {
		t.Fatalf("unexpected envelope: %+v", envelope)
	}
	if repo.markCalls != 1 || repo.markUser != 7 || len(repo.marked) != 1 || len(repo.marked[0]) != 1 {
		t.Fatal("MarkSynced was not called with one ack")
	}
	ack := repo.marked[0][0]
	if ack.SyncID != "sync-1" || ack.ServerVersion != 3 || ack.ChangeSeq != 14 {
		t.Fatalf("unexpected ack: %+v", ack)
	}
}

func TestSyncResolveLocalDeleted(t *testing.T) {
	c := Conflict{SyncID: "sync-1", RemoteVersion: 2}
	c.Local.Deleted = true
	c.Local.SyncID = "sync-1"
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pushFunc: func(_ []domain.RecordChange) (domain.PushResult, error) {
		return domain.PushResult{Results: []domain.RecordResult{
			{RecordID: "sync-1", Accepted: true, Version: 3, ChangeSeq: 14},
		}}, nil
	}}

	res, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
	if err != nil {
		t.Fatalf("ResolveLocal: %v", err)
	}
	if res.Notice != ConflictNoticeLocalSaved {
		t.Fatalf("notice = %v, want local saved", res.Notice)
	}
	change := remote.pushChanges[0]
	if !change.Deleted || len(change.Ciphertext) != 0 || change.BlobID != "" {
		t.Fatalf("unexpected deleted change: %+v", change)
	}
}

func TestSyncResolveLocalRemoteChanged(t *testing.T) {
	local := conflictLocalEntry()
	c := Conflict{
		SyncID:           "sync-1",
		Local:            local,
		RemoteVersion:    2,
		RemoteChangeSeq:  10,
		RemoteCiphertext: []byte("old"),
	}
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{pushFunc: func(_ []domain.RecordChange) (domain.PushResult, error) {
		return domain.PushResult{Results: []domain.RecordResult{
			{RecordID: "sync-1", Accepted: false, Version: 9, ChangeSeq: 99, Deleted: true, Ciphertext: []byte("remote"), BlobID: "blob-r"},
		}}, nil
	}}

	res, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
	if err != nil {
		t.Fatalf("ResolveLocal: %v", err)
	}
	if res.Notice != ConflictNoticeRemoteChanged || res.Updated == nil {
		t.Fatalf("unexpected result: %+v", res)
	}
	updated := res.Updated
	if updated.SyncID != "sync-1" || updated.RemoteVersion != 9 || updated.RemoteChangeSeq != 99 ||
		!updated.RemoteDeleted || string(updated.RemoteCiphertext) != "remote" || updated.RemoteBlobID != "blob-r" {
		t.Fatalf("unexpected updated conflict: %+v", updated)
	}
	if updated.Local.Title != local.Title || string(updated.Local.Payload) != string(local.Payload) {
		t.Fatalf("local part changed: %+v", updated.Local)
	}
	if repo.markCalls != 0 {
		t.Fatal("MarkSynced should not be called for rejected change")
	}
}

func TestSyncResolveLocalUploadsBlobBeforePush(t *testing.T) {
	symKey := testSymKey()
	local := mustFileEntry(t, symKey, 5, "doc", "/tmp/doc.bin", "blob-local")
	local.SyncID = "sync-1"
	local.Revision = 3
	c := Conflict{SyncID: "sync-1", Local: local, RemoteVersion: 2}
	repo := &fakeSyncRepo{entry: local}
	remote := &fakeRemoteSync{}
	remote.pushFunc = func(changes []domain.RecordChange) (domain.PushResult, error) {
		if len(remote.uploads) == 0 {
			return domain.PushResult{}, errors.New("файл не найден")
		}
		if len(changes) != 1 || changes[0].BlobID != "blob-local" {
			t.Fatalf("unexpected changes: %+v", changes)
		}
		return domain.PushResult{Results: []domain.RecordResult{
			{RecordID: "sync-1", Accepted: true, Version: 3, ChangeSeq: 14},
		}}, nil
	}

	res, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(symKey), c)
	if err != nil {
		t.Fatalf("ResolveLocal: %v", err)
	}
	if res.Notice != ConflictNoticeLocalSaved {
		t.Fatalf("notice = %v, want local saved", res.Notice)
	}
	if len(remote.uploads) != 1 || remote.uploads[0] != (uploadedBlob{token: "token", blobID: "blob-local", path: "/tmp/doc.bin"}) {
		t.Fatalf("unexpected uploads: %+v", remote.uploads)
	}
}

func TestSyncResolveLocalErrors(t *testing.T) {
	c := Conflict{SyncID: "sync-1", Local: conflictLocalEntry(), RemoteVersion: 2}

	t.Run("device id error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{}
		devices := &fakeDeviceIDProvider{err: errors.New("device failed")}
		_, err := NewSync(repo, remote, devices, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
		if err == nil || err.Error() != "device failed" {
			t.Fatalf("err = %v, want device failed", err)
		}
		if remote.pushCalls != 0 {
			t.Fatal("Push should not be called when device id fails")
		}
	})

	t.Run("push error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{pushErr: errors.New("push failed")}
		_, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
		if err == nil || err.Error() != "push failed" {
			t.Fatalf("err = %v, want push failed", err)
		}
	})

	t.Run("mark synced error", func(t *testing.T) {
		repo := &fakeSyncRepo{markErr: errors.New("mark failed")}
		remote := &fakeRemoteSync{pushFunc: func([]domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{
				{RecordID: "sync-1", Accepted: true, Version: 3, ChangeSeq: 14},
			}}, nil
		}}
		_, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
		if err == nil || err.Error() != "mark failed" {
			t.Fatalf("err = %v, want mark failed", err)
		}
	})

	t.Run("missing result", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{pushFunc: func([]domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{{RecordID: "other", Accepted: true}}}, nil
		}}
		_, err := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec()).ResolveLocal(context.Background(), testSyncSession(testSymKey()), c)
		if err == nil || err.Error() != "сервер не вернул результат для записи" {
			t.Fatalf("err = %v, want missing result error", err)
		}
	})
}

func TestSyncAcceptServer(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	symKey := testSymKey()
	codec := testCodec()
	textCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{
		SyncID:   "sync-1",
		Kind:     domain.KindText,
		Title:    "server",
		Metadata: map[string]string{"env": "prod"},
		Payload:  []byte("server-payload"),
	})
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
		SyncID:  "sync-file",
		Kind:    domain.KindFile,
		Payload: encryptedFilePayload,
	})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}

	fileConflict := Conflict{
		SyncID:           "sync-file",
		RemoteVersion:    1,
		RemoteChangeSeq:  2,
		RemoteCiphertext: fileCiphertext,
		RemoteBlobID:     "blob-1",
	}

	tests := []struct {
		name          string
		ctx           func() context.Context
		symKey        []byte
		conflict      Conflict
		downloadErr   error
		applyErr      error
		wantErr       error
		wantErrSubstr string
		wantApplied   int
		wantDownload  bool
		check         func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, res ConflictResolution)
	}{
		{
			name:         "text record",
			symKey:       symKey,
			conflict:     Conflict{SyncID: "sync-1", RemoteVersion: 4, RemoteChangeSeq: 20, RemoteCiphertext: textCiphertext},
			wantApplied:  1,
			wantDownload: false,
			check: func(t *testing.T, repo *fakeSyncRepo, _ *fakeRemoteSync, res ConflictResolution) {
				t.Helper()
				if res.Notice != ConflictNoticeServerAccepted || res.Updated != nil {
					t.Fatalf("unexpected result: %+v", res)
				}
				if repo.applyUser != 7 {
					t.Fatalf("apply user = %d, want 7", repo.applyUser)
				}
				got := repo.applied[0]
				if got.SyncID != "sync-1" || got.Kind != domain.KindText || got.Title != "server" ||
					got.Metadata["env"] != "prod" || string(got.Payload) != "server-payload" ||
					got.ServerVersion != 4 || got.ChangeSeq != 20 {
					t.Fatalf("unexpected change: %+v", got)
				}
			},
		},
		{
			name:   "canceled context",
			symKey: symKey,
			ctx: func() context.Context {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			conflict:     Conflict{SyncID: "sync-1", RemoteVersion: 1, RemoteChangeSeq: 2, RemoteCiphertext: textCiphertext},
			wantErr:      context.Canceled,
			wantApplied:  0,
			wantDownload: false,
		},
		{
			name:         "remote deleted record",
			symKey:       symKey,
			conflict:     Conflict{SyncID: "sync-1", RemoteVersion: 4, RemoteChangeSeq: 15, RemoteDeleted: true, RemoteBlobID: "blob-del"},
			wantApplied:  1,
			wantDownload: false,
			check: func(t *testing.T, repo *fakeSyncRepo, _ *fakeRemoteSync, res ConflictResolution) {
				t.Helper()
				if res.Notice != ConflictNoticeServerAccepted || res.Updated != nil {
					t.Fatalf("unexpected result: %+v", res)
				}
				got := repo.applied[0]
				if !got.Deleted || got.SyncID != "sync-1" || got.ServerVersion != 4 || got.ChangeSeq != 15 || got.BlobID != "blob-del" {
					t.Fatalf("unexpected deleted change: %+v", got)
				}
			},
		},
		{
			name:         "file with blob download",
			symKey:       symKey,
			conflict:     fileConflict,
			wantApplied:  1,
			wantDownload: true,
			check: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, res ConflictResolution) {
				t.Helper()
				if res.Notice != ConflictNoticeServerAccepted || res.Updated != nil {
					t.Fatalf("unexpected result: %+v", res)
				}
				if remote.downloadToken != "token" || remote.downloadBlobID != "blob-1" {
					t.Fatalf("unexpected download args: token=%q blob=%q", remote.downloadToken, remote.downloadBlobID)
				}
				if filepath.Base(remote.downloadPath) != "blob-1.bin" {
					t.Fatalf("download path = %q, want blob-1.bin", remote.downloadPath)
				}
				got := repo.applied[0]
				if got.Kind != domain.KindFile || got.BlobID != "blob-1" {
					t.Fatalf("unexpected change: %+v", got)
				}
				decrypted, err := DecryptEntryPayload(codec, symKey, domain.Entry{Payload: got.Payload})
				if err != nil {
					t.Fatalf("DecryptEntryPayload: %v", err)
				}
				if decrypted.File == nil || decrypted.File.StoredPath != remote.downloadPath || decrypted.File.OrigName != "doc.txt" {
					t.Fatalf("unexpected file payload: %+v", decrypted.File)
				}
			},
		},
		{
			name:          "decrypt error",
			symKey:        make([]byte, 32),
			conflict:      Conflict{SyncID: "sync-1", RemoteVersion: 1, RemoteChangeSeq: 2, RemoteCiphertext: textCiphertext},
			wantErrSubstr: "не удалось расшифровать запись с сервера",
			wantApplied:   0,
			wantDownload:  false,
		},
		{
			name:          "ciphertext from another record",
			symKey:        symKey,
			conflict:      Conflict{SyncID: "sync-2", RemoteVersion: 1, RemoteChangeSeq: 2, RemoteCiphertext: textCiphertext},
			wantErrSubstr: "не удалось расшифровать запись с сервера",
			wantApplied:   0,
			wantDownload:  false,
		},
		{
			name:          "download error",
			symKey:        symKey,
			conflict:      fileConflict,
			downloadErr:   errors.New("download failed"),
			wantErrSubstr: "download failed",
			wantApplied:   0,
			wantDownload:  true,
		},
		{
			name:          "repository error",
			symKey:        symKey,
			conflict:      Conflict{SyncID: "sync-1", RemoteVersion: 1, RemoteChangeSeq: 2, RemoteCiphertext: textCiphertext},
			applyErr:      errors.New("db failed"),
			wantErrSubstr: "db failed",
			wantApplied:   1,
			wantDownload:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeSyncRepo{applyErr: tt.applyErr}
			remote := &fakeRemoteSync{downloadErr: tt.downloadErr}
			devices := &fakeDeviceIDProvider{err: errors.New("device id must not be called")}
			ctx := context.Background()
			if tt.ctx != nil {
				ctx = tt.ctx()
			}

			res, err := NewSync(repo, remote, devices, codec).AcceptServer(ctx, testSyncSession(tt.symKey), tt.conflict)
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErrSubstr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr)) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
			if tt.wantErr == nil && tt.wantErrSubstr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if devices.calls != 0 {
				t.Fatal("device id should not be requested when accepting server version")
			}
			if repo.applyCalls != tt.wantApplied {
				t.Fatalf("applyCalls = %d, want %d", repo.applyCalls, tt.wantApplied)
			}
			if remote.downloadCalled != tt.wantDownload {
				t.Fatalf("downloadCalled = %v, want %v", remote.downloadCalled, tt.wantDownload)
			}
			if tt.wantErr != nil || tt.wantErrSubstr != "" {
				if res != (ConflictResolution{}) {
					t.Fatalf("resolution = %+v, want zero value", res)
				}
				return
			}
			if tt.check != nil {
				tt.check(t, repo, remote, res)
			}
		})
	}
}
