package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type fakeDeviceIDProvider struct {
	id    string
	err   error
	calls int
}

func (f *fakeDeviceIDProvider) EnsureDeviceID(int64) (string, error) {
	f.calls++
	if f.err != nil {
		return "", f.err
	}
	return f.id, nil
}

func TestSyncFinalizeNoConflicts(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	sync := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec())

	res, err := sync.Finalize(context.Background(), "token", "device-1", 42, 3, 5, nil)
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if res.Sent != 3 || res.Pulled != 5 || res.Notice != SyncNoticeComplete || len(res.Conflicts) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if remote.ackCalls != 1 || remote.ackToken != "token" || remote.ackDeviceID != "device-1" || remote.ackSeq != 42 {
		t.Fatalf("unexpected Ack call: calls=%d token=%q device=%q seq=%d", remote.ackCalls, remote.ackToken, remote.ackDeviceID, remote.ackSeq)
	}
}

func TestSyncFinalizeWithConflicts(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{}
	sync := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec())
	conflicts := []Conflict{{SyncID: "s1"}}

	res, err := sync.Finalize(context.Background(), "token", "device-1", 42, 3, 5, conflicts)
	if err != nil {
		t.Fatalf("Finalize: %v", err)
	}
	if res.Notice != SyncNoticeConflicts || len(res.Conflicts) != 1 || res.Sent != 3 || res.Pulled != 5 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if remote.ackCalls != 0 {
		t.Fatal("Ack should not be called when conflicts exist")
	}
}

func TestSyncFinalizeAckError(t *testing.T) {
	repo := &fakeSyncRepo{}
	remote := &fakeRemoteSync{ackErr: errors.New("ack failed")}
	sync := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device"}, testCodec())

	_, err := sync.Finalize(context.Background(), "token", "device-1", 42, 3, 5, nil)
	if err == nil || err.Error() != "ack failed" {
		t.Fatalf("err = %v, want ack failed", err)
	}
}

func TestSyncRunSuccess(t *testing.T) {
	entries := makeTextEntries(1)
	repo := &fakeSyncRepo{dirtyEntries: entries}
	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{
				{RecordID: changes[0].RecordID, Accepted: true, Version: 1, ChangeSeq: 1},
			}}, nil
		},
	}
	devices := &fakeDeviceIDProvider{id: "device-id"}
	sync := NewSync(repo, remote, devices, testCodec())

	res, err := sync.Run(context.Background(), testSyncSession(testSymKey()))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Notice != SyncNoticeComplete || res.Sent != 1 || res.Pulled != 0 || len(res.Conflicts) != 0 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if devices.calls != 1 || remote.pushCalls != 1 {
		t.Fatal("expected one device lookup and one push call")
	}
	if remote.ackCalls != 1 || remote.ackSeq != 0 {
		t.Fatalf("unexpected Ack call: calls=%d seq=%d", remote.ackCalls, remote.ackSeq)
	}
}

func TestSyncRunReuploadsBlobOnPushNotFound(t *testing.T) {
	symKey := testSymKey()
	entry := mustFileEntry(t, symKey, 1, "doc", "/tmp/doc.bin", "blob-local")
	entry.SyncID = "sync-1"
	repo := &fakeSyncRepo{dirtyEntries: []domain.Entry{entry}}
	remote := &fakeRemoteSync{}
	remote.pushFunc = func(changes []domain.RecordChange) (domain.PushResult, error) {
		if remote.pushCalls == 1 {
			return domain.PushResult{}, domain.ErrRemoteBlobNotFound
		}
		return acceptedBatch(changes), nil
	}
	sync := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device-id"}, testCodec())

	res, err := sync.Run(context.Background(), testSyncSession(symKey))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Notice != SyncNoticeComplete || res.Sent != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(remote.uploads) != 2 {
		t.Fatalf("uploads = %d, want 2", len(remote.uploads))
	}
	if remote.pushCalls != 2 {
		t.Fatalf("push calls = %d, want 2", remote.pushCalls)
	}
	if len(remote.pullSinces) != 1 {
		t.Fatalf("pull calls = %d, want 1", len(remote.pullSinces))
	}
	if remote.ackCalls != 1 {
		t.Fatalf("ack calls = %d, want 1", remote.ackCalls)
	}
}

func TestSyncRunConflictSkipsAck(t *testing.T) {
	entries := makeTextEntries(1)
	repo := &fakeSyncRepo{dirtyEntries: entries}
	remote := &fakeRemoteSync{
		pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
			return domain.PushResult{Results: []domain.RecordResult{
				{RecordID: changes[0].RecordID, Accepted: false, Version: 2, ChangeSeq: 20, Ciphertext: []byte("remote")},
			}}, nil
		},
	}
	sync := NewSync(repo, remote, &fakeDeviceIDProvider{id: "device-id"}, testCodec())

	res, err := sync.Run(context.Background(), testSyncSession(testSymKey()))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Notice != SyncNoticeConflicts || len(res.Conflicts) != 1 || res.Conflicts[0].SyncID != "sync-000" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if remote.ackCalls != 0 {
		t.Fatal("Ack should not be called when conflicts exist")
	}
}

func TestSyncRunErrors(t *testing.T) {
	t.Run("empty token", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{}
		devices := &fakeDeviceIDProvider{id: "device"}
		_, err := NewSync(repo, remote, devices, testCodec()).Run(context.Background(), SyncSession{UserID: 7, SymKey: testSymKey()})
		if err == nil || !strings.Contains(err.Error(), "no server token") {
			t.Fatalf("err = %v, want token error", err)
		}
		if devices.calls != 0 || repo.listCalls != 0 {
			t.Fatal("no device/repo access expected for empty token")
		}
	})

	t.Run("device id error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{}
		devices := &fakeDeviceIDProvider{err: errors.New("device id failed")}
		_, err := NewSync(repo, remote, devices, testCodec()).Run(context.Background(), testSyncSession(testSymKey()))
		if err == nil || err.Error() != "device id failed" {
			t.Fatalf("err = %v, want device id error", err)
		}
		if repo.listCalls != 0 {
			t.Fatal("repo should not be called when device id fails")
		}
	})

	t.Run("list dirty error", func(t *testing.T) {
		repo := &fakeSyncRepo{listDirtyErr: errors.New("list failed")}
		remote := &fakeRemoteSync{}
		devices := &fakeDeviceIDProvider{id: "device"}
		_, err := NewSync(repo, remote, devices, testCodec()).Run(context.Background(), testSyncSession(testSymKey()))
		if err == nil || err.Error() != "list failed" {
			t.Fatalf("err = %v, want list error", err)
		}
	})

	t.Run("push conflict result then pull error keeps conflicts", func(t *testing.T) {
		entries := makeTextEntries(1)
		repo := &fakeSyncRepo{dirtyEntries: entries}
		remote := &fakeRemoteSync{
			pushFunc: func(changes []domain.RecordChange) (domain.PushResult, error) {
				return domain.PushResult{Results: []domain.RecordResult{
					{RecordID: changes[0].RecordID, Accepted: false, Version: 2, ChangeSeq: 20},
				}}, nil
			},
			pullErr: errors.New("pull failed"),
		}
		devices := &fakeDeviceIDProvider{id: "device"}
		res, err := NewSync(repo, remote, devices, testCodec()).Run(context.Background(), testSyncSession(testSymKey()))
		if err == nil || err.Error() != "pull failed" {
			t.Fatalf("err = %v, want pull failed", err)
		}
		if len(res.Conflicts) != 1 || res.Conflicts[0].SyncID != "sync-000" {
			t.Fatalf("conflicts should be preserved on error: %+v", res.Conflicts)
		}
	})

	t.Run("ack error", func(t *testing.T) {
		repo := &fakeSyncRepo{}
		remote := &fakeRemoteSync{ackErr: errors.New("ack failed")}
		devices := &fakeDeviceIDProvider{id: "device"}
		_, err := NewSync(repo, remote, devices, testCodec()).Run(context.Background(), testSyncSession(testSymKey()))
		if err == nil || err.Error() != "ack failed" {
			t.Fatalf("err = %v, want ack failed", err)
		}
	})
}

func TestSyncRunAdditionalCases(t *testing.T) {
	listAfterPushErr := errors.New("list after push failed")
	symKey := testSymKey()

	tests := []struct {
		name          string
		setup         func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, devices *fakeDeviceIDProvider) context.Context
		wantErr       error
		wantErrSubstr string
		wantSent      int
		wantPulled    int
		wantPushCalls int
		wantAckCalls  int
		check         func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, devices *fakeDeviceIDProvider, res SyncResult)
	}{
		{
			name: "canceled context",
			setup: func(t *testing.T, _ *fakeSyncRepo, _ *fakeRemoteSync, _ *fakeDeviceIDProvider) context.Context {
				t.Helper()
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
			check: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, devices *fakeDeviceIDProvider, _ SyncResult) {
				t.Helper()
				if devices.calls != 0 || repo.listCalls != 0 || remote.pushCalls != 0 || remote.ackCalls != 0 {
					t.Fatalf("unexpected calls: devices=%d list=%d push=%d ack=%d",
						devices.calls, repo.listCalls, remote.pushCalls, remote.ackCalls)
				}
			},
		},
		{
			name: "upload dirty blobs error",
			setup: func(t *testing.T, repo *fakeSyncRepo, _ *fakeRemoteSync, _ *fakeDeviceIDProvider) context.Context {
				t.Helper()
				encrypted, err := EncryptEntryPayload(testCodec(), domain.EntryPayload{
					Text: &domain.TextPayload{Value: "not a file"},
				}, symKey)
				if err != nil {
					t.Fatalf("EncryptEntryPayload: %v", err)
				}
				repo.dirtyEntries = []domain.Entry{{
					ID:      1,
					Kind:    domain.KindFile,
					Title:   "doc",
					Payload: encrypted,
				}}
				return context.Background()
			},
			wantErrSubstr: `повреждена запись файла "doc"`,
			check: func(t *testing.T, repo *fakeSyncRepo, _ *fakeRemoteSync, devices *fakeDeviceIDProvider, _ SyncResult) {
				t.Helper()
				if devices.calls != 1 || repo.listCalls != 1 || repo.applyCalls != 0 {
					t.Fatalf("unexpected repo/device calls: devices=%d list=%d apply=%d",
						devices.calls, repo.listCalls, repo.applyCalls)
				}
			},
		},
		{
			name: "second list dirty error after push",
			setup: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, _ *fakeDeviceIDProvider) context.Context {
				t.Helper()
				entries := makeTextEntries(1)
				repo.listDirtyFunc = func(call int) ([]domain.Entry, error) {
					if call == 1 {
						return entries, nil
					}
					return nil, listAfterPushErr
				}
				remote.pushFunc = func(changes []domain.RecordChange) (domain.PushResult, error) {
					return acceptedBatch(changes), nil
				}
				return context.Background()
			},
			wantErr:       listAfterPushErr,
			wantSent:      1,
			wantPushCalls: 1,
			check: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, _ *fakeDeviceIDProvider, _ SyncResult) {
				t.Helper()
				if repo.listCalls != 2 {
					t.Fatalf("listDirtyEntries calls = %d, want 2", repo.listCalls)
				}
				if len(remote.pullSinces) != 0 {
					t.Fatalf("pull should not be called after list error, sinces=%v", remote.pullSinces)
				}
			},
		},
		{
			name: "successful pull without conflicts",
			setup: func(t *testing.T, _ *fakeSyncRepo, remote *fakeRemoteSync, _ *fakeDeviceIDProvider) context.Context {
				t.Helper()
				remote.pullFunc = fakePullRemote(makeSyncRecords(2))
				return context.Background()
			},
			wantPulled:   2,
			wantAckCalls: 1,
			check: func(t *testing.T, repo *fakeSyncRepo, remote *fakeRemoteSync, _ *fakeDeviceIDProvider, res SyncResult) {
				t.Helper()
				if res.Notice != SyncNoticeComplete || len(res.Conflicts) != 0 {
					t.Fatalf("unexpected result: %+v", res)
				}
				if repo.applyCalls != 2 {
					t.Fatalf("applied = %d, want 2", repo.applyCalls)
				}
				if len(repo.savedSeqs) != 1 || repo.savedSeqs[0] != 2 {
					t.Fatalf("saved seqs = %v, want [2]", repo.savedSeqs)
				}
				if remote.pushCalls != 0 {
					t.Fatalf("push calls = %d, want 0", remote.pushCalls)
				}
				if remote.ackSeq != 2 {
					t.Fatalf("ack seq = %d, want 2", remote.ackSeq)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &fakeSyncRepo{}
			remote := &fakeRemoteSync{}
			devices := &fakeDeviceIDProvider{id: "device"}
			ctx := context.Background()
			if tt.setup != nil {
				ctx = tt.setup(t, repo, remote, devices)
			}

			res, err := NewSync(repo, remote, devices, testCodec()).Run(ctx, testSyncSession(symKey))
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErrSubstr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr)) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
			if tt.wantErr == nil && tt.wantErrSubstr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.Sent != tt.wantSent || res.Pulled != tt.wantPulled {
				t.Fatalf("result = %+v, want sent=%d pulled=%d", res, tt.wantSent, tt.wantPulled)
			}
			if remote.pushCalls != tt.wantPushCalls {
				t.Fatalf("push calls = %d, want %d", remote.pushCalls, tt.wantPushCalls)
			}
			if remote.ackCalls != tt.wantAckCalls {
				t.Fatalf("ack calls = %d, want %d", remote.ackCalls, tt.wantAckCalls)
			}
			if tt.check != nil {
				tt.check(t, repo, remote, devices, res)
			}
		})
	}
}
