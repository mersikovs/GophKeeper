package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type fakeUserRepo struct {
	users               []domain.User
	nextID              int64
	createdLogin        string
	createdSalt         string
	createdProtected    string
	updatedUserID       int64
	updatedSalt         string
	updatedProtected    string
	serverUserIDCalled  bool
	sessionUserID       int64
	sessionServerUserID int64
	setServerUserIDErr  error
	authUser            *domain.User
	authErr             error
}

func (f *fakeUserRepo) ListUsers(context.Context) ([]domain.User, error) {
	return f.users, nil
}

func (f *fakeUserRepo) CreateUser(_ context.Context, login, kdfSalt, protectedSymKey string) (int64, error) {
	f.createdLogin = login
	f.createdSalt = kdfSalt
	f.createdProtected = protectedSymKey
	return f.nextID, nil
}

func (f *fakeUserRepo) UpdateUserCredentials(_ context.Context, userID int64, kdfSalt, protectedSymKey string) error {
	f.updatedUserID = userID
	f.updatedSalt = kdfSalt
	f.updatedProtected = protectedSymKey
	return nil
}

func (f *fakeUserRepo) GetUserByLogin(ctx context.Context, _ string) (*domain.User, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if f.authErr != nil {
		return nil, f.authErr
	}
	return f.authUser, nil
}

func (f *fakeUserRepo) SetServerUserID(_ context.Context, userID, serverUserID int64) error {
	f.serverUserIDCalled = true
	f.sessionUserID = userID
	f.sessionServerUserID = serverUserID
	return f.setServerUserIDErr
}

type fakeServerAuth struct {
	token      string
	userID     int64
	err        error
	calls      int
	loginToken string
	loginErr   error
	loginCalls int
	logoutErr  error
}

func (f *fakeServerAuth) Register(context.Context, string, string) (string, int64, error) {
	f.calls++
	if f.err != nil {
		return "", 0, f.err
	}
	return f.token, f.userID, nil
}

func (f *fakeServerAuth) Login(context.Context, string, string) (string, int64, error) {
	f.loginCalls++
	if f.loginErr != nil {
		return "", 0, f.loginErr
	}
	return f.loginToken, f.userID, nil
}

func (f *fakeServerAuth) Logout(context.Context, string) error {
	return f.logoutErr
}

func (f *fakeServerAuth) LogoutAll(context.Context, string) error {
	return nil
}

func TestAuthRegisterSuccess(t *testing.T) {
	repo := &fakeUserRepo{nextID: 7}
	server := &fakeServerAuth{token: "srv-token", userID: 77}

	res, err := NewAuth(repo, server).Register(context.Background(), "alice", "secret")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if res.UserID != 7 || res.Login != "alice" || res.ServerToken != "srv-token" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if len(res.SymKey) != 32 {
		t.Fatalf("SymKey len = %d, want 32", len(res.SymKey))
	}
	if res.ServerUnavailable {
		t.Fatal("ServerUnavailable should be false")
	}
	if repo.createdLogin != "alice" || repo.createdSalt == "" || repo.createdProtected == "" {
		t.Fatal("user was not persisted with credentials")
	}
	if !repo.serverUserIDCalled || repo.sessionUserID != 7 || repo.sessionServerUserID != 77 {
		t.Fatal("server user id was not saved")
	}
}

func TestAuthRegisterDuplicateLogin(t *testing.T) {
	repo := &fakeUserRepo{users: []domain.User{{Login: "alice"}}}
	server := &fakeServerAuth{token: "srv-token"}

	_, err := NewAuth(repo, server).Register(context.Background(), "alice", "secret")
	if err == nil {
		t.Fatal("expected duplicate login error")
	}
	if server.calls != 0 {
		t.Fatal("server should not be called for duplicate login")
	}
	if repo.createdLogin != "" {
		t.Fatal("duplicate user should not be created")
	}
}

func TestAuthRegisterServerUnavailable(t *testing.T) {
	repo := &fakeUserRepo{nextID: 5}
	server := &fakeServerAuth{err: ErrServerUnavailable}

	res, err := NewAuth(repo, server).Register(context.Background(), "alice", "secret")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if !res.ServerUnavailable {
		t.Fatal("ServerUnavailable should be true")
	}
	if res.ServerToken != "" {
		t.Fatalf("ServerToken = %q, want empty", res.ServerToken)
	}
	if repo.createdLogin != "alice" {
		t.Fatal("local user should be created")
	}
	if repo.serverUserIDCalled {
		t.Fatal("server user id should not be saved")
	}
}

func TestAuthRegisterServerRejects(t *testing.T) {
	repo := &fakeUserRepo{nextID: 5}
	server := &fakeServerAuth{err: errors.New("логин уже занят на сервере")}

	_, err := NewAuth(repo, server).Register(context.Background(), "alice", "secret")
	if err == nil {
		t.Fatal("expected server error")
	}
	if repo.createdLogin != "" {
		t.Fatal("local user should not be created when server rejects registration")
	}
}

func newTestUser(t *testing.T, password string, serverUserID int64) (*domain.User, []byte) {
	t.Helper()
	symKey := make([]byte, 32)
	for i := range symKey {
		symKey[i] = byte(i + 1)
	}
	salt, protected, err := ProtectSymKey(password, symKey)
	if err != nil {
		t.Fatalf("ProtectSymKey: %v", err)
	}
	return &domain.User{
		ID:              1,
		Login:           "alice",
		KDFSalt:         base64.StdEncoding.EncodeToString(salt),
		ProtectedSymKey: base64.StdEncoding.EncodeToString(protected),
		ServerUserID:    serverUserID,
	}, symKey
}

func TestAuthLoginLocalUserBindsToServer(t *testing.T) {
	user, symKey := newTestUser(t, "secret", 0)
	repo := &fakeUserRepo{authUser: user}
	server := &fakeServerAuth{token: "bound-token", userID: 88}

	res, err := NewAuth(repo, server).Login(context.Background(), "alice", "secret")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !bytes.Equal(res.SymKey, symKey) {
		t.Fatal("symKey does not match original")
	}
	if res.Notice != LoginNoticeAccountBound || res.NoticeErr != nil {
		t.Fatalf("unexpected notice: %v, err=%v", res.Notice, res.NoticeErr)
	}
	if res.ServerToken != "bound-token" || res.User.ServerUserID != 88 {
		t.Fatal("server binding was not applied to user")
	}
	if !repo.serverUserIDCalled || repo.sessionServerUserID != 88 {
		t.Fatal("server user id was not saved")
	}
}

func TestAuthLoginServerUnavailable(t *testing.T) {
	user, symKey := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	server := &fakeServerAuth{loginErr: ErrServerUnavailable}

	res, err := NewAuth(repo, server).Login(context.Background(), "alice", "secret")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !bytes.Equal(res.SymKey, symKey) {
		t.Fatal("symKey does not match original")
	}
	if res.Notice != LoginNoticeServerUnavailable {
		t.Fatalf("Notice = %v, want LoginNoticeServerUnavailable", res.Notice)
	}
	if res.ServerToken != "" {
		t.Fatalf("ServerToken = %q, want empty", res.ServerToken)
	}
	if repo.serverUserIDCalled {
		t.Fatal("server user id should not be saved when server is unavailable")
	}
	if server.loginCalls != 1 {
		t.Fatalf("server.Login calls = %d, want 1", server.loginCalls)
	}
}

func TestAuthLoginServerAuthFailed(t *testing.T) {
	user, _ := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	server := &fakeServerAuth{loginErr: ErrServerAuthFailed}

	res, err := NewAuth(repo, server).Login(context.Background(), "alice", "secret")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if res.Notice != LoginNoticeServerPasswordMismatch {
		t.Fatalf("Notice = %v, want LoginNoticeServerPasswordMismatch", res.Notice)
	}
	if res.ServerToken != "" {
		t.Fatalf("ServerToken = %q, want empty", res.ServerToken)
	}
}

func TestAuthLoginErrors(t *testing.T) {
	repoErr := errors.New("db failed")
	tests := []struct {
		name    string
		ctx     func() context.Context
		authErr error
		wantErr error
	}{
		{
			name:    "user not found",
			ctx:     func() context.Context { return context.Background() },
			authErr: domain.ErrUserNotFound,
			wantErr: domain.ErrUserNotFound,
		},
		{
			name:    "repository error",
			ctx:     func() context.Context { return context.Background() },
			authErr: repoErr,
			wantErr: repoErr,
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
			user, _ := newTestUser(t, "secret", 55)
			repo := &fakeUserRepo{authUser: user, authErr: tt.authErr}
			server := &fakeServerAuth{token: "unexpected-token"}

			res, err := NewAuth(repo, server).Login(tt.ctx(), "alice", "secret")
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if res.User != nil || len(res.SymKey) != 0 || res.ServerToken != "" ||
				res.Notice != LoginNoticeNone || res.NoticeErr != nil {
				t.Fatalf("result = %+v, want zero value", res)
			}
			if server.calls != 0 || server.loginCalls != 0 {
				t.Fatalf("server calls: register=%d login=%d, want 0", server.calls, server.loginCalls)
			}
		})
	}
}

func TestAuthLoginServerNoticeCases(t *testing.T) {
	loginErr := errors.New("server login failed")
	bindErr := errors.New("bind failed")
	saveErr := errors.New("save server user id failed")

	tests := []struct {
		name               string
		serverUserID       int64
		serverToken        string
		serverUserIDValue  int64
		serverLoginErr     error
		serverRegisterErr  error
		setServerUserIDErr error
		wantNotice         LoginNotice
		wantNoticeErr      error
		wantToken          string
		wantUserServerID   int64
		wantSaved          bool
	}{
		{
			name:             "server login error",
			serverUserID:     55,
			serverLoginErr:   loginErr,
			wantNotice:       LoginNoticeServerLoginError,
			wantNoticeErr:    loginErr,
			wantToken:        "",
			wantUserServerID: 55,
			wantSaved:        false,
		},
		{
			name:              "account bind failed",
			serverUserID:      0,
			serverRegisterErr: bindErr,
			wantNotice:        LoginNoticeAccountBindFailed,
			wantNoticeErr:     bindErr,
			wantToken:         "",
			wantUserServerID:  0,
			wantSaved:         false,
		},
		{
			name:               "set server user id error does not break login",
			serverUserID:       0,
			serverToken:        "bound-token",
			serverUserIDValue:  88,
			setServerUserIDErr: saveErr,
			wantNotice:         LoginNoticeAccountBound,
			wantToken:          "bound-token",
			wantUserServerID:   88,
			wantSaved:          true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user, symKey := newTestUser(t, "secret", tt.serverUserID)
			repo := &fakeUserRepo{authUser: user, setServerUserIDErr: tt.setServerUserIDErr}
			server := &fakeServerAuth{
				token:    tt.serverToken,
				userID:   tt.serverUserIDValue,
				err:      tt.serverRegisterErr,
				loginErr: tt.serverLoginErr,
			}

			res, err := NewAuth(repo, server).Login(context.Background(), "alice", "secret")
			if err != nil {
				t.Fatalf("Login: %v", err)
			}
			if res.Notice != tt.wantNotice {
				t.Fatalf("Notice = %v, want %v", res.Notice, tt.wantNotice)
			}
			if tt.wantNoticeErr != nil {
				if !errors.Is(res.NoticeErr, tt.wantNoticeErr) {
					t.Fatalf("NoticeErr = %v, want %v", res.NoticeErr, tt.wantNoticeErr)
				}
			} else if res.NoticeErr != nil {
				t.Fatalf("NoticeErr = %v, want nil", res.NoticeErr)
			}
			if res.ServerToken != tt.wantToken {
				t.Fatalf("ServerToken = %q, want %q", res.ServerToken, tt.wantToken)
			}
			if res.User.ServerUserID != tt.wantUserServerID {
				t.Fatalf("User.ServerUserID = %d, want %d", res.User.ServerUserID, tt.wantUserServerID)
			}
			if !bytes.Equal(res.SymKey, symKey) {
				t.Fatal("SymKey does not match original")
			}
			if repo.serverUserIDCalled != tt.wantSaved {
				t.Fatalf("serverUserIDCalled = %v, want %v", repo.serverUserIDCalled, tt.wantSaved)
			}
		})
	}
}

func TestAuthLoginWrongPassword(t *testing.T) {
	user, _ := newTestUser(t, "secret", 55)
	repo := &fakeUserRepo{authUser: user}
	server := &fakeServerAuth{token: "srv-token"}

	_, err := NewAuth(repo, server).Login(context.Background(), "alice", "wrong")
	if !errors.Is(err, errInvalidMasterPassword) {
		t.Fatalf("err = %v, want invalid master password", err)
	}
	if server.calls != 0 || server.loginCalls != 0 {
		t.Fatal("server should not be called when local authentication fails")
	}
}
