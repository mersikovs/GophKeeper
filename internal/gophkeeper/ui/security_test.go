package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type activityStore struct {
	Store
	activityUser      int64
	activityAction    string
	addActivityCalled bool
}

func (s *activityStore) AddActivity(_ context.Context, userID int64, action, _ string) error {
	s.addActivityCalled = true
	s.activityUser = userID
	s.activityAction = action
	return nil
}

func TestClearSessionSecretsWipesKeyAndSensitiveState(t *testing.T) {
	key := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	m := &model{
		session: app.Session{
			User:        &domain.User{ID: 1, Login: "alice"},
			SymKey:      key,
			ServerToken: "token",
		},
		pendingPayload:   &domain.EntryPayload{},
		pendingTitle:     "secret title",
		pendingKind:      domain.KindText,
		pendingMetaCount: 3,
		revealedValue:    "secret value",
		revealedID:       42,
	}

	m.clearSessionSecrets()

	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
	if m.session.SymKey != nil {
		t.Fatal("SymKey should be nil after cleanup")
	}
	if m.session.User != nil || m.session.ServerToken != "" {
		t.Fatal("session user and token should be cleared after cleanup")
	}
	if m.pendingPayload != nil || m.pendingTitle != "" || m.pendingKind != "" || m.pendingMetaCount != 0 {
		t.Fatal("pending entry state was not cleared")
	}
	if m.revealedValue != "" || m.revealedID != 0 {
		t.Fatal("revealed state was not cleared")
	}
}

func TestLogoutClearsSession(t *testing.T) {
	store := &activityStore{}
	key := []byte{1, 2, 3, 4}
	m := &model{
		store:    store,
		loggedIn: true,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			SymKey:      key,
			ServerToken: "token",
		},
	}

	m.logout()

	if !store.addActivityCalled || store.activityUser != 7 || store.activityAction != domain.ActionLogout {
		t.Fatal("logout activity was not recorded")
	}
	if m.session.User != nil || m.session.ServerToken != "" || m.session.SymKey != nil {
		t.Fatal("session secrets were not cleared after logout")
	}
	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
}

func TestQuitSignalRequestsConfirmation(t *testing.T) {
	m := model{
		loggedIn: true,
		session: app.Session{
			User:        &domain.User{ID: 1, Login: "alice"},
			SymKey:      []byte{1, 2, 3},
			ServerToken: "token",
		},
	}

	updated, cmd := m.Update(quitSignalMsg{})
	got := updated.(model)
	if !got.quitConfirming {
		t.Fatal("first signal should open quit confirmation")
	}
	if got.quitting {
		t.Fatal("first signal should not quit immediately")
	}
	if cmd != nil {
		t.Fatal("first signal should not run a command")
	}
	if got.session.ServerToken != "token" {
		t.Fatal("session should stay intact until confirmation")
	}
}

func TestSecondQuitSignalConfirmsLogout(t *testing.T) {
	store := &activityStore{}
	remote := &logoutRemote{}
	key := []byte{1, 2, 3, 4}
	m := model{
		store:    store,
		client:   remote,
		loggedIn: true,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			SymKey:      key,
			ServerToken: "token",
		},
	}

	first, _ := m.Update(quitSignalMsg{})
	second, cmd := first.Update(quitSignalMsg{})
	got := second.(model)
	if !got.quitting {
		t.Fatal("second signal should confirm quit")
	}
	if cmd == nil {
		t.Fatal("confirmed quit should return a logout command")
	}
	if got.session.User != nil || got.session.ServerToken != "" || got.session.SymKey != nil {
		t.Fatal("session secrets were not cleared after quit confirmation")
	}
	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
	if !store.addActivityCalled || store.activityUser != 7 || store.activityAction != domain.ActionLogout {
		t.Fatal("logout activity was not recorded")
	}
}

func TestQuitSignalIgnoredWhileQuitting(t *testing.T) {
	m := model{quitting: true}
	updated, cmd := m.Update(quitSignalMsg{})
	got := updated.(model)
	if cmd != nil {
		t.Fatal("signal while quitting should not run another command")
	}
	if !got.quitting || got.quitConfirming {
		t.Fatal("signal while quitting should be ignored")
	}
}

func TestQuitFilter(t *testing.T) {
	if _, ok := quitFilter(model{}, tea.QuitMsg{}).(quitRequestMsg); !ok {
		t.Fatal("unconfirmed QuitMsg should become quitRequestMsg")
	}
	if _, ok := quitFilter(model{quitting: true}, tea.QuitMsg{}).(tea.QuitMsg); !ok {
		t.Fatal("confirmed quit QuitMsg should pass through")
	}
}

func TestAutoLockLogsOutSession(t *testing.T) {
	store := &activityStore{}
	m := model{
		store:    store,
		loggedIn: true,
		session: app.Session{
			User:        &domain.User{ID: 9, Login: "alice"},
			SymKey:      []byte{1, 2, 3},
			ServerToken: "token",
		},
		lastActivity: time.Now().Add(-autoLockTimeout - time.Second),
		lockGen:      1,
	}

	updated, _ := m.Update(autoLockMsg{gen: 1})
	got := updated.(model)

	if got.loggedIn {
		t.Fatal("session should be logged out after inactivity")
	}
	if got.session.User != nil || got.session.ServerToken != "" || got.session.SymKey != nil {
		t.Fatal("session secrets were not cleared after auto-lock")
	}
	if !store.addActivityCalled || store.activityUser != 9 || store.activityAction != domain.ActionLogout {
		t.Fatal("logout activity was not recorded")
	}
}

type logoutRemote struct {
	Remote
	token string
	calls int
	err   error
}

func (r *logoutRemote) Logout(_ context.Context, token string) error {
	r.calls++
	r.token = token
	return r.err
}

func TestLogoutRequestCmdCallsServerLogout(t *testing.T) {
	remote := &logoutRemote{}
	cmd := logoutRequestCmd(context.Background(), remote, "session-token")
	if cmd == nil {
		t.Fatal("expected logout command")
	}
	msg := cmd()
	if _, ok := msg.(serverLogoutDoneMsg); !ok {
		t.Fatalf("msg = %T, want serverLogoutDoneMsg", msg)
	}
	if remote.calls != 1 || remote.token != "session-token" {
		t.Fatalf("server logout calls = %d token = %q", remote.calls, remote.token)
	}
	if logoutRequestCmd(context.Background(), remote, "") != nil {
		t.Fatal("logout command should be nil without token")
	}
	if logoutRequestCmd(context.Background(), nil, "session-token") != nil {
		t.Fatal("logout command should be nil without client")
	}
}

func TestStartSessionReplacesPreviousKey(t *testing.T) {
	oldKey := []byte{9, 9, 9}
	m := &model{session: app.Session{SymKey: oldKey}}
	newKey := []byte{1, 2, 3}
	user := &domain.User{ID: 1, Login: "alice"}

	m.startSession(app.Session{User: user, SymKey: newKey, ServerToken: "token"})

	for i, b := range oldKey {
		if b != 0 {
			t.Fatalf("previous key byte %d was not wiped: %d", i, b)
		}
	}
	if len(m.session.SymKey) != len(newKey) || m.session.SymKey[0] != newKey[0] {
		t.Fatal("new symKey was not installed")
	}
	if !m.loggedIn || m.screen != screenWelcome || m.session.User != user || m.session.ServerToken != "token" {
		t.Fatal("session state was not initialized")
	}
	if m.lastActivity.IsZero() || m.lockGen == 0 {
		t.Fatal("auto-lock timer was not initialized")
	}
}

func TestAutoLockLogsOutAndWipesKey(t *testing.T) {
	key := []byte{1, 2, 3, 4}
	m := model{
		loggedIn: true,
		session: app.Session{
			SymKey:      key,
			ServerToken: "token",
		},
		lastActivity: time.Now().Add(-autoLockTimeout - time.Second),
		lockGen:      1,
	}

	updated, cmd := m.Update(autoLockMsg{gen: 1})
	got := updated.(model)

	if cmd != nil {
		t.Fatal("auto-lock should not schedule another timer after logout")
	}
	if got.loggedIn {
		t.Fatal("session should be logged out after inactivity")
	}
	if got.session.SymKey != nil || got.session.User != nil || got.session.ServerToken != "" {
		t.Fatal("session secrets should be removed from model after auto-lock")
	}
	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
	if got.screen != screenMenu {
		t.Fatalf("expected menu screen after auto-lock, got %v", got.screen)
	}
	if !strings.Contains(got.noticeText, "Сессия заблокирована") {
		t.Fatalf("expected auto-lock notice, got %q", got.noticeText)
	}
}

func TestAutoLockTimerReschedulesWhileNotIdle(t *testing.T) {
	m := model{
		loggedIn:     true,
		lastActivity: time.Now(),
		lockGen:      1,
	}

	updated, cmd := m.Update(autoLockMsg{gen: 1})
	got := updated.(model)

	if !got.loggedIn {
		t.Fatal("active session should not be locked")
	}
	if cmd == nil {
		t.Fatal("expected auto-lock timer to be rescheduled")
	}
}

func TestAutoLockIgnoresStaleTimer(t *testing.T) {
	key := []byte{1, 2, 3}
	m := model{
		loggedIn:     true,
		session:      app.Session{SymKey: key},
		lastActivity: time.Now().Add(-autoLockTimeout - time.Second),
		lockGen:      2,
	}

	updated, cmd := m.Update(autoLockMsg{gen: 1})
	got := updated.(model)

	if cmd != nil {
		t.Fatal("stale timer should be ignored without rescheduling")
	}
	if !got.loggedIn || len(got.session.SymKey) != len(key) {
		t.Fatal("stale timer must not end the current session")
	}
}

func TestKeyPressRefreshesLastActivity(t *testing.T) {
	old := time.Now().Add(-time.Minute)
	m := model{
		loggedIn:     true,
		screen:       screenWelcome,
		lastActivity: old,
		lockGen:      1,
	}

	updated, _ := m.Update(tea.KeyPressMsg(tea.Key{Code: 'x', Text: "x"}))
	got := updated.(model)

	if !got.lastActivity.After(old) {
		t.Fatal("key press should refresh last activity time")
	}
}
