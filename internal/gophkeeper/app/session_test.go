package app

import (
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestSessionWipe(t *testing.T) {
	user := &domain.User{ID: 1, Login: "alice"}
	key := []byte{1, 2, 3}
	s := &Session{
		User:        user,
		SymKey:      key,
		ServerToken: "token",
	}

	s.Wipe()

	if s.User != nil || s.SymKey != nil || s.ServerToken != "" {
		t.Fatal("session secrets should be cleared after wipe")
	}
	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
}
