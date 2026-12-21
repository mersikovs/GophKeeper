package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sort"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

func (m model) handleCompletedForm() (model, tea.Cmd, bool) {
	slog.Info("form completed", "screen", m.screen, "editing", m.editingEntryID)
	switch m.screen {
	case screenEntryNew:
		return m.handleEntryNewForm()
	case screenEntryMeta:
		return m.handleEntryMetaForm()
	case screenRegister:
		return m.handleRegisterForm()
	case screenLogin:
		return m.handleLoginForm()
	case screenTransferRequest:
		return m.handleTransferRequestForm()
	case screenTransferExport:
		return m.handleTransferExportForm()
	case screenTransferImport:
		return m.handleTransferImportForm()
	default:
		return m, nil, false
	}
}

func (m model) handleEntryNewForm() (model, tea.Cmd, bool) {
	kind := m.form.GetString("kind")
	m.pendingKind = kind
	m.pendingTitle = m.form.GetString("title")

	if kind == domain.KindFile {
		srcPath := m.form.GetString("file_path")
		if srcPath == "" {
			m.err = fmt.Errorf("no file selected")
			return m, nil, true
		}
		info, err := os.Stat(srcPath)
		if err != nil {
			m.err = fmt.Errorf("stat %s: %w", srcPath, err)
			return m, nil, true
		}
		if info.IsDir() {
			m.err = fmt.Errorf("a directory is selected, a file is required")
			return m, nil, true
		}

		// читаем meta_count до nil
		metaCount := m.parseMetaCount()
		m.pendingMetaCount = metaCount
		m.form = nil

		dstDir, err := paths.FilesDir(m.session.User.ID)
		if err != nil {
			m.err = err
			return m, nil, true
		}
		dstName, err := app.StoredFileName()
		if err != nil {
			m.err = fmt.Errorf("generate file name: %w", err)
			return m, nil, true
		}
		m.copying = true
		m.copyTotal = info.Size()
		m.copyDone = 0
		return m, m.track(copyFileCmd(m.cmdCtx(), srcPath, dstDir, dstName, info.Size(), m.session.SymKey, m.sendProgress)), true
	}

	switch kind {
	case domain.KindCredentials:
		m.pendingPayload = &domain.EntryPayload{
			Credentials: &domain.CredentialsPayload{
				Login:    m.form.GetString("login"),
				Password: m.form.GetString("password"),
			},
		}
	case domain.KindCard:
		m.pendingPayload = &domain.EntryPayload{
			Card: &domain.CardPayload{
				Number: m.form.GetString("card_number"),
				Expiry: m.form.GetString("card_expiry"),
				Cvv:    m.form.GetString("card_cvv"),
				Holder: m.form.GetString("card_holder"),
			},
		}
	default:
		m.pendingPayload = &domain.EntryPayload{
			Text: &domain.TextPayload{
				Value: m.form.GetString("value"),
			},
		}
	}

	count := m.parseMetaCount()
	m.pendingMetaCount = count
	slog.Debug("form values", "kind", kind)
	m.form = nil

	if count == 0 {
		if m.editingEntryID != 0 {
			id := m.editingEntryID
			m.editingEntryID = 0
			return m, m.track(updateEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, id, m.pendingKind, m.pendingTitle, m.pendingPayload, map[string]string{}, m.session.SymKey)), true
		}

		return m, m.track(createEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, m.pendingKind, m.pendingTitle, m.pendingPayload, nil, m.session.SymKey)), true
	}

	// открываем форму метаданных (как раньше)
	if m.editingEntryID != 0 {
		existing := m.findEntryMeta(m.editingEntryID)
		if count < len(existing) {
			count = len(existing) // нельзя уменьшить ниже существующих
		}
		m.screen = screenEntryMeta
		m.form = newMetaFormEdit(existing, count)
		return m, m.form.Init(), true
	}
	m.screen = screenEntryMeta
	m.form = newMetaFormCreate(count)
	slog.Info("calling createEntry", "kind", m.pendingKind)
	return m, m.form.Init(), true
}

func (m model) handleEntryMetaForm() (model, tea.Cmd, bool) {
	meta := map[string]string{}
	if m.editingEntryID != 0 {
		existing := m.findEntryMeta(m.editingEntryID)
		keys := make([]string, 0, len(existing))
		for k := range existing {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		for i, k := range keys {
			meta[k] = m.form.GetString(fmt.Sprintf("meta_value_%d", i))
		}
		for i := len(keys); i < m.pendingMetaCount; i++ {
			k := m.form.GetString(fmt.Sprintf("meta_key_%d", i))
			v := m.form.GetString(fmt.Sprintf("meta_value_%d", i))
			if k != "" {
				meta[k] = v
			}
		}
	} else {
		for i := 0; i < m.pendingMetaCount; i++ {
			k := m.form.GetString(fmt.Sprintf("meta_key_%d", i))
			v := m.form.GetString(fmt.Sprintf("meta_value_%d", i))
			if k != "" {
				meta[k] = v
			}
		}
	}
	m.form = nil

	if m.editingEntryID != 0 {
		id := m.editingEntryID
		m.editingEntryID = 0
		return m, m.track(updateEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, id, m.pendingKind, m.pendingTitle, m.pendingPayload, meta, m.session.SymKey)), true
	}

	slog.Info("calling createEntry", "kind", m.pendingKind)
	return m, m.track(createEntryCmd(m.cmdCtx(), m.store, m.codec, m.session.User.ID, m.pendingKind, m.pendingTitle, m.pendingPayload, meta, m.session.SymKey)), true
}

func (m model) handleRegisterForm() (model, tea.Cmd, bool) {
	if !m.form.GetBool("ack") {
		m.form = nil
		m.screen = screenMenu
		m.noticeText = "Регистрация отменена: нужно подтвердить условия хранения ключа."
		return m, nil, true
	}
	login := m.form.GetString("login")
	password := m.form.GetString("password")
	m.form = nil
	return m, m.track(saveUserCmd(m.cmdCtx(), m.store, login, password, m.client)), true
}

func (m model) handleLoginForm() (model, tea.Cmd, bool) {
	login := m.form.GetString("login")
	password := m.form.GetString("password")
	m.loginErr = nil
	m.form = nil

	return m, m.track(loginCmd(m.cmdCtx(), m.store, login, password, m.client)), true
}

func (m model) handleTransferRequestForm() (model, tea.Cmd, bool) {
	requestPath := paths.ExpandUserPath(m.form.GetString("request_path"))
	m.form = nil
	m.screen = screenMenu
	fingerprint, err := m.devices.WriteDeviceRequest(requestPath)
	if err != nil {
		m.noticeText = "Ошибка: " + err.Error()
	} else {
		m.noticeText = fmt.Sprintf("Файл-запрос создан: %s · отпечаток устройства: %s", requestPath, fingerprint)
	}
	return m, nil, true
}

func (m model) handleTransferExportForm() (model, tea.Cmd, bool) {
	requestPath := paths.ExpandUserPath(m.form.GetString("request_path"))
	outputPath := paths.ExpandUserPath(m.form.GetString("output_path"))
	password := m.form.GetString("password")
	m.form = nil
	m.screen = screenWelcome
	recipientFingerprint, err := createTransferFile(context.Background(), requestPath, outputPath, m.store, m.devices, m.codec, m.session.User.Login, password)
	if err != nil {
		m.noticeText = "Ошибка: " + err.Error()
	} else {
		m.noticeText = fmt.Sprintf("Файл переноса создан: %s · отпечаток устройства-получателя: %s", outputPath, recipientFingerprint)
	}
	return m, nil, true
}

func (m model) handleTransferImportForm() (model, tea.Cmd, bool) {
	if !m.form.GetBool("fingerprint_confirmed") {
		m.form = nil
		m.screen = screenMenu
		m.cursor = 0
		m.noticeText = "Импорт отменён: отпечаток устройства не подтверждён."
		return m, nil, true
	}
	transferPath := paths.ExpandUserPath(m.form.GetString("transfer_path"))
	password := m.form.GetString("password")
	m.form = nil
	m.screen = screenMenu
	m.cursor = 0
	m.transferFingerprint = ""
	login, err := importTransferFile(context.Background(), transferPath, password, m.store, m.devices, m.codec)
	if err != nil {
		m.noticeText = "Ошибка: " + err.Error()
	} else {
		m.noticeText = fmt.Sprintf("Ключ перенесён. Войдите как %s с тем же мастер-паролем; данные будут получены с сервера при синхронизации.", login)
	}
	return m, nil, true
}
