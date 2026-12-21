package ui

import (
	"context"
	"log/slog"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.design/x/clipboard"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

const autoLockTimeout = 5 * time.Minute

type serverLogoutDoneMsg struct{}

func logoutRequestCmd(ctx context.Context, client Remote, token string) tea.Cmd {
	if client == nil || token == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if err := client.Logout(ctx, token); err != nil {
			slog.Warn("server logout failed", "err", err)
		}
		return serverLogoutDoneMsg{}
	}
}

func quitWithLogoutCmd(client Remote, token string) tea.Cmd {
	logout := logoutRequestCmd(context.Background(), client, token)
	if logout == nil {
		return tea.Quit
	}
	return tea.Sequence(logout, tea.Quit)
}

func (m model) confirmQuit() (model, tea.Cmd) {
	if m.quitting {
		return m, nil
	}
	token := m.session.ServerToken
	client := m.client
	m.logActivity(domain.ActionLogout, "")
	m.cancelOps()
	m.clearSessionSecrets()
	m.quitting = true
	return m, quitWithLogoutCmd(client, token)
}

func (m *model) startSession(session app.Session) tea.Cmd {
	m.session.Wipe()
	m.session = session
	m.loggedIn = true
	m.screen = screenWelcome
	m.form = nil
	m.lastActivity = time.Now()
	m.lockGen++
	return autoLockTick(m.lockGen, autoLockTimeout)
}

func (m model) logActivity(action, entryKind string) {
	if m.session.User == nil {
		return
	}
	if err := m.store.AddActivity(context.Background(), m.session.User.ID, action, entryKind); err != nil {
		slog.Warn("activity log failed", "action", action, "err", err)
	}
}

func (m *model) clearSessionSecrets() {
	m.session.Wipe()
	m.pendingPayload = nil
	m.pendingTitle = ""
	m.pendingKind = ""
	m.pendingMetaCount = 0
	m.revealedValue = ""
	m.revealedID = 0
	if m.clipboardExpected != "" {
		if current, err := clipboard.Read(context.Background(), clipboard.FmtText); err == nil &&
			string(current) == m.clipboardExpected {
			_, _ = clipboard.Write(context.Background(), clipboard.FmtText, []byte(""))
		}
		m.clipboardExpected = ""
	}
}

func (m *model) logout() tea.Cmd {
	token := m.session.ServerToken
	client := m.client
	m.logActivity(domain.ActionLogout, "")
	m.clearSessionSecrets()
	m.entries = nil
	m.entriesErr = nil
	m.entryCursor = 0
	m.loggedIn = false
	m.lockGen++
	m.lastActivity = time.Time{}
	m.screen = screenMenu
	m.form = nil
	m.revealedID = 0
	m.revealedValue = ""
	m.noticeKind = ""
	m.noticeSeconds = 0
	m.loginErr = nil
	m.quitConfirming = false
	m.deleteConfirming = false
	m.deleteEntryID = 0
	m.deleteEntryTitle = ""
	m.deleteEntryKind = ""
	m.editingEntryID = 0
	m.syncing = false
	m.conflicts = nil
	m.conflictIdx = 0
	m.syncKnown = false
	m.syncPercent = 0
	m.syncLocalActive = 0
	m.syncLocalClean = 0
	m.syncServerActive = 0
	m.syncPendingPush = 0
	m.syncPendingPull = 0
	m.entriesOffset = 0
	m.activities = nil
	m.activitiesErr = nil
	m.activitiesOffset = 0
	m.deviceList = nil
	m.deviceCurrentID = ""
	m.deviceErr = nil
	m.deviceCursor = 0
	m.devicesLoaded = false
	m.deviceConfirming = false
	m.revokeDeviceID = ""
	m.transferFingerprint = ""
	return logoutRequestCmd(m.cmdCtx(), client, token)
}
