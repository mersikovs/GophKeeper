package ui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestOpsShutdownCancelsAndWaits(t *testing.T) {
	op := newOps()
	started := make(chan struct{})
	finished := make(chan struct{})

	cmd := op.track(func() tea.Msg {
		close(started)
		<-op.ctx.Done()
		close(finished)
		return nil
	})
	go cmd()

	<-started
	op.shutdown()

	select {
	case <-finished:
	default:
		t.Fatal("shutdown returned before tracked command finished")
	}
	if op.ctx.Err() == nil {
		t.Fatal("shutdown did not cancel ops context")
	}
}

func TestConfirmQuitCancelsOps(t *testing.T) {
	op := newOps()
	store := &activityStore{}
	remote := &logoutRemote{}
	m := model{
		ops:      op,
		store:    store,
		client:   remote,
		loggedIn: true,
		session: app.Session{
			User:        &domain.User{ID: 1, Login: "alice"},
			SymKey:      []byte{1, 2, 3},
			ServerToken: "token",
		},
	}

	next, cmd := m.confirmQuit()
	if !next.quitting {
		t.Fatal("confirmQuit should mark model as quitting")
	}
	if cmd == nil {
		t.Fatal("confirmQuit should return a logout command")
	}
	if op.ctx.Err() != context.Canceled {
		t.Fatalf("ops ctx err = %v, want context.Canceled", op.ctx.Err())
	}
	if next.session.ServerToken != "" || next.session.SymKey != nil {
		t.Fatal("session secrets were not cleared")
	}
}
