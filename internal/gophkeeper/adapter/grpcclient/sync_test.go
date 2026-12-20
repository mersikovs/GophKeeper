package grpcclient

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRPCError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"unavailable", status.Error(codes.Unavailable, "down"), "сервер недоступен"},
		{"deadline", status.Error(codes.DeadlineExceeded, "slow"), "сервер недоступен"},
		{"unauthenticated", status.Error(codes.Unauthenticated, "bad"), "сервер отклонил токен"},
		{"other", status.Error(codes.Internal, "boom"), "rpc error: code = Internal desc = boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rpcError(tt.err).Error(); got != tt.want {
				t.Fatalf("rpcError = %q, want %q", got, tt.want)
			}
		})
	}

	plain := errors.New("plain error")
	if got := rpcError(plain); !errors.Is(got, plain) {
		t.Fatalf("rpcError(plain) = %v, want original error", got)
	}
}
