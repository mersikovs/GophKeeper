package grpcadapter

import (
	"context"
	"net"
	"time"

	"github.com/bytemare/opaque"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/server/app"
	serverauth "github.com/mersikovs/GophKeeper/internal/server/auth"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
)

type AuthService struct {
	pb.UnimplementedAuthServiceServer
	auth *app.Auth
}

func NewAuthService(st app.AuthStore, ttl time.Duration, skm *opaque.ServerKeyMaterial) (*AuthService, error) {
	auth, err := app.NewAuth(st, ttl, skm)
	if err != nil {
		return nil, err
	}
	return &AuthService{auth: auth}, nil
}

func (s *AuthService) RegisterStart(ctx context.Context, req *pb.RegisterStartRequest) (*pb.RegisterStartResponse, error) {
	response, err := s.auth.RegisterStart(ctx, req.GetLogin(), req.GetRegistrationRequest())
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/RegisterStart", err)
	}
	return &pb.RegisterStartResponse{RegistrationResponse: response}, nil
}

func (s *AuthService) RegisterFinish(ctx context.Context, req *pb.RegisterFinishRequest) (*pb.AuthResponse, error) {
	session, err := s.auth.RegisterFinish(ctx, req.GetLogin(), req.GetRegistrationRecord())
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/RegisterFinish", err)
	}
	return &pb.AuthResponse{Token: session.Token, UserId: session.UserID}, nil
}

func (s *AuthService) LoginStart(ctx context.Context, req *pb.LoginStartRequest) (*pb.LoginStartResponse, error) {
	exchangeID, ke2, err := s.auth.LoginStart(ctx, req.GetLogin(), req.GetKe1(), clientIP(ctx))
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/LoginStart", err)
	}
	return &pb.LoginStartResponse{ExchangeId: exchangeID, Ke2: ke2}, nil
}

func (s *AuthService) LoginFinish(ctx context.Context, req *pb.LoginFinishRequest) (*pb.AuthResponse, error) {
	session, err := s.auth.LoginFinish(ctx, req.GetExchangeId(), req.GetKe3(), clientIP(ctx))
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/LoginFinish", err)
	}
	return &pb.AuthResponse{Token: session.Token, UserId: session.UserID}, nil
}

func (s *AuthService) Logout(ctx context.Context, _ *pb.LogoutRequest) (*pb.LogoutResponse, error) {
	token, err := bearerToken(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.auth.Logout(ctx, token); err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/Logout", err)
	}
	return &pb.LogoutResponse{}, nil
}

func (s *AuthService) LogoutAll(ctx context.Context, _ *pb.LogoutAllRequest) (*pb.LogoutAllResponse, error) {
	userID, ok := serverauth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	if err := s.auth.LogoutAll(ctx, userID); err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.AuthService/LogoutAll", err)
	}
	return &pb.LogoutAllResponse{}, nil
}

func (s *AuthService) CleanupExpiredPending(ctx context.Context) (int64, error) {
	return s.auth.CleanupExpiredPending(ctx)
}

func clientIP(ctx context.Context) string {
	p, ok := peer.FromContext(ctx)
	if !ok || p.Addr == nil {
		return ""
	}
	host, _, err := net.SplitHostPort(p.Addr.String())
	if err == nil {
		return host
	}
	return p.Addr.String()
}
