package ui

import (
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestConflictResolvedLastAutoContinuesSync(t *testing.T) {
	m := model{
		loggedIn: true,
		screen:   screenConflict,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			ServerToken: "token",
		},
		conflicts:   []app.Conflict{{SyncID: "c1"}},
		conflictIdx: 0,
	}

	updated, cmd := m.Update(conflictResolvedMsg{syncID: "c1", notice: "Локальная версия сохранена."})
	got := updated.(model)
	if len(got.conflicts) != 0 || got.screen != screenWelcome {
		t.Fatalf("after last conflict: screen=%v conflicts=%d, want screenWelcome and 0 conflicts", got.screen, len(got.conflicts))
	}
	if !got.syncing {
		t.Fatal("after last conflict sync should continue automatically")
	}
	if cmd == nil {
		t.Fatal("after last conflict continuation command should be returned")
	}
}

func TestConflictResolvedWithRemainingConflictsWaits(t *testing.T) {
	m := model{
		loggedIn: true,
		screen:   screenConflict,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			ServerToken: "token",
		},
		conflicts:   []app.Conflict{{SyncID: "c1"}, {SyncID: "c2"}},
		conflictIdx: 0,
	}

	updated, _ := m.Update(conflictResolvedMsg{syncID: "c1"})
	got := updated.(model)
	if len(got.conflicts) != 1 || got.screen != screenConflict {
		t.Fatalf("after one of two conflicts: screen=%v conflicts=%d, want screenConflict and 1 conflict", got.screen, len(got.conflicts))
	}
	if got.syncing {
		t.Fatal("sync must wait until all conflicts are resolved")
	}
}

func TestWelcomeLogoutKey(t *testing.T) {
	store := &activityStore{}
	remote := &logoutRemote{}
	key := []byte{1, 2, 3, 4}
	m := model{
		store:    store,
		client:   remote,
		loggedIn: true,
		screen:   screenWelcome,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			SymKey:      key,
			ServerToken: "token",
		},
	}

	next, cmd, handled := m.handleWelcomeKey(deviceKey("o"))
	if !handled {
		t.Fatal("o key should be handled on welcome screen")
	}
	if cmd == nil {
		t.Fatal("logout should return server logout command")
	}
	if next.loggedIn || next.screen != screenMenu {
		t.Fatalf("after logout: loggedIn=%t screen=%v, want false and screenMenu", next.loggedIn, next.screen)
	}
	if next.session.User != nil || next.session.ServerToken != "" || next.session.SymKey != nil {
		t.Fatal("session secrets were not cleared after logout")
	}
	for i, b := range key {
		if b != 0 {
			t.Fatalf("key byte %d was not wiped: %d", i, b)
		}
	}
	if next.noticeText != "Вы вышли из аккаунта." {
		t.Fatalf("notice = %q", next.noticeText)
	}
	if !store.addActivityCalled || store.activityUser != 7 || store.activityAction != domain.ActionLogout {
		t.Fatal("logout activity was not recorded")
	}
}
