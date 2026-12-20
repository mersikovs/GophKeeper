package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

type fakeSessionStore struct {
	userID    int64
	tokenHash []byte
	expiresAt time.Time
	err       error
}

func (f *fakeSessionStore) CreateSession(_ context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	f.userID = userID
	f.tokenHash = tokenHash
	f.expiresAt = expiresAt
	return f.err
}

func (f *fakeSessionStore) DeleteSession(context.Context, []byte) error { return nil }

func (f *fakeSessionStore) DeleteSessionsByUser(context.Context, int64) error { return nil }

func TestIssueSession(t *testing.T) {
	st := &fakeSessionStore{}
	ttl := 5 * time.Minute
	before := time.Now()
	token, err := IssueSession(context.Background(), st, 42, ttl)
	after := time.Now()
	if err != nil {
		t.Fatalf("IssueSession: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatalf("token is not raw URL base64: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("decoded token length = %d, want 32", len(raw))
	}
	if st.userID != 42 {
		t.Fatalf("userID = %d, want 42", st.userID)
	}
	wantHash := sha256.Sum256([]byte(token))
	if string(st.tokenHash) != string(wantHash[:]) {
		t.Fatalf("tokenHash = %x, want %x", st.tokenHash, wantHash)
	}
	if st.expiresAt.Before(before.Add(ttl)) || st.expiresAt.After(after.Add(ttl)) {
		t.Fatalf("expiresAt = %v, want between %v and %v", st.expiresAt, before.Add(ttl), after.Add(ttl))
	}
}

func TestIssueSessionStoreError(t *testing.T) {
	want := errors.New("db down")
	st := &fakeSessionStore{err: want}
	token, err := IssueSession(context.Background(), st, 42, time.Minute)
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if token != "" {
		t.Fatalf("token = %q, want empty", token)
	}
}
