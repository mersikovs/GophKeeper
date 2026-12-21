package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	tc "github.com/testcontainers/testcontainers-go"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/fs"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/protocodec"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/store"
	"github.com/mersikovs/GophKeeper/internal/integration"
)

func TestUIConflictResolution(t *testing.T) {
	tc.SkipIfProviderIsNotHealthy(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	stack, err := integration.StartStack(ctx)
	if err != nil {
		t.Fatalf("StartStack() error = %v", err)
	}
	t.Cleanup(stack.Close)

	srv, err := stack.StartGRPCServer(time.Hour)
	if err != nil {
		t.Fatalf("StartGRPCServer() error = %v", err)
	}
	t.Cleanup(srv.Close)

	clientA, err := grpcclient.New(srv.Addr, grpcclient.Options{})
	if err != nil {
		t.Fatalf("grpcclient.New(A) error = %v", err)
	}
	t.Cleanup(func() { _ = clientA.Close() })
	clientB, err := grpcclient.New(srv.Addr, grpcclient.Options{})
	if err != nil {
		t.Fatalf("grpcclient.New(B) error = %v", err)
	}
	t.Cleanup(func() { _ = clientB.Close() })

	stA, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatalf("store.Open(A) error = %v", err)
	}
	t.Cleanup(func() { _ = stA.Close() })
	stB, err := store.Open(filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatalf("store.Open(B) error = %v", err)
	}
	t.Cleanup(func() { _ = stB.Close() })

	codec := protocodec.Codec{}
	login := "bob"
	password := "password123"
	reg, err := app.NewAuth(stA, clientA).Register(ctx, login, password)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	entriesA := app.NewEntryService(stA, stA, codec)
	firstA, err := entriesA.Create(ctx, 1, domain.KindText, "base-one", textPayload("base-one-value"), nil, reg.SymKey)
	if err != nil {
		t.Fatalf("Create(base-one) error = %v", err)
	}
	secondA, err := entriesA.Create(ctx, 1, domain.KindText, "base-two", textPayload("base-two-value"), nil, reg.SymKey)
	if err != nil {
		t.Fatalf("Create(base-two) error = %v", err)
	}

	sessionA := app.SyncSession{UserID: 1, Token: reg.ServerToken, SymKey: reg.SymKey}
	syncA := app.NewSync(stA, clientA, fs.Devices{}, codec)
	if result, err := syncA.Run(ctx, sessionA); err != nil || result.Sent != 2 || len(result.Conflicts) != 0 {
		t.Fatalf("initial Sync(A) = (%+v, %v), want sent 2 without conflicts", result, err)
	}

	if _, err := stB.CreateUser(ctx, "seed", "salt", "key"); err != nil {
		t.Fatalf("CreateUser(seed) error = %v", err)
	}
	userA, err := stA.GetUserByLogin(ctx, login)
	if err != nil {
		t.Fatalf("GetUserByLogin(A) error = %v", err)
	}
	userBID, err := stB.CreateUser(ctx, login, userA.KDFSalt, userA.ProtectedSymKey)
	if err != nil {
		t.Fatalf("CreateUser(B) error = %v", err)
	}
	if userBID == userA.ID {
		t.Fatalf("client B local user id = %d, want distinct local id", userBID)
	}
	if err := stB.SetServerUserID(ctx, userBID, userA.ServerUserID); err != nil {
		t.Fatalf("SetServerUserID(B) error = %v", err)
	}

	mB := newModel("test", stB, clientB, fs.Devices{}, codec)
	t.Cleanup(mB.ops.shutdown)
	ui := startHeadlessProgram(t, mB)
	ui.enter()
	ui.waitFor("login login field", func(m model) bool {
		return m.screen == screenLogin && m.form != nil && m.form.GetFocusedField().GetKey() == "login"
	})
	ui.text(login)
	ui.enter()
	ui.waitFor("login password field", func(m model) bool {
		return m.form != nil && m.form.GetFocusedField().GetKey() == "password"
	})
	ui.text(password)
	ui.enter()
	ui.waitFor("welcome screen", func(m model) bool {
		return m.screen == screenWelcome && m.loggedIn && !m.syncing
	})

	initialB, err := stB.ListEntries(ctx, userBID)
	if err != nil {
		t.Fatalf("ListEntries(B) error = %v", err)
	}
	if len(initialB) != 2 {
		t.Fatalf("client B pulled %d entries, want 2", len(initialB))
	}

	if err := entriesA.Update(ctx, 1, firstA, domain.KindText, "A-one", textPayload("A-one-value"), nil, reg.SymKey); err != nil {
		t.Fatalf("Update(A-one) error = %v", err)
	}
	if err := entriesA.Update(ctx, 1, secondA, domain.KindText, "A-two", textPayload("A-two-value"), nil, reg.SymKey); err != nil {
		t.Fatalf("Update(A-two) error = %v", err)
	}
	if result, err := syncA.Run(ctx, sessionA); err != nil || result.Sent != 2 || len(result.Conflicts) != 0 {
		t.Fatalf("second Sync(A) = (%+v, %v), want sent 2 without conflicts", result, err)
	}

	entriesB := app.NewEntryService(stB, stB, codec)
	for _, e := range initialB {
		title := ""
		switch e.Title {
		case "base-one":
			title = "B-one"
		case "base-two":
			title = "B-two"
		default:
			t.Fatalf("unexpected initial entry title %q", e.Title)
		}
		if err := entriesB.Update(ctx, userBID, e.ID, domain.KindText, title, textPayload(title+"-value"), nil, reg.SymKey); err != nil {
			t.Fatalf("Update(%s) error = %v", title, err)
		}
	}

	ui.key(tea.Key{Code: 's', Text: "s"})
	conflictModel := ui.waitFor("conflict screen", func(m model) bool {
		return m.screen == screenConflict && len(m.conflicts) == 2 && !m.syncing && m.conflictIdx == 0
	})
	if !strings.Contains(conflictModel.View().Content, "B-one") {
		t.Fatalf("conflict view does not show local entry title: %s", conflictModel.View().Content)
	}

	ui.key(tea.Key{Code: 'l', Text: "l"})
	ui.waitFor("one conflict remains", func(m model) bool {
		return m.screen == screenConflict && len(m.conflicts) == 1
	})
	ui.key(tea.Key{Code: 's', Text: "s"})
	ui.waitFor("conflicts resolved", func(m model) bool {
		return m.screen == screenWelcome && len(m.conflicts) == 0
	})

	finalEntries, err := stB.ListEntries(ctx, userBID)
	if err != nil {
		t.Fatalf("ListEntries(B) error = %v", err)
	}
	byTitle := make(map[string]domain.Entry, len(finalEntries))
	for _, e := range finalEntries {
		byTitle[e.Title] = e
	}
	if len(byTitle) != 2 || byTitle["B-one"].ID == 0 || byTitle["A-two"].ID == 0 {
		t.Fatalf("final B entries = %v, want B-one and A-two", byTitle)
	}
	localPayload, err := app.DecryptEntryPayload(codec, reg.SymKey, byTitle["B-one"])
	if err != nil || localPayload.Text == nil || localPayload.Text.Value != "B-one-value" {
		t.Fatalf("B-one payload = (%+v, %v), want B-one-value", localPayload, err)
	}
	serverPayload, err := app.DecryptEntryPayload(codec, reg.SymKey, byTitle["A-two"])
	if err != nil || serverPayload.Text == nil || serverPayload.Text.Value != "A-two-value" {
		t.Fatalf("A-two payload = (%+v, %v), want A-two-value", serverPayload, err)
	}

	stats, err := stB.GetLocalSyncStats(ctx, userBID)
	if err != nil {
		t.Fatalf("GetLocalSyncStats(B) error = %v", err)
	}
	if stats.Active != 2 || stats.Clean != 2 || stats.Dirty != 0 {
		t.Fatalf("B sync stats = %+v, want active 2 clean 2 dirty 0", stats)
	}
	active, total, _, _, err := stack.Store.GetSyncState(ctx, userA.ServerUserID, 0)
	if err != nil {
		t.Fatalf("GetSyncState() error = %v", err)
	}
	if active != 2 || total != 2 {
		t.Fatalf("server sync state = (%d, %d), want (2, 2)", active, total)
	}
}

func textPayload(value string) domain.EntryPayload {
	return domain.EntryPayload{Text: &domain.TextPayload{Value: value}}
}
