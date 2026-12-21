package ui

import (
	"context"
	"io"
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

type snapshotRequestMsg struct {
	ch chan uiSnapshot
}

type uiSnapshot struct {
	screen        screen
	hasForm       bool
	focusedKey    string
	connected     bool
	loggedIn      bool
	syncing       bool
	err           error
	entries       []domain.Entry
	conflictCount int
	conflictIdx   int
	symKey        []byte
	codec         app.Codec
	view          string
}

func snapshotModel(m model) uiSnapshot {
	snap := uiSnapshot{
		screen:        m.screen,
		hasForm:       m.form != nil,
		connected:     m.connected,
		loggedIn:      m.loggedIn,
		syncing:       m.syncing,
		err:           m.err,
		entries:       cloneEntries(m.entries),
		conflictCount: len(m.conflicts),
		conflictIdx:   m.conflictIdx,
		symKey:        append([]byte(nil), m.session.SymKey...),
		codec:         m.codec,
		view:          m.View().Content,
	}
	if m.form != nil {
		if field := m.form.GetFocusedField(); field != nil {
			snap.focusedKey = field.GetKey()
		}
	}
	return snap
}

func cloneEntries(entries []domain.Entry) []domain.Entry {
	if entries == nil {
		return nil
	}
	out := make([]domain.Entry, len(entries))
	for i, entry := range entries {
		out[i] = entry
		out[i].Payload = append([]byte(nil), entry.Payload...)
		if entry.Metadata != nil {
			out[i].Metadata = make(map[string]string, len(entry.Metadata))
			for k, v := range entry.Metadata {
				out[i].Metadata[k] = v
			}
		}
	}
	return out
}

type headlessProgram struct {
	t    *testing.T
	prog *tea.Program
}

func startHeadlessProgram(t *testing.T, m model) *headlessProgram {
	t.Helper()
	pr, pw := io.Pipe()
	prog := tea.NewProgram(
		m,
		tea.WithFilter(func(current tea.Model, msg tea.Msg) tea.Msg {
			if req, ok := msg.(snapshotRequestMsg); ok {
				select {
				case req.ch <- snapshotModel(current.(model)):
				default:
				}
				return nil
			}
			return msg
		}),
		tea.WithInput(pr),
		tea.WithOutput(io.Discard),
		tea.WithWindowSize(120, 40),
		tea.WithoutRenderer(),
	)
	done := make(chan error, 1)
	go func() {
		_, err := prog.Run()
		done <- err
	}()
	t.Cleanup(func() {
		prog.Quit()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("program exited with error: %v", err)
			}
		case <-time.After(5 * time.Second):
			prog.Kill()
		}
		_ = pw.Close()
		_ = pr.Close()
	})
	return &headlessProgram{t: t, prog: prog}
}

func (h *headlessProgram) snapshot() uiSnapshot {
	h.t.Helper()
	ch := make(chan uiSnapshot, 1)
	h.prog.Send(snapshotRequestMsg{ch: ch})
	select {
	case m := <-ch:
		return m
	case <-time.After(5 * time.Second):
		h.t.Fatal("timeout waiting for UI snapshot")
		return uiSnapshot{}
	}
}

func (h *headlessProgram) waitFor(name string, cond func(uiSnapshot) bool) uiSnapshot {
	h.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		m := h.snapshot()
		if cond(m) {
			return m
		}
		if time.Now().After(deadline) {
			h.t.Fatalf("timeout waiting for %s (screen=%d, loggedIn=%t, syncing=%t, entries=%d, err=%v)",
				name, m.screen, m.loggedIn, m.syncing, len(m.entries), m.err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (h *headlessProgram) key(k tea.Key) {
	h.prog.Send(tea.KeyPressMsg(k))
}

func (h *headlessProgram) text(s string) {
	for _, r := range s {
		h.key(tea.Key{Code: r, Text: string(r)})
	}
}

func (h *headlessProgram) enter() {
	h.key(tea.Key{Code: tea.KeyEnter})
}

func TestUILoginCreateEntryList(t *testing.T) {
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

	client, err := grpcclient.New(srv.Addr, grpcclient.Options{})
	if err != nil {
		t.Fatalf("grpcclient.New() error = %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	st, err := store.Open(filepath.Join(t.TempDir(), "app.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	login := "alice"
	password := "password123"
	registered, err := app.NewAuth(st, client).Register(ctx, login, password)
	if err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	m := newModel("test", st, client, fs.Devices{}, protocodec.Codec{})
	t.Cleanup(m.ops.shutdown)
	ui := startHeadlessProgram(t, m)

	ui.waitFor("menu", func(m uiSnapshot) bool {
		return m.screen == screenMenu && !m.connected
	})
	ui.enter()
	ui.waitFor("login login field", func(m uiSnapshot) bool {
		return m.screen == screenLogin && m.hasForm && m.focusedKey == "login"
	})
	ui.text(login)
	ui.enter()
	ui.waitFor("login password field", func(m uiSnapshot) bool {
		return m.hasForm && m.focusedKey == "password"
	})
	ui.text(password)
	ui.enter()
	ui.waitFor("welcome screen", func(m uiSnapshot) bool {
		return m.screen == screenWelcome && m.loggedIn && !m.syncing
	})

	ui.key(tea.Key{Code: 'e', Text: "e"})
	ui.waitFor("entries screen", func(m uiSnapshot) bool {
		return m.screen == screenEntries && !m.hasForm
	})
	ui.key(tea.Key{Code: 'n', Text: "n"})
	ui.waitFor("new entry kind field", func(m uiSnapshot) bool {
		return m.screen == screenEntryNew && m.hasForm && m.focusedKey == "kind"
	})
	ui.enter()
	ui.waitFor("new entry title field", func(m uiSnapshot) bool {
		return m.hasForm && m.focusedKey == "title"
	})
	ui.text("my-note")
	ui.enter()
	ui.waitFor("new entry value field", func(m uiSnapshot) bool {
		return m.hasForm && m.focusedKey == "value"
	})
	ui.text("secret-value")
	ui.enter()
	ui.waitFor("new entry meta field", func(m uiSnapshot) bool {
		return m.hasForm && m.focusedKey == "meta_count"
	})
	ui.enter()
	got := ui.waitFor("entry in list", func(m uiSnapshot) bool {
		return m.screen == screenEntries && len(m.entries) == 1 && m.entries[0].Title == "my-note" && !m.syncing
	})

	entry := got.entries[0]
	payload, err := app.DecryptEntryPayload(got.codec, got.symKey, entry)
	if err != nil {
		t.Fatalf("DecryptEntryPayload() error = %v", err)
	}
	if payload.Text == nil || payload.Text.Value != "secret-value" {
		t.Fatalf("entry payload = %+v, want text secret-value", payload)
	}
	if !strings.Contains(got.view, "my-note") {
		t.Fatal("entries view does not contain created entry title")
	}

	localUser, err := st.GetUserByLogin(ctx, login)
	if err != nil {
		t.Fatalf("GetUserByLogin() error = %v", err)
	}
	if localUser.ServerUserID == 0 || localUser.ServerUserID != registered.UserID {
		t.Fatalf("local user server id = %d, want local id %d", localUser.ServerUserID, registered.UserID)
	}
	active, total, _, _, err := stack.Store.GetSyncState(ctx, localUser.ServerUserID, 0)
	if err != nil {
		t.Fatalf("GetSyncState() error = %v", err)
	}
	if active != 1 || total != 1 {
		t.Fatalf("server sync state = (%d, %d), want (1, 1)", active, total)
	}
	if !strings.Contains(got.view, "my-note") || got.entries[0].Kind != domain.KindText {
		t.Fatalf("unexpected final UI state: entries=%+v", got.entries)
	}
}
