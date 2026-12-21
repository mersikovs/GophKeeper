package ui

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.design/x/clipboard"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func (m model) handleMsg(msg tea.Msg) (model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case autoLockMsg:
		if !m.loggedIn || msg.gen != m.lockGen {
			return m, nil, true
		}
		if remaining := autoLockTimeout - time.Since(m.lastActivity); remaining > 0 {
			return m, autoLockTick(msg.gen, remaining), true
		}
		logoutCmd := m.logout()
		m.noticeText = fmt.Sprintf("Сессия заблокирована по бездействию (%d мин): ключ удалён из памяти. Войдите снова.", int(autoLockTimeout/time.Minute))
		return m, logoutCmd, true

	case serverLogoutDoneMsg:
		return m, nil, true

	case copyProgressMsg:
		m.copyDone = int64(msg.percent * float64(m.copyTotal))
		return m, nil, true

	case syncStatusMsg:
		if msg.err != nil {
			m.syncKnown = false
			return m, nil, true
		}
		m.syncKnown = true
		m.syncPercent = msg.percent
		m.syncLocalActive = msg.localActive
		m.syncLocalClean = msg.localClean
		m.syncServerActive = msg.serverActive
		m.syncPendingPush = msg.pendingPush
		m.syncPendingPull = msg.pendingPull
		return m, nil, true

	case syncDoneMsg:
		m.syncing = false
		if msg.notice != "" {
			m.noticeText = msg.notice
		}
		if msg.err != nil {
			m.noticeText = "Ошибка синхронизации: " + msg.err.Error()
		}
		if len(msg.conflicts) > 0 {
			m.conflicts = msg.conflicts
			m.conflictIdx = 0
			m.screen = screenConflict
			m.form = nil
		}
		return m, m.refreshSyncStatus(), true

	case conflictResolvedMsg:
		if msg.err != nil {
			m.noticeText = "Ошибка разрешения конфликта: " + msg.err.Error()
			return m, nil, true
		}
		if msg.notice != "" {
			m.noticeText = msg.notice
		}
		if msg.updated != nil {
			for i := range m.conflicts {
				if m.conflicts[i].SyncID == msg.syncID {
					m.conflicts[i] = *msg.updated
					break
				}
			}
			return m, m.refreshSyncStatus(), true
		}
		m.removeConflict(msg.syncID)
		if len(m.conflicts) == 0 {
			sync := m.startSyncIfPossible()
			return m, tea.Batch(m.refreshSyncStatus(), sync), true
		}
		return m, m.refreshSyncStatus(), true

	case copyDoneMsg:
		m.copying = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil, true
		}
		m.pendingPayload = msg.payload
		// если нужны метаданные — открываем форму, иначе сохраняем
		if m.pendingMetaCount == 0 {
			if m.editingEntryID != 0 {
				id := m.editingEntryID
				m.editingEntryID = 0
				return m, m.track(updateEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, id, m.pendingKind, m.pendingTitle, m.pendingPayload, map[string]string{}, m.session.SymKey)), true
			}
			return m, m.track(createEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, m.pendingKind, m.pendingTitle, m.pendingPayload, nil, m.session.SymKey)), true
		}
		if m.editingEntryID != 0 {
			existing := m.findEntryMeta(m.editingEntryID)
			count := m.pendingMetaCount
			if count < len(existing) {
				count = len(existing)
			}
			m.pendingMetaCount = count
			m.screen = screenEntryMeta
			m.form = newMetaFormEdit(existing, count)
			return m, m.form.Init(), true
		}
		m.screen = screenEntryMeta
		m.form = newMetaFormCreate(m.pendingMetaCount)
		return m, m.form.Init(), true
	case userSavedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.form = nil
			m.screen = screenMenu
			m.noticeText = "Ошибка: " + msg.err.Error()
			return m, nil, true
		}
		lockCmd := m.startSession(msg.session)
		if msg.notice != "" {
			m.noticeText = msg.notice
		}
		m.logActivity(domain.ActionRegister, "")
		if m.canSync() {
			m.syncing = true
			return m, tea.Batch(m.track(syncCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID)), lockCmd), true
		}
		return m, lockCmd, true
	case clipboardCopiedMsg:
		m.clipboardExpected = msg.expected
		return m, tea.Tick(10*time.Second, func(time.Time) tea.Msg {
			return clipboardClearMsg(msg)
		}), true

	case clipboardClearMsg:
		current, err := clipboard.Read(context.Background(), clipboard.FmtText)
		if err == nil && string(current) == msg.expected {
			_, _ = clipboard.Write(context.Background(), clipboard.FmtText, []byte(""))
		}
		if m.clipboardExpected == msg.expected {
			m.clipboardExpected = ""
		}
		return m, nil, true
	case connStatusMsg:
		m.connected = msg.ok
		m.connErr = msg.err

		tick := tea.Tick(30*time.Second, func(time.Time) tea.Msg {
			return checkServer(m.cmdCtx(), m.client)
		})
		if msg.ok {
			return m, tea.Batch(tick, m.refreshSyncStatus()), true
		}
		return m, tick, true
	case quitRequestMsg:

		m.quitConfirming = true
		return m, nil, true
	case quitSignalMsg:
		if m.quitting {
			return m, nil, true
		}
		if m.quitConfirming {
			next, cmd := m.confirmQuit()
			return next, cmd, true
		}
		m.quitConfirming = true
		return m, nil, true
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.clampEntryOffset()
		m.clampActivityOffset()
		return m, nil, true

	case entriesLoadedMsg:
		m.entries = msg.entries
		m.entriesErr = msg.err
		m.clampEntryOffset()
		return m, nil, true

	case activitiesLoadedMsg:
		m.activities = msg.activities
		m.activitiesErr = msg.err
		m.activitiesOffset = max(len(m.activities)-m.activityPageSize(), 0)
		m.clampActivityOffset()
		return m, nil, true

	case devicesLoadedMsg:
		m.devicesLoaded = true
		m.deviceCurrentID = msg.currentID
		m.deviceErr = msg.err
		if msg.err != nil {
			m.deviceList = nil
		} else {
			m.deviceList = msg.devices
		}
		m.clampDeviceCursor()
		return m, nil, true

	case deviceRevokedMsg:
		if msg.err != nil {
			m.noticeText = "Ошибка отзыва устройства: " + msg.err.Error()
			return m, nil, true
		}
		m.noticeText = "Устройство отозвано."
		if m.session.User != nil && m.session.ServerToken != "" {
			return m, m.track(loadDevicesCmd(m.cmdCtx(), m.client, m.devices, m.session.ServerToken, m.session.User.ID)), true
		}
		return m, nil, true

	case entryCreatedMsg:
		slog.Info("entryCreatedMsg", "id", msg.id, "err", msg.err)
		if msg.err != nil {
			m.entriesErr = msg.err
			return m, nil, true
		}
		m.screen = screenEntries
		sync := m.startSyncIfPossible()
		return m, tea.Batch(m.track(listEntriesCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID)), sync), true
	case entryDeletedMsg:
		if msg.err != nil {
			m.entriesErr = msg.err
			return m, nil, true
		}
		if m.entryCursor >= len(m.entries)-1 && m.entryCursor > 0 {
			m.entryCursor--
		}
		sync := m.startSyncIfPossible()
		return m, tea.Batch(m.track(listEntriesCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID)), sync), true
	case loginResultMsg:
		slog.Info("loginResultMsg", "symKeyLen", len(msg.session.SymKey), "err", msg.err)
		if msg.err != nil {
			m.loginErr = msg.err
			m.form = nil
			m.screen = screenMenu
			m.noticeText = "Ошибка: " + msg.err.Error()
			return m, nil, true
		}
		lockCmd := m.startSession(msg.session)
		if msg.notice != "" {
			m.noticeText = msg.notice
		}
		m.logActivity(domain.ActionLogin, "")
		if m.canSync() {
			m.syncing = true
			return m, tea.Batch(m.track(syncCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID)), lockCmd), true
		}
		return m, lockCmd, true
	case valueCopiedMsg:
		if msg.err != nil {
			m.entriesErr = msg.err
		}
		return m, nil, true
	case hideRevealedMsg:
		if msg.entryID == m.revealedID {
			m.revealedValue = ""
			m.revealedID = 0
		}
		return m, nil, true
	case noticeTickMsg:
		if m.noticeKind == "" {
			return m, nil, true
		}
		m.noticeSeconds--
		if m.noticeSeconds <= 0 {
			m.noticeKind = ""
			m.noticeSeconds = 0
			return m, nil, true
		}
		return m, noticeTick(), true
	case restoreDoneMsg:
		slog.Info("restoreDoneMsg", "err", msg.err)
		if msg.err != nil {
			m.entriesErr = msg.err
		}
		return m, nil, true
	case entryUpdatedMsg:
		if msg.err != nil {
			m.entriesErr = msg.err
			return m, nil, true
		}
		m.screen = screenEntries
		sync := m.startSyncIfPossible()
		return m, tea.Batch(m.track(listEntriesCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID)), sync), true
	default:
		return m, nil, false
	}
}
