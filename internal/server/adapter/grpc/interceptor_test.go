package grpcadapter

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/server/auth"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

type fakeSessionChecker struct {
	user      *domain.User
	err       error
	calls     int
	tokenHash []byte
	now       time.Time
}

func (f *fakeSessionChecker) GetUserBySession(_ context.Context, tokenHash []byte, now time.Time) (*domain.User, error) {
	f.calls++
	f.tokenHash = tokenHash
	f.now = now
	return f.user, f.err
}

func authContext(token string) context.Context {
	return metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
}

func TestAuthInterceptorAuthenticate(t *testing.T) {
	checker := &fakeSessionChecker{user: &domain.User{ID: 42}}
	interceptor := NewAuthInterceptor(checker)
	interceptor.now = func() time.Time { return time.Unix(1000, 0) }

	ctx, err := interceptor.authenticate(authContext("token-123"), "/gophkeeper.v1.SyncService/Push")
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	userID, ok := auth.UserID(ctx)
	if !ok || userID != 42 {
		t.Fatalf("userID = %d, ok = %v; want 42, true", userID, ok)
	}
	wantHash := sha256.Sum256([]byte("token-123"))
	if string(checker.tokenHash) != string(wantHash[:]) {
		t.Fatalf("tokenHash = %x, want %x", checker.tokenHash, wantHash)
	}
	if !checker.now.Equal(time.Unix(1000, 0)) {
		t.Fatalf("now = %v", checker.now)
	}

	checker.err = domain.ErrUserNotFound
	_, err = interceptor.authenticate(authContext("token-123"), "/gophkeeper.v1.SyncService/Push")
	if status.Code(err) != codes.Unauthenticated || status.Convert(err).Message() != "invalid or expired session" {
		t.Fatalf("err = %v, want Unauthenticated invalid or expired session", err)
	}

	checker.err = errors.New("db down")
	_, err = interceptor.authenticate(authContext("token-123"), "/gophkeeper.v1.SyncService/Push")
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "не удалось проверить сессию" {
		t.Fatalf("err = %v, want Internal не удалось проверить сессию", err)
	}
}

func TestAuthInterceptorUnaryPublicAndProtected(t *testing.T) {
	checker := &fakeSessionChecker{user: &domain.User{ID: 42}}
	interceptor := NewAuthInterceptor(checker)

	called := false
	h := func(ctx context.Context, _ interface{}) (interface{}, error) {
		called = true
		if _, ok := auth.UserID(ctx); ok {
			t.Fatal("public method context must not have user id")
		}
		return "ok", nil
	}
	if _, err := interceptor.Unary(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: "/gophkeeper.v1.AuthService/LoginStart"}, h); err != nil {
		t.Fatalf("public Unary: %v", err)
	}
	if !called || checker.calls != 0 {
		t.Fatalf("called = %v, checker calls = %d", called, checker.calls)
	}

	called = false
	h = func(ctx context.Context, _ interface{}) (interface{}, error) {
		called = true
		userID, ok := auth.UserID(ctx)
		if !ok || userID != 42 {
			t.Fatalf("userID = %d, ok = %v", userID, ok)
		}
		return "ok", nil
	}
	if _, err := interceptor.Unary(authContext("token-123"), nil, &grpc.UnaryServerInfo{FullMethod: "/gophkeeper.v1.SyncService/Push"}, h); err != nil {
		t.Fatalf("protected Unary: %v", err)
	}
	if !called || checker.calls != 1 {
		t.Fatalf("called = %v, checker calls = %d", called, checker.calls)
	}
}
