package grpcadapter

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestBearerToken(t *testing.T) {
	tests := []struct {
		name        string
		hasMetadata bool
		values      []string
		wantToken   string
		wantCode    codes.Code
		wantMsg     string
	}{
		{
			name:        "missing metadata",
			hasMetadata: false,
			wantCode:    codes.Unauthenticated,
			wantMsg:     "missing metadata",
		},
		{
			name:        "missing authorization header",
			hasMetadata: true,
			wantCode:    codes.Unauthenticated,
			wantMsg:     "missing authorization token",
		},
		{
			name:        "empty authorization values",
			hasMetadata: true,
			values:      []string{},
			wantCode:    codes.Unauthenticated,
			wantMsg:     "missing authorization token",
		},
		{
			name:        "empty authorization header",
			hasMetadata: true,
			values:      []string{""},
			wantCode:    codes.Unauthenticated,
			wantMsg:     "invalid authorization header",
		},
		{
			name:        "wrong scheme",
			hasMetadata: true,
			values:      []string{"Basic token-123"},
			wantCode:    codes.Unauthenticated,
			wantMsg:     "invalid authorization header",
		},
		{
			name:        "bearer without space",
			hasMetadata: true,
			values:      []string{"Bearer"},
			wantCode:    codes.Unauthenticated,
			wantMsg:     "invalid authorization header",
		},
		{
			name:        "bearer with space only",
			hasMetadata: true,
			values:      []string{"Bearer "},
			wantCode:    codes.Unauthenticated,
			wantMsg:     "invalid authorization header",
		},
		{
			name:        "valid bearer token",
			hasMetadata: true,
			values:      []string{"Bearer token-123"},
			wantToken:   "token-123",
			wantCode:    codes.OK,
		},
		{
			name:        "lowercase scheme",
			hasMetadata: true,
			values:      []string{"bearer token-123"},
			wantToken:   "token-123",
			wantCode:    codes.OK,
		},
		{
			name:        "mixed case scheme",
			hasMetadata: true,
			values:      []string{"bEaReR token-123"},
			wantToken:   "token-123",
			wantCode:    codes.OK,
		},
		{
			name:        "token with surrounding spaces",
			hasMetadata: true,
			values:      []string{"Bearer   token-123  "},
			wantToken:   "token-123",
			wantCode:    codes.OK,
		},
		{
			name:        "first authorization header is used",
			hasMetadata: true,
			values:      []string{"Bearer first-token", "Bearer second-token"},
			wantToken:   "first-token",
			wantCode:    codes.OK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			if tt.hasMetadata {
				ctx = metadata.NewIncomingContext(ctx, metadata.MD{"authorization": tt.values})
			}

			got, err := bearerToken(ctx)
			if tt.wantCode != codes.OK {
				if status.Code(err) != tt.wantCode || status.Convert(err).Message() != tt.wantMsg {
					t.Fatalf("bearerToken error = %v, want code %v message %q", err, tt.wantCode, tt.wantMsg)
				}
				if got != "" {
					t.Fatalf("bearerToken token = %q, want empty", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("bearerToken unexpected error: %v", err)
			}
			if got != tt.wantToken {
				t.Fatalf("bearerToken token = %q, want %q", got, tt.wantToken)
			}
		})
	}
}
