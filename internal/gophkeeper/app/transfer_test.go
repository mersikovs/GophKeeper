package app

import (
	"bytes"
	"context"
	stdcrypto "crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/transfer"
)

type fakeDeviceRequestReader struct {
	req   *DeviceRequest
	err   error
	calls int
}

func (f *fakeDeviceRequestReader) ReadDeviceRequest(string) (*DeviceRequest, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.req, nil
}

type fakeDeviceKeyLoader struct {
	priv  []byte
	pub   []byte
	err   error
	calls int
}

func (f *fakeDeviceKeyLoader) LoadDevicePrivateKey() ([]byte, []byte, error) {
	f.calls++
	if f.err != nil {
		return nil, nil, f.err
	}
	return f.priv, f.pub, nil
}

func writeSealedTransfer(t *testing.T, payload domain.TransferPayload, pubRaw []byte, fingerprint string) string {
	t.Helper()
	raw, err := testCodec().MarshalTransferPayload(payload)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	sealed, err := transfer.Seal(raw, pubRaw, fingerprint)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	path := filepath.Join(t.TempDir(), "transfer.gkt")
	if err := os.WriteFile(path, sealed, 0600); err != nil {
		t.Fatalf("write transfer: %v", err)
	}
	return path
}

func newRecipientKey(t *testing.T) (pubRaw, privRaw []byte, fingerprint string) {
	t.Helper()
	priv, err := stdcrypto.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pubRaw = priv.PublicKey().Bytes()
	return pubRaw, priv.Bytes(), transfer.Fingerprint(pubRaw)
}

func protectedPayload(t *testing.T, password string, symKey []byte, serverUserID int64) domain.TransferPayload {
	t.Helper()
	salt, protected, err := ProtectSymKey(password, symKey)
	if err != nil {
		t.Fatalf("ProtectSymKey: %v", err)
	}
	return domain.TransferPayload{
		Version:         transferPayloadVersion,
		Login:           "alice",
		KDFSalt:         base64.StdEncoding.EncodeToString(salt),
		ProtectedSymKey: base64.StdEncoding.EncodeToString(protected),
		ServerUserID:    serverUserID,
	}
}

func TestTransferServiceExportSuccess(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	user, symKey := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	entries := &fakeEntryRepo{listEntries: []domain.Entry{
		{ID: 1, Kind: domain.KindFile, Title: "doc", BlobID: "blob-1"},
	}}
	reader := &fakeDeviceRequestReader{req: &DeviceRequest{PublicKey: pubRaw, Fingerprint: fp}}
	outPath := filepath.Join(t.TempDir(), "transfer.gkt")

	gotFP, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(context.Background(), "req.gkreq", outPath, "alice", "secret")
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if gotFP != fp {
		t.Fatalf("fingerprint = %q, want %q", gotFP, fp)
	}
	// #nosec G304 -- это не ввод пользователя, тестовая директория.
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	plain, err := transfer.Open(raw, privRaw, fp)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	payload, err := testCodec().UnmarshalTransferPayload(plain)
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if payload.Version != transferPayloadVersion || payload.Login != "alice" ||
		payload.ServerUserID != 55 ||
		payload.KDFSalt != user.KDFSalt || payload.ProtectedSymKey != user.ProtectedSymKey {
		t.Fatalf("unexpected payload: %+v", &payload)
	}
	gotKey, err := UnlockSymKey("secret", payload.KDFSalt, payload.ProtectedSymKey)
	if err != nil {
		t.Fatalf("UnlockSymKey: %v", err)
	}
	if !bytes.Equal(gotKey, symKey) {
		t.Fatal("payload protected symKey does not decrypt to original")
	}
}

func TestTransferServiceExportWrongPassword(t *testing.T) {
	user, _ := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	entries := &fakeEntryRepo{}
	reader := &fakeDeviceRequestReader{}
	outPath := filepath.Join(t.TempDir(), "transfer.gkt")

	_, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(context.Background(), "req.gkreq", outPath, "alice", "wrong")
	if err == nil || !strings.Contains(err.Error(), "неверный мастер-пароль") {
		t.Fatalf("err = %v, want wrong password error", err)
	}
	if _, statErr := os.Stat(outPath); !os.IsNotExist(statErr) {
		t.Fatalf("output should not exist, stat err = %v", statErr)
	}
}

func TestTransferServiceExportServerNotLinked(t *testing.T) {
	user, _ := newTestUser(t, "secret", 0)
	repo := &fakeUserRepo{authUser: user}
	entries := &fakeEntryRepo{}
	reader := &fakeDeviceRequestReader{}
	outPath := filepath.Join(t.TempDir(), "transfer.gkt")

	_, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(context.Background(), "req.gkreq", outPath, "alice", "secret")
	if err == nil || !strings.Contains(err.Error(), "не привязан к серверу") {
		t.Fatalf("err = %v, want server link error", err)
	}
	if entries.dirtyCalled || reader.calls != 0 {
		t.Fatal("dirty check and request read should not happen")
	}
}

func TestTransferServiceExportDirtyEntries(t *testing.T) {
	user, _ := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	entries := &fakeEntryRepo{dirtyEntries: []domain.Entry{{ID: 1}, {ID: 2}}}
	reader := &fakeDeviceRequestReader{}
	outPath := filepath.Join(t.TempDir(), "transfer.gkt")

	_, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(context.Background(), "req.gkreq", outPath, "alice", "secret")
	if err == nil || !strings.Contains(err.Error(), "несинхронизированных записей — 2") {
		t.Fatalf("err = %v, want dirty entries error", err)
	}
	if entries.listCalled || reader.calls != 0 {
		t.Fatal("entries listing and request read should not happen")
	}
}

func TestTransferServiceExportFileWithoutBlob(t *testing.T) {
	user, _ := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	entries := &fakeEntryRepo{listEntries: []domain.Entry{
		{ID: 1, Kind: domain.KindFile, Title: "doc", BlobID: ""},
	}}
	reader := &fakeDeviceRequestReader{}
	outPath := filepath.Join(t.TempDir(), "transfer.gkt")

	_, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(context.Background(), "req.gkreq", outPath, "alice", "secret")
	if err == nil || !strings.Contains(err.Error(), "файл записи \"doc\" ещё не загружен на сервер") {
		t.Fatalf("err = %v, want missing blob error", err)
	}
	if reader.calls != 0 {
		t.Fatal("request read should not happen")
	}
}

func TestTransferServiceExportErrors(t *testing.T) {
	requestErr := errors.New("request read failed")

	tests := []struct {
		name            string
		setup           func(t *testing.T, repo *fakeUserRepo, entries *fakeEntryRepo, reader *fakeDeviceRequestReader) context.Context
		outPath         func(t *testing.T, dir string) string
		wantErr         error
		wantErrSubstr   string
		wantAnyErr      bool
		wantReaderCalls int
		wantDirtyCalled bool
		wantListCalled  bool
	}{
		{
			name: "missing kdf salt",
			setup: func(t *testing.T, repo *fakeUserRepo, _ *fakeEntryRepo, _ *fakeDeviceRequestReader) context.Context {
				t.Helper()
				repo.authUser.KDFSalt = ""
				return context.Background()
			},
			wantErrSubstr: "повреждены локальные данные защиты ключа",
		},
		{
			name: "missing protected sym key",
			setup: func(t *testing.T, repo *fakeUserRepo, _ *fakeEntryRepo, _ *fakeDeviceRequestReader) context.Context {
				t.Helper()
				repo.authUser.ProtectedSymKey = ""
				return context.Background()
			},
			wantErrSubstr: "повреждены локальные данные защиты ключа",
		},
		{
			name: "canceled context",
			setup: func(t *testing.T, _ *fakeUserRepo, _ *fakeEntryRepo, _ *fakeDeviceRequestReader) context.Context {
				t.Helper()
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx
			},
			wantErr: context.Canceled,
		},
		{
			name: "request read error",
			setup: func(t *testing.T, _ *fakeUserRepo, _ *fakeEntryRepo, reader *fakeDeviceRequestReader) context.Context {
				t.Helper()
				reader.err = requestErr
				return context.Background()
			},
			wantErr:         requestErr,
			wantReaderCalls: 1,
			wantDirtyCalled: true,
			wantListCalled:  true,
		},
		{
			name: "seal error invalid public key",
			setup: func(t *testing.T, _ *fakeUserRepo, _ *fakeEntryRepo, reader *fakeDeviceRequestReader) context.Context {
				t.Helper()
				reader.req = &DeviceRequest{PublicKey: []byte("invalid"), Fingerprint: "fp"}
				return context.Background()
			},
			wantAnyErr:      true,
			wantReaderCalls: 1,
			wantDirtyCalled: true,
			wantListCalled:  true,
		},
		{
			name: "output write error",
			outPath: func(t *testing.T, dir string) string {
				t.Helper()
				return filepath.Join(dir, "missing-dir", "transfer.gkt")
			},
			wantAnyErr:      true,
			wantReaderCalls: 1,
			wantDirtyCalled: true,
			wantListCalled:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pubRaw, _, fp := newRecipientKey(t)
			user, _ := newTestUser(t, "secret", 55)
			repo := &fakeUserRepo{authUser: user}
			entries := &fakeEntryRepo{}
			reader := &fakeDeviceRequestReader{req: &DeviceRequest{PublicKey: pubRaw, Fingerprint: fp}}
			ctx := context.Background()
			if tt.setup != nil {
				ctx = tt.setup(t, repo, entries, reader)
			}
			dir := t.TempDir()
			outPath := filepath.Join(dir, "transfer.gkt")
			if tt.outPath != nil {
				outPath = tt.outPath(t, dir)
			}

			gotFP, err := NewTransferService(repo, entries, reader, nil, testCodec()).Export(
				ctx, "req.gkreq", outPath, "alice", "secret",
			)
			if gotFP != "" {
				t.Fatalf("fingerprint = %q, want empty", gotFP)
			}
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			case tt.wantErrSubstr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr) {
					t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
				}
			case tt.wantAnyErr:
				if err == nil {
					t.Fatal("expected an error")
				}
			case err != nil:
				t.Fatalf("Export: %v", err)
			}
			if _, statErr := os.Stat(outPath); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("output file should not exist, stat err = %v", statErr)
			}
			if reader.calls != tt.wantReaderCalls {
				t.Fatalf("reader.calls = %d, want %d", reader.calls, tt.wantReaderCalls)
			}
			if entries.dirtyCalled != tt.wantDirtyCalled {
				t.Fatalf("dirtyCalled = %v, want %v", entries.dirtyCalled, tt.wantDirtyCalled)
			}
			if entries.listCalled != tt.wantListCalled {
				t.Fatalf("listCalled = %v, want %v", entries.listCalled, tt.wantListCalled)
			}
		})
	}
}

func TestTransferServiceImportSuccess(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	symKey := testSymKey()
	payload := protectedPayload(t, "secret", symKey, 55)
	path := writeSealedTransfer(t, payload, pubRaw, fp)
	repo := &fakeUserRepo{nextID: 9}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	login, err := NewTransferService(repo, &fakeEntryRepo{}, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if login != "alice" {
		t.Fatalf("login = %q, want alice", login)
	}
	if repo.createdLogin != "alice" || repo.createdSalt == "" || repo.createdProtected == "" {
		t.Fatal("local user was not created")
	}
	if repo.createdSalt != payload.KDFSalt || repo.createdProtected != payload.ProtectedSymKey {
		t.Fatal("local credentials must match transfer payload")
	}
	if !repo.serverUserIDCalled || repo.sessionUserID != 9 || repo.sessionServerUserID != 55 {
		t.Fatal("server user id was not saved")
	}
	gotKey, err := UnlockSymKey("secret", repo.createdSalt, repo.createdProtected)
	if err != nil {
		t.Fatalf("UnlockSymKey: %v", err)
	}
	if !bytes.Equal(gotKey, symKey) {
		t.Fatal("protected symKey does not decrypt to original")
	}
}

func TestTransferServiceImportWrongPassword(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	payload := protectedPayload(t, "secret", testSymKey(), 55)
	path := writeSealedTransfer(t, payload, pubRaw, fp)
	repo := &fakeUserRepo{nextID: 9}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	_, err := NewTransferService(repo, &fakeEntryRepo{}, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "wrong-pass")
	if err == nil || !strings.Contains(err.Error(), "неверный мастер-пароль") {
		t.Fatalf("err = %v, want wrong master password error", err)
	}
	if repo.createdLogin != "" {
		t.Fatal("user should not be created with wrong password")
	}
}

func TestTransferServiceImportOtherUserPresent(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	symKey := testSymKey()
	payload := protectedPayload(t, "secret", symKey, 55)
	path := writeSealedTransfer(t, payload, pubRaw, fp)
	repo := &fakeUserRepo{nextID: 9, users: []domain.User{{ID: 1, Login: "bob"}}}
	entries := &fakeEntryRepo{}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	login, err := NewTransferService(repo, entries, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if login != "alice" || repo.createdLogin != "alice" {
		t.Fatalf("login = %q, createdLogin = %q, want alice", login, repo.createdLogin)
	}
	if entries.hasCalled {
		t.Fatal("entries check should only run for the imported login")
	}
}

func TestTransferServiceImportExistingEmptyUser(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	symKey := testSymKey()
	payload := protectedPayload(t, "secret", symKey, 55)
	path := writeSealedTransfer(t, payload, pubRaw, fp)
	repo := &fakeUserRepo{nextID: 9, users: []domain.User{{ID: 5, Login: "alice"}}}
	entries := &fakeEntryRepo{hasEntries: false}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	login, err := NewTransferService(repo, entries, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if login != "alice" {
		t.Fatalf("login = %q, want alice", login)
	}
	if repo.createdLogin != "" {
		t.Fatal("existing empty user should be updated, not duplicated")
	}
	if !entries.hasCalled || entries.hasUserID != 5 {
		t.Fatalf("HasEntries call = %v user %d, want true user 5", entries.hasCalled, entries.hasUserID)
	}
	if repo.updatedUserID != 5 || repo.updatedSalt != payload.KDFSalt || repo.updatedProtected != payload.ProtectedSymKey {
		t.Fatalf("existing user credentials were not updated: id=%d", repo.updatedUserID)
	}
	if !repo.serverUserIDCalled || repo.sessionUserID != 5 || repo.sessionServerUserID != 55 {
		t.Fatal("server user id was not updated")
	}
}

func TestTransferServiceImportExistingUserWithLocalData(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	payload := protectedPayload(t, "secret", testSymKey(), 55)
	path := writeSealedTransfer(t, payload, pubRaw, fp)
	repo := &fakeUserRepo{users: []domain.User{{ID: 5, Login: "alice"}}}
	entries := &fakeEntryRepo{hasEntries: true}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	_, err := NewTransferService(repo, entries, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
	if err == nil || !strings.Contains(err.Error(), "уже содержит данные") {
		t.Fatalf("err = %v, want existing local data error", err)
	}
	if !entries.hasCalled || entries.hasUserID != 5 {
		t.Fatalf("HasEntries call = %v user %d, want true user 5", entries.hasCalled, entries.hasUserID)
	}
	if repo.createdLogin != "" || repo.updatedUserID != 0 || repo.serverUserIDCalled {
		t.Fatal("local user must not be changed when it already has data")
	}
}

func TestTransferServiceImportNoDeviceKey(t *testing.T) {
	repo := &fakeUserRepo{nextID: 9}
	keys := &fakeDeviceKeyLoader{err: errors.New("нет ключа")}

	_, err := NewTransferService(repo, &fakeEntryRepo{}, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), "unused.gkt", "secret")
	if err == nil {
		t.Fatal("expected key loader error")
	}
	if repo.createdLogin != "" {
		t.Fatal("user should not be created when device key is missing")
	}
}

func TestTransferServiceImportWrongDevice(t *testing.T) {
	_, _, fp := newRecipientKey(t)
	otherPub, _, _ := newRecipientKey(t)
	payload := protectedPayload(t, "secret", testSymKey(), 0)
	path := writeSealedTransfer(t, payload, otherPub, fp)
	pubRaw, privRaw, _ := newRecipientKey(t)
	repo := &fakeUserRepo{nextID: 9}
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}

	_, err := NewTransferService(repo, &fakeEntryRepo{}, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
	if err == nil {
		t.Fatal("expected error for file sealed to another device")
	}
	if repo.createdLogin != "" {
		t.Fatal("user should not be created for another device's file")
	}
}

func TestTransferServiceImportInvalidPayload(t *testing.T) {
	pubRaw, privRaw, fp := newRecipientKey(t)
	keys := &fakeDeviceKeyLoader{priv: privRaw, pub: pubRaw}
	valid := protectedPayload(t, "secret", testSymKey(), 0)
	badVersion := valid
	badVersion.Version = 99
	otherVersion := valid
	otherVersion.Version = 2
	emptyLogin := valid
	emptyLogin.Login = ""
	missingProtection := domain.TransferPayload{Version: transferPayloadVersion, Login: "alice"}
	badKey := protectedPayload(t, "secret", []byte{1, 2, 3}, 0)
	tests := []struct {
		name    string
		payload domain.TransferPayload
		wantSub string
	}{
		{name: "bad version", payload: badVersion, wantSub: "неподдерживаемая версия"},
		{name: "other version", payload: otherVersion, wantSub: "неподдерживаемая версия"},
		{name: "empty login", payload: emptyLogin, wantSub: "отсутствует логин"},
		{name: "missing protection", payload: missingProtection, wantSub: "отсутствуют данные защиты ключа"},
		{name: "bad key", payload: badKey, wantSub: "некорректный ключ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeSealedTransfer(t, tt.payload, pubRaw, fp)
			repo := &fakeUserRepo{nextID: 9}
			_, err := NewTransferService(repo, &fakeEntryRepo{}, &fakeDeviceRequestReader{}, keys, testCodec()).Import(context.Background(), path, "secret")
			if err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("err = %v, want substring %q", err, tt.wantSub)
			}
			if repo.createdLogin != "" {
				t.Fatal("user should not be created for invalid payload")
			}
		})
	}
}
