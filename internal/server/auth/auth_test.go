package auth

import (
	"context"
	"encoding/hex"
	"testing"
)

func TestUserID(t *testing.T) {
	tests := []struct {
		name   string
		ctx    context.Context
		want   int64
		wantOK bool
	}{
		{name: "missing", ctx: context.Background(), want: 0, wantOK: false},
		{name: "value", ctx: WithUserID(context.Background(), 42), want: 42, wantOK: true},
		{name: "zero", ctx: WithUserID(context.Background(), 0), want: 0, wantOK: true},
		{name: "nested", ctx: WithUserID(WithUserID(context.Background(), 1), 2), want: 2, wantOK: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := UserID(tt.ctx)
			if got != tt.want || ok != tt.wantOK {
				t.Fatalf("UserID() = (%d, %t), want (%d, %t)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestHashToken(t *testing.T) {
	tests := []struct {
		name  string
		token string
		want  string
	}{
		{
			name:  "empty token",
			token: "",
			want:  "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		},
		{
			name:  "abc",
			token: "abc",
			want:  "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		},
		{
			name:  "session token",
			token: "session-token",
			want:  "c101e911469c969171040b50d70543313cf968fdef5bacc780776f8fb399ab36",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := HashToken(tt.token)
			if len(got) != 32 {
				t.Fatalf("len(HashToken(%q)) = %d, want 32", tt.token, len(got))
			}
			if hex.EncodeToString(got) != tt.want {
				t.Fatalf("HashToken(%q) = %x, want %s", tt.token, got, tt.want)
			}
		})
	}
}

func TestHashTokenDeterministicAndDistinct(t *testing.T) {
	a1 := HashToken("token-a")
	a2 := HashToken("token-a")
	b := HashToken("token-b")
	upper := HashToken("TOKEN-A")

	if string(a1) != string(a2) {
		t.Fatal("same token must produce the same hash")
	}
	if string(a1) == string(b) {
		t.Fatal("different tokens must produce different hashes")
	}
	if string(a1) == string(upper) {
		t.Fatal("hash must be case-sensitive")
	}
	a1[0] ^= 0xff
	if string(a1) == string(a2) {
		t.Fatal("HashToken must return an independent slice on each call")
	}
}
