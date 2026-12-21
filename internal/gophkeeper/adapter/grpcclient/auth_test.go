package grpcclient

import (
	"errors"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestServerRPCError(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded} {
		err := serverRPCError(status.Error(code, "down"))
		if !errors.Is(err, ErrServerUnavailable) {
			t.Fatalf("serverRPCError(%v) = %v, want ErrServerUnavailable", code, err)
		}
	}

	raw := status.Error(codes.Internal, "boom")
	if got := serverRPCError(raw); !errors.Is(got, raw) {
		t.Fatalf("serverRPCError(Internal) = %v, want original error", got)
	}
}
