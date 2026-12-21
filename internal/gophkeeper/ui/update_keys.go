package ui

import (
	"path/filepath"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

func (m model) handleKey(msg tea.KeyPressMsg) (model, tea.Cmd, bool) {
	if m.form == nil && m.noticeText != "" {
		m.noticeText = ""
	}

	if m.screen == screenLogin || m.screen == screenRegister ||
		m.screen == screenTransferRequest || m.screen == screenTransferImport {
		if msg.String() == "esc" && !m.filePickerZoomed() {
			m.form = nil
			m.loginErr = nil
			m.err = nil
			m.screen = screenMenu
			return m, nil, true
		}
	}

	if m.screen == screenTransferExport {
		if msg.String() == "esc" && !m.filePickerZoomed() {
			m.form = nil
			m.err = nil
			m.screen = screenWelcome
			return m, nil, true
		}
	}

	if m.screen == screenWelcome {
		if next, cmd, handled := m.handleWelcomeKey(msg); handled {
			return next, cmd, true
		}
	}

	if m.quitConfirming {
		switch msg.String() {
		case "y", "enter":
			next, cmd := m.confirmQuit()
			return next, cmd, true
		case "n", "esc":
			m.quitConfirming = false
		}
		return m, nil, true
	}

	if m.deleteConfirming {
		switch msg.String() {
		case "y", "enter":
			id := m.deleteEntryID
			kind := m.deleteEntryKind
			m.deleteConfirming = false
			m.deleteEntryID = 0
			m.deleteEntryTitle = ""
			m.deleteEntryKind = ""
			if id == m.revealedID {
				m.revealedValue = ""
				m.revealedID = 0
			}
			return m, m.track(deleteEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, id, kind)), true
		case "n", "esc":
			m.deleteConfirming = false
			m.deleteEntryID = 0
			m.deleteEntryTitle = ""
			m.deleteEntryKind = ""
		}
		return m, nil, true
	}

	if m.screen == screenEntries {
		next, cmd := m.handleEntriesKey(msg)
		return next, cmd, true
	}

	if m.screen == screenActivity {
		if next, cmd, handled := m.handleActivityKey(msg); handled {
			return next, cmd, true
		}
	}

	if m.screen == screenDevices {
		if next, cmd, handled := m.handleDevicesKey(msg); handled {
			return next, cmd, true
		}
	}

	if m.screen == screenConflict {
		if next, cmd, handled := m.handleConflictKey(msg); handled {
			return next, cmd, true
		}
	}

	if msg.String() == "ctrl+q" || msg.String() == "ctrl+c" {
		m.quitConfirming = true
		return m, nil, true
	}

	if m.screen == screenMenu {
		next, cmd := m.handleMenuKey(msg)
		return next, cmd, true
	}

	if m.form != nil && (msg.String() == "f2" || msg.String() == "ctrl+d") {
		if fp, ok := m.form.GetFocusedField().(*huh.FilePicker); ok && fp.Zoom() {
			if drive, idx, ok := nextDrive(m.fileDriveIdx); ok {
				fp.CurrentDirectory(drive)
				_, _ = fp.Update(tea.KeyPressMsg(tea.Key{Code: 'g', Text: "g"}))
				fp.Title(filePickerTitle(drive))
				m.fileDriveIdx = idx
			}
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m model) handleWelcomeKey(msg tea.KeyPressMsg) (model, tea.Cmd, bool) {
	if msg.String() == "e" {
		m.screen = screenEntries
		return m, m.track(listEntriesCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID)), true
	}

	if msg.String() == "l" {
		m.screen = screenActivity
		return m, m.track(listActivitiesCmd(m.cmdCtx(), m.store, m.session.User.ID)), true
	}

	if msg.String() == "p" {
		m.screen = screenTransferExport
		m.fileDriveIdx = homeDriveIndex()
		m.form = newTransferExportForm(paths.DefaultDeviceRequestPath(), paths.DefaultTransferPath())
		return m, m.form.Init(), true
	}

	if msg.String() == "o" {
		cmd := m.logout()
		m.noticeText = "Вы вышли из аккаунта."
		return m, cmd, true
	}

	if msg.String() == "d" {
		if m.session.User == nil || m.session.ServerToken == "" {
			m.noticeText = "Список устройств недоступен: нет серверного токена."
			return m, nil, true
		}
		m.screen = screenDevices
		m.deviceList = nil
		m.deviceCurrentID = ""
		m.deviceErr = nil
		m.deviceCursor = 0
		m.devicesLoaded = false
		m.deviceConfirming = false
		m.revokeDeviceID = ""
		return m, m.track(loadDevicesCmd(m.cmdCtx(), m.client, m.devices, m.session.ServerToken, m.session.User.ID)), true
	}

	if msg.String() == "s" {
		if !m.canSync() {
			m.noticeText = "Синхронизация недоступна: нет серверного токена."
			return m, nil, true
		}
		if m.syncing {
			m.noticeText = "Синхронизация уже выполняется..."
			return m, nil, true
		}
		m.syncing = true
		m.noticeText = "Синхронизация..."
		return m, m.track(syncCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID)), true
	}
	return m, nil, false
}

func (m model) handleEntriesKey(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch msg.String() {
	case "e":
		e, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		payload, err := app.DecryptEntryPayload(m.codec, m.session.SymKey, e)
		if err != nil {
			m.entriesErr = err
			return m, nil
		}

		m.editingEntryID = e.ID
		var value, login, password string
		var cardNumber, cardExpiry, cardCVV, cardHolder string
		var filePath string

		switch {
		case payload.Credentials != nil:
			login, password = payload.Credentials.Login, payload.Credentials.Password
		case payload.Card != nil:
			cardNumber = payload.Card.Number
			cardExpiry = payload.Card.Expiry
			cardCVV = payload.Card.Cvv
			cardHolder = payload.Card.Holder
		case payload.File != nil:
			filePath = payload.File.StoredPath
		case payload.Text != nil:
			value = payload.Text.Value
		}
		m.screen = screenEntryNew
		m.fileDriveIdx = homeDriveIndex()
		m.form = newEntryForm(e.Kind, e.Title, value, login, password, cardNumber, cardExpiry, cardCVV, cardHolder, filePath, len(e.Metadata))
		return m, m.form.Init()
	case "p":
		e, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		if m.revealedID == e.ID {
			m.revealedValue = ""
			m.revealedID = 0
			m.noticeKind = ""
			m.noticeSeconds = 0
			return m, nil
		}
		payload, err := app.DecryptEntryPayload(m.codec, m.session.SymKey, e)
		if err != nil {
			m.entriesErr = err
			return m, nil
		}
		m.revealedValue = payloadDisplayValue(payload)
		m.revealedID = e.ID
		return m, tea.Batch(hideAfter(10*time.Second, e.ID), m.startNotice("reveal"))
	case "r":
		e, ok := m.selectedEntry()
		if !ok || e.Kind != domain.KindFile {
			return m, nil
		}
		payload, err := app.DecryptEntryPayload(m.codec, m.session.SymKey, e)
		if err != nil {
			m.entriesErr = err
			return m, nil
		}
		file := payload.File
		if file == nil {
			return m, nil
		}

		restoredDir, err := paths.RestoredDir()
		if err != nil {
			m.entriesErr = err
			return m, nil
		}
		dstPath := filepath.Join(restoredDir, file.OrigName)
		return m, m.track(restoreFileCmd(m.cmdCtx(), file.StoredPath, dstPath, m.session.SymKey))
	case "c":
		e, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		payload, err := app.DecryptEntryPayload(m.codec, m.session.SymKey, e)
		if err != nil {
			m.entriesErr = err
			return m, nil
		}

		var toCopy string
		switch {
		case payload.Credentials != nil:
			toCopy = payload.Credentials.Password
		case payload.Card != nil:
			toCopy = payload.Card.Number
		case payload.File != nil:
			toCopy = payload.File.OrigName
		case payload.Text != nil:
			toCopy = payload.Text.Value
		}
		return m, m.track(copyTextCmd(m.cmdCtx(), toCopy))

	case "C":
		e, ok := m.selectedEntry()
		if !ok || e.Kind != domain.KindCredentials {
			return m, nil
		}
		payload, err := app.DecryptEntryPayload(m.codec, m.session.SymKey, e)
		if err != nil {
			return m, nil
		}
		login := ""
		if payload.Credentials != nil {
			login = payload.Credentials.Login
		}
		return m, m.track(copyTextCmd(m.cmdCtx(), login))

	case "esc":
		m.revealedValue = ""
		m.revealedID = 0
		m.screen = screenWelcome
		return m, nil

	case "n":
		m.editingEntryID = 0
		m.screen = screenEntryNew
		m.fileDriveIdx = homeDriveIndex()
		m.form = newEntryForm(domain.KindText, "", "", "", "", "", "", "", "", "", 0)
		return m, m.form.Init()

	case "up", "k":
		if m.entryCursor > 0 {
			m.entryCursor--
		}
		m.clampEntryOffset()
		return m, nil

	case "down", "j":
		if m.entryCursor < len(m.entries)-1 {
			m.entryCursor++
		}
		m.clampEntryOffset()
		return m, nil

	case "pgup", "pageup":
		m.entryCursor = max(m.entryCursor-m.entriesPageSize(), 0)
		m.clampEntryOffset()
		return m, nil

	case "pgdown", "pagedown":
		m.entryCursor = min(m.entryCursor+m.entriesPageSize(), max(len(m.entries)-1, 0))
		m.clampEntryOffset()
		return m, nil

	case "d":
		if e, ok := m.selectedEntry(); ok {
			m.deleteConfirming = true
			m.deleteEntryID = e.ID
			m.deleteEntryTitle = e.Title
			m.deleteEntryKind = e.Kind
		}
		return m, nil
	}
	return m, nil // на screenEntries другие клавиши игнорируем
}

func (m model) handleActivityKey(msg tea.KeyPressMsg) (model, tea.Cmd, bool) {
	switch msg.String() {
	case "esc":
		m.screen = screenWelcome
		return m, nil, true
	case "up", "k":
		m.activitiesOffset--
		m.clampActivityOffset()
		return m, nil, true
	case "down", "j":
		m.activitiesOffset++
		m.clampActivityOffset()
		return m, nil, true
	case "pgup", "pageup":
		m.activitiesOffset -= m.activityPageSize()
		m.clampActivityOffset()
		return m, nil, true
	case "pgdown", "pagedown":
		m.activitiesOffset += m.activityPageSize()
		m.clampActivityOffset()
		return m, nil, true
	}
	return m, nil, false
}

func (m model) handleDevicesKey(msg tea.KeyPressMsg) (model, tea.Cmd, bool) {
	if m.deviceConfirming {
		switch msg.String() {
		case "y", "enter":
			id := m.revokeDeviceID
			m.deviceConfirming = false
			m.revokeDeviceID = ""
			if id == "" || m.session.User == nil || m.session.ServerToken == "" {
				return m, nil, true
			}
			return m, m.track(revokeDeviceCmd(m.cmdCtx(), m.client, m.devices, m.session.ServerToken, m.session.User.ID, id)), true
		case "n", "esc":
			m.deviceConfirming = false
			m.revokeDeviceID = ""
		}
		return m, nil, true
	}

	switch msg.String() {
	case "esc":
		m.screen = screenWelcome
		m.deviceConfirming = false
		m.revokeDeviceID = ""
		return m, nil, true
	case "up", "k":
		if m.deviceCursor > 0 {
			m.deviceCursor--
		}
		return m, nil, true
	case "down", "j":
		if m.deviceCursor < len(m.deviceList)-1 {
			m.deviceCursor++
		}
		return m, nil, true
	case "r":
		if m.deviceCursor < 0 || m.deviceCursor >= len(m.deviceList) {
			return m, nil, true
		}
		d := m.deviceList[m.deviceCursor]
		if d.DeviceID == m.deviceCurrentID {
			m.noticeText = "Нельзя отозвать текущее устройство."
			return m, nil, true
		}
		m.deviceConfirming = true
		m.revokeDeviceID = d.DeviceID
		return m, nil, true
	}
	return m, nil, false
}

func (m model) handleConflictKey(msg tea.KeyPressMsg) (model, tea.Cmd, bool) {
	switch msg.String() {
	case "l":
		if len(m.conflicts) > 0 {
			c := m.conflicts[m.conflictIdx]
			return m, m.track(resolveConflictLocalCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID, c)), true
		}
		return m, nil, true
	case "s":
		if len(m.conflicts) > 0 {
			c := m.conflicts[m.conflictIdx]
			return m, m.track(acceptServerConflictCmd(m.cmdCtx(), m.store, m.session.SymKey, m.client, m.devices, m.codec, m.session.ServerToken, m.session.User.ID, c)), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m model) handleMenuKey(msg tea.KeyPressMsg) (model, tea.Cmd) {
	switch {
	case key.Matches(msg, keys.Up):
		if m.cursor > 0 {
			m.cursor--
		}
	case key.Matches(msg, keys.Down):
		if m.cursor < len(menuItems)-1 {
			m.cursor++
		}
	case msg.String() == "enter":
		switch m.cursor {
		case 0:
			m.screen = screenLogin
			m.form = newLoginForm()
			return m, m.form.Init()
		case 1:
			m.screen = screenRegister
			m.form = newRegisterForm()
			return m, m.form.Init()
		case 2:
			m.screen = screenTransferRequest
			m.fileDriveIdx = homeDriveIndex()
			m.form = newTransferRequestForm(paths.DefaultDeviceRequestPath())
			return m, m.form.Init()
		case 3:
			fingerprint, err := deviceFingerprint(m.devices)
			if err != nil {
				m.noticeText = "Ошибка: " + err.Error()
				return m, nil
			}
			m.transferFingerprint = fingerprint
			m.screen = screenTransferImport
			m.fileDriveIdx = homeDriveIndex()
			m.form = newTransferImportForm(paths.DefaultTransferPath())
			return m, m.form.Init()
		}
	}
	return m, nil
}
