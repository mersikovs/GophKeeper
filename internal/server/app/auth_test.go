package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/bytemare/opaque"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
)

var errBoom = errors.New("boom")

type fakeSession struct {
	userID    int64
	tokenHash []byte
	expiresAt time.Time
}

type fakeAuthStore struct {
	users             map[string]domain.User
	nextID            int64
	getUserErr        error
	createUserErr     error
	pending           map[string]domain.LoginPending
	createPendingErr  error
	getPendingErr     error
	pendingByLogin    int64
	pendingByIP       int64
	countPendingErr   error
	expiredDeleted    int64
	deleteExpiredErr  error
	sessions          []fakeSession
	createSessionErr  error
	deletedHashes     [][]byte
	deleteSessionErr  error
	deletedUserID     int64
	deleteSessionsErr error
}

func newFakeAuthStore() *fakeAuthStore {
	return &fakeAuthStore{
		users:   map[string]domain.User{},
		pending: map[string]domain.LoginPending{},
	}
}

func (f *fakeAuthStore) GetUserByLogin(_ context.Context, login string) (*domain.User, error) {
	if f.getUserErr != nil {
		return nil, f.getUserErr
	}
	u, ok := f.users[login]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return &u, nil
}

func (f *fakeAuthStore) CreateUser(_ context.Context, login string, opaqueRecord []byte) (int64, error) {
	if f.createUserErr != nil {
		return 0, f.createUserErr
	}
	if _, ok := f.users[login]; ok {
		return 0, domain.ErrUserExists
	}
	f.nextID++
	f.users[login] = domain.User{ID: f.nextID, Login: login, OpaqueRecord: opaqueRecord}
	return f.nextID, nil
}

func (f *fakeAuthStore) CreateLoginPending(_ context.Context, p domain.LoginPending) error {
	if f.createPendingErr != nil {
		return f.createPendingErr
	}
	f.pending[p.ExchangeID] = p
	return nil
}

func (f *fakeAuthStore) GetLoginPending(_ context.Context, exchangeID string) (*domain.LoginPending, error) {
	if f.getPendingErr != nil {
		return nil, f.getPendingErr
	}
	p, ok := f.pending[exchangeID]
	if !ok {
		return nil, domain.ErrLoginPendingNotFound
	}
	return &p, nil
}

func (f *fakeAuthStore) DeleteLoginPending(_ context.Context, exchangeID string) error {
	delete(f.pending, exchangeID)
	return nil
}

func (f *fakeAuthStore) CountLoginPending(context.Context, string, string, time.Time) (int64, int64, error) {
	return f.pendingByLogin, f.pendingByIP, f.countPendingErr
}

func (f *fakeAuthStore) DeleteExpiredLoginPending(context.Context, time.Time) (int64, error) {
	return f.expiredDeleted, f.deleteExpiredErr
}

func (f *fakeAuthStore) CreateSession(_ context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	if f.createSessionErr != nil {
		return f.createSessionErr
	}
	f.sessions = append(f.sessions, fakeSession{userID: userID, tokenHash: tokenHash, expiresAt: expiresAt})
	return nil
}

func (f *fakeAuthStore) DeleteSession(_ context.Context, tokenHash []byte) error {
	if f.deleteSessionErr != nil {
		return f.deleteSessionErr
	}
	f.deletedHashes = append(f.deletedHashes, append([]byte(nil), tokenHash...))
	return nil
}

func (f *fakeAuthStore) DeleteSessionsByUser(_ context.Context, userID int64) error {
	if f.deleteSessionsErr != nil {
		return f.deleteSessionsErr
	}
	f.deletedUserID = userID
	return nil
}

func newTestAuth(t *testing.T, st *fakeAuthStore) *Auth {
	t.Helper()
	conf := opaqueconf.Configuration()
	privateKey, publicKey := conf.KeyGen()
	skm := &opaque.ServerKeyMaterial{
		Identity:       opaqueconf.ServerID,
		PrivateKey:     privateKey,
		PublicKeyBytes: publicKey.Encode(),
		OPRFGlobalSeed: conf.GenerateOPRFSeed(),
	}
	auth, err := NewAuth(st, time.Hour, skm)
	if err != nil {
		t.Fatalf("NewAuth: %v", err)
	}
	return auth
}

func requireAppError(t *testing.T, err error, code ErrorCode, msg string) {
	t.Helper()
	var appErr *Error
	if !errors.As(err, &appErr) {
		t.Fatalf("err = %v, want *app.Error", err)
	}
	if appErr.Code != code || appErr.Message != msg {
		t.Fatalf("app.Error = {Code:%d Message:%q}, want {Code:%d Message:%q}",
			appErr.Code, appErr.Message, code, msg)
	}
}

func registrationRecord(t *testing.T, auth *Auth, login, password string) []byte {
	t.Helper()
	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	regReq, err := client.RegistrationInit([]byte(password))
	if err != nil {
		t.Fatalf("RegistrationInit: %v", err)
	}
	respBytes, err := auth.RegisterStart(context.Background(), login, regReq.Serialize())
	if err != nil {
		t.Fatalf("RegisterStart: %v", err)
	}
	regResp, err := client.Deserialize.RegistrationResponse(respBytes)
	if err != nil {
		t.Fatalf("RegistrationResponse: %v", err)
	}
	record, _, err := client.RegistrationFinalize(regResp, opaqueconf.ClientID(login), opaqueconf.ServerID)
	if err != nil {
		t.Fatalf("RegistrationFinalize: %v", err)
	}
	return record.Serialize()
}

func startLogin(t *testing.T, auth *Auth, login, password string) (exchangeID string, ke3 []byte) {
	t.Helper()
	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	ke1, err := client.GenerateKE1([]byte(password))
	if err != nil {
		t.Fatalf("GenerateKE1: %v", err)
	}
	exchangeID, ke2Bytes, err := auth.LoginStart(context.Background(), login, ke1.Serialize(), "127.0.0.1")
	if err != nil {
		t.Fatalf("LoginStart: %v", err)
	}
	ke2, err := client.Deserialize.KE2(ke2Bytes)
	if err != nil {
		t.Fatalf("KE2: %v", err)
	}
	ke3Msg, _, _, err := client.GenerateKE3(ke2, opaqueconf.ClientID(login), opaqueconf.ServerID)
	if err != nil {
		t.Fatalf("GenerateKE3: %v", err)
	}
	return exchangeID, ke3Msg.Serialize()
}

func TestAuthRegisterLoginFlow(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	record := registrationRecord(t, auth, "alice", "secret")
	registered, err := auth.RegisterFinish(ctx, "alice", record)
	if err != nil {
		t.Fatalf("RegisterFinish: %v", err)
	}
	if registered.UserID != 1 || registered.Token == "" {
		t.Fatalf("registered session = %+v", registered)
	}

	exchangeID, ke3 := startLogin(t, auth, "alice", "secret")
	if len(exchangeID) != 64 {
		t.Fatalf("exchangeID length = %d, want 64", len(exchangeID))
	}
	loggedIn, err := auth.LoginFinish(ctx, exchangeID, ke3, "127.0.0.1")
	if err != nil {
		t.Fatalf("LoginFinish: %v", err)
	}
	if loggedIn.UserID != registered.UserID || loggedIn.Token == "" {
		t.Fatalf("logged-in session = %+v", loggedIn)
	}
	if _, ok := st.pending[exchangeID]; ok {
		t.Fatal("login pending was not deleted")
	}
	if len(st.sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(st.sessions))
	}
}

func TestAuthValidationErrors(t *testing.T) {
	ctx := context.Background()

	st := newFakeAuthStore()
	auth := newTestAuth(t, st)

	_, err := auth.RegisterStart(ctx, "ab", nil)
	requireAppError(t, err, CodeInvalidArgument, "логин должен быть не короче 3 символов")

	_, err = auth.RegisterStart(ctx, "alice", []byte("bad"))
	requireAppError(t, err, CodeInvalidArgument, "некорректный запрос регистрации")

	st.users["alice"] = domain.User{ID: 1, Login: "alice"}
	_, err = auth.RegisterStart(ctx, "alice", nil)
	requireAppError(t, err, CodeAlreadyExists, "user already exists")
	delete(st.users, "alice")

	st.getUserErr = errBoom
	_, err = auth.RegisterStart(ctx, "alice", nil)
	requireAppError(t, err, CodeInternal, "не удалось проверить пользователя")
	st.getUserErr = nil

	_, err = auth.RegisterFinish(ctx, "ab", nil)
	requireAppError(t, err, CodeInvalidArgument, "логин должен быть не короче 3 символов")

	_, err = auth.RegisterFinish(ctx, "alice", []byte("bad"))
	requireAppError(t, err, CodeInvalidArgument, "некорректная запись регистрации")

	record := registrationRecord(t, auth, "bob", "secret")
	delete(st.users, "bob")
	st.users["bob"] = domain.User{ID: 99, Login: "bob"}
	_, err = auth.RegisterFinish(ctx, "bob", record)
	requireAppError(t, err, CodeAlreadyExists, "user already exists")
	delete(st.users, "bob")

	record = registrationRecord(t, auth, "carol", "secret")
	st.createUserErr = errBoom
	_, err = auth.RegisterFinish(ctx, "carol", record)
	requireAppError(t, err, CodeInternal, "не удалось создать пользователя")
	st.createUserErr = nil

	_, _, err = auth.LoginStart(ctx, "  ", nil, "127.0.0.1")
	requireAppError(t, err, CodeInvalidArgument, "не указан логин")

	_, _, err = auth.LoginStart(ctx, "alice", []byte("bad"), "127.0.0.1")
	requireAppError(t, err, CodeInvalidArgument, "некорректный запрос входа")

	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	ke1, err := client.GenerateKE1([]byte("secret"))
	if err != nil {
		t.Fatalf("GenerateKE1: %v", err)
	}
	st.createPendingErr = errBoom
	_, _, err = auth.LoginStart(ctx, "alice", ke1.Serialize(), "127.0.0.1")
	requireAppError(t, err, CodeInternal, "не удалось сохранить состояние входа")
	st.createPendingErr = nil

	_, err = auth.LoginFinish(ctx, "  ", nil, "127.0.0.1")
	requireAppError(t, err, CodeInvalidArgument, "не указан exchange_id")

	_, err = auth.LoginFinish(ctx, "missing", nil, "127.0.0.1")
	requireAppError(t, err, CodeUnauthenticated, "invalid or expired login")

	st.getPendingErr = errBoom
	_, err = auth.LoginFinish(ctx, "exchange", nil, "127.0.0.1")
	requireAppError(t, err, CodeInternal, "не удалось загрузить состояние входа")
	st.getPendingErr = nil

	st.pending["expired"] = domain.LoginPending{UserID: 1, ExpiresAt: time.Now().Add(-time.Minute)}
	_, err = auth.LoginFinish(ctx, "expired", nil, "127.0.0.1")
	requireAppError(t, err, CodeUnauthenticated, "invalid login or password")

	st.pending["bad-ke3"] = domain.LoginPending{UserID: 1, ExpiresAt: time.Now().Add(time.Minute)}
	_, err = auth.LoginFinish(ctx, "bad-ke3", []byte("bad"), "127.0.0.1")
	requireAppError(t, err, CodeUnauthenticated, "invalid login or password")
}

func TestAuthLogout(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	if err := auth.Logout(ctx, "session-token"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	want := sha256.Sum256([]byte("session-token"))
	if len(st.deletedHashes) != 1 || string(st.deletedHashes[0]) != string(want[:]) {
		t.Fatalf("deletedHashes = %x, want %x", st.deletedHashes, want)
	}

	err := auth.Logout(ctx, "  ")
	requireAppError(t, err, CodeUnauthenticated, "missing token")

	st.deleteSessionErr = errBoom
	err = auth.Logout(ctx, "token")
	requireAppError(t, err, CodeInternal, "failed to delete session")
}

func TestAuthLogoutAll(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	if err := auth.LogoutAll(ctx, 42); err != nil {
		t.Fatalf("LogoutAll: %v", err)
	}
	if st.deletedUserID != 42 {
		t.Fatalf("deletedUserID = %d, want 42", st.deletedUserID)
	}

	st.deleteSessionsErr = errBoom
	err := auth.LogoutAll(ctx, 42)
	requireAppError(t, err, CodeInternal, "failed to delete sessions")
}

func TestAuthCleanupExpiredPending(t *testing.T) {
	st := newFakeAuthStore()
	st.expiredDeleted = 5
	auth := newTestAuth(t, st)

	n, err := auth.CleanupExpiredPending(context.Background())
	if err != nil {
		t.Fatalf("CleanupExpiredPending: %v", err)
	}
	if n != 5 {
		t.Fatalf("removed = %d, want 5", n)
	}

	st.deleteExpiredErr = errBoom
	_, err = auth.CleanupExpiredPending(context.Background())
	requireAppError(t, err, CodeInternal, "failed to clean up expired login attempts")
}

func TestAuthLoginStartRateLimit(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	ke1, err := client.GenerateKE1([]byte("secret"))
	if err != nil {
		t.Fatalf("GenerateKE1: %v", err)
	}
	for i := 0; i < loginAttemptLimit; i++ {
		if _, _, err := auth.LoginStart(ctx, "alice", ke1.Serialize(), "203.0.113.10"); err != nil {
			t.Fatalf("LoginStart attempt %d: %v", i+1, err)
		}
	}
	_, _, err = auth.LoginStart(ctx, "alice", ke1.Serialize(), "203.0.113.10")
	requireAppError(t, err, CodeResourceExhausted, "too many login attempts, try again later")
}

func TestAuthLoginStartPendingLimit(t *testing.T) {
	st := newFakeAuthStore()
	st.pendingByLogin = maxPendingPerLogin
	auth := newTestAuth(t, st)
	ctx := context.Background()

	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	ke1, err := client.GenerateKE1([]byte("secret"))
	if err != nil {
		t.Fatalf("GenerateKE1: %v", err)
	}
	_, _, err = auth.LoginStart(ctx, "alice", ke1.Serialize(), "203.0.113.11")
	requireAppError(t, err, CodeResourceExhausted, "too many pending login attempts, try again later")

	st.pendingByLogin = 0
	st.pendingByIP = maxPendingPerIP
	st.countPendingErr = errBoom
	_, _, err = auth.LoginStart(ctx, "bob", ke1.Serialize(), "203.0.113.12")
	requireAppError(t, err, CodeInternal, "не удалось проверить состояние входа")
}

func TestAuthLoginFinishFailureLocksAccount(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	record := registrationRecord(t, auth, "alice", "secret")
	if _, err := auth.RegisterFinish(ctx, "alice", record); err != nil {
		t.Fatalf("RegisterFinish: %v", err)
	}
	for i := 0; i < loginFailureLimit; i++ {
		exchangeID, _ := startLogin(t, auth, "alice", "secret")
		_, err := auth.LoginFinish(ctx, exchangeID, []byte("bad-ke3"), "203.0.113.20")
		requireAppError(t, err, CodeUnauthenticated, "invalid login or password")
	}
	client, err := opaqueconf.Configuration().Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	ke1, err := client.GenerateKE1([]byte("secret"))
	if err != nil {
		t.Fatalf("GenerateKE1: %v", err)
	}
	// New IP avoids the per-IP attempt limit from the failure loop.
	_, _, err = auth.LoginStart(ctx, "alice", ke1.Serialize(), "203.0.113.21")
	requireAppError(t, err, CodeResourceExhausted, "too many login attempts, try again later")
}

func TestAuthLoginFinishSessionError(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	ctx := context.Background()

	record := registrationRecord(t, auth, "alice", "secret")
	if _, err := auth.RegisterFinish(ctx, "alice", record); err != nil {
		t.Fatalf("RegisterFinish: %v", err)
	}
	exchangeID, ke3 := startLogin(t, auth, "alice", "secret")
	st.createSessionErr = errBoom
	_, err := auth.LoginFinish(ctx, exchangeID, ke3, "127.0.0.1")
	requireAppError(t, err, CodeInternal, "не удалось создать сессию")
}

func TestAuthIssueSessionUsesInjectedClock(t *testing.T) {
	st := newFakeAuthStore()
	auth := newTestAuth(t, st)
	fixedNow := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	auth.now = func() time.Time { return fixedNow }

	sess, err := auth.issueSession(context.Background(), 42)
	if err != nil {
		t.Fatalf("issueSession: %v", err)
	}
	if sess.UserID != 42 || sess.Token == "" {
		t.Fatalf("session = %+v, want non-empty token for user 42", sess)
	}
	if len(st.sessions) != 1 {
		t.Fatalf("stored sessions = %d, want 1", len(st.sessions))
	}
	want := fixedNow.Add(auth.ttl)
	if !st.sessions[0].expiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want %v", st.sessions[0].expiresAt, want)
	}
}
