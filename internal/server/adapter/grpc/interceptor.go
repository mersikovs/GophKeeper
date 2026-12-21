package grpcadapter

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/server/auth"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// SessionChecker проверяет сессию по хешу токена и возвращает её владельца.
type SessionChecker interface {
	GetUserBySession(ctx context.Context, tokenHash []byte, now time.Time) (*domain.User, error)
}

// AuthInterceptor проверяет Bearer-токен в gRPC-метаданных и кладёт userID в
// контекст защищённых методов.
type AuthInterceptor struct {
	sessions SessionChecker
	now      func() time.Time
}

// NewAuthInterceptor создаёт интерцептор, проверяющий сессии через sessions.
func NewAuthInterceptor(sessions SessionChecker) *AuthInterceptor {
	return &AuthInterceptor{sessions: sessions, now: time.Now}
}

// Unary — grpc.UnaryServerInterceptor: пропускает публичные методы, для
// остальных аутентифицирует запрос и передаёт обработчику контекст с userID.
func (i *AuthInterceptor) Unary(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	if isPublicMethod(info.FullMethod) {
		return handler(ctx, req)
	}
	ctx, err := i.authenticate(ctx, info.FullMethod)
	if err != nil {
		return nil, err
	}
	return handler(ctx, req)
}

// Stream — grpc.StreamServerInterceptor: как Unary, но для потоковых RPC.
func (i *AuthInterceptor) Stream(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	if isPublicMethod(info.FullMethod) {
		return handler(srv, ss)
	}
	ctx, err := i.authenticate(ss.Context(), info.FullMethod)
	if err != nil {
		return err
	}
	wrapped := &authServerStream{ServerStream: ss, ctx: ctx}
	return handler(srv, wrapped)
}

// isPublicMethod сообщает, можно ли вызывать метод без аутентификации
func isPublicMethod(method string) bool {
	switch method {
	case "/gophkeeper.v1.AuthService/RegisterStart",
		"/gophkeeper.v1.AuthService/RegisterFinish",
		"/gophkeeper.v1.AuthService/LoginStart",
		"/gophkeeper.v1.AuthService/LoginFinish",
		"/gophkeeper.v1.PingService/Ping",
		"/grpc.health.v1.Health/Check",
		"/grpc.health.v1.Health/Watch":
		return true
	default:
		return false
	}
}

// authenticate извлекает Bearer-токен, проверяет сессию по его SHA-256-хешу и
// возвращает контекст с userID
func (i *AuthInterceptor) authenticate(ctx context.Context, method string) (context.Context, error) {
	token, err := bearerToken(ctx)
	if err != nil {
		return ctx, err
	}
	if token == "" {
		return ctx, status.Error(codes.Unauthenticated, "empty token")
	}
	user, err := i.sessions.GetUserBySession(ctx, auth.HashToken(token), i.now())
	if err != nil {
		if errors.Is(err, domain.ErrUserNotFound) {
			return ctx, status.Error(codes.Unauthenticated, "invalid or expired session")
		}
		slog.Error("rpc internal error", "method", method, "user_id", int64(0), "err", err)
		return ctx, status.Error(codes.Internal, "не удалось проверить сессию")
	}
	return auth.WithUserID(ctx, user.ID), nil
}

type authServerStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *authServerStream) Context() context.Context {
	return s.ctx
}
