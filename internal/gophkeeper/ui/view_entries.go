package ui

import (
	"fmt"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func (m model) viewEntries(b *strings.Builder) {
	b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top,
		titleStyle.Render(colTitle.Render("TITLE")),
		titleStyle.Render(colType.Render("TYPE")),
		titleStyle.Render(colValue.Render("VALUE")),
	))
	b.WriteString("\n")

	if m.entriesErr != nil {
		b.WriteString("Ошибка: ")
		b.WriteString(m.entriesErr.Error())
		return
	}
	if len(m.entries) == 0 {
		b.WriteString("Записей пока нет. Нажмите n, чтобы создать первую.\n")
		return
	}

	n := len(m.entries)
	page := m.entriesPageSize()
	start := min(max(m.entriesOffset, 0), max(n-page, 0))
	end := min(start+page, n)

	for i := start; i < end; i++ {
		e := m.entries[i]
		val := "••••••"
		if e.ID == m.revealedID {
			val = truncate(m.revealedValue, 28)
		}
		row := lipgloss.JoinHorizontal(lipgloss.Top,
			colTitle.Render(truncate(e.Title, 28)),
			colType.Render(kindLabel(e.Kind)),
			colValue.Render(val),
		)
		if i == m.entryCursor {
			row = lipgloss.NewStyle().Reverse(true).Render(row)
		}
		b.WriteString(row)
		b.WriteString("\n")
	}

	fmt.Fprintf(b, "\nЗаписи %d–%d из %d", start+1, end, n)
	if start > 0 {
		fmt.Fprintf(b, " · ↑ ещё %d", start)
	}
	if end < n {
		fmt.Fprintf(b, " · ↓ ещё %d", n-end)
	}
	b.WriteString("\n")

	if m.noticeKind != "" {
		b.WriteString("\n")
		switch m.noticeKind {
		case "reveal":
			fmt.Fprintf(b, "[пароль раскрыт, скроется через %dс]\n", m.noticeSeconds)
		case "copy":
			fmt.Fprintf(b, "[скопировано в буфер, очистится через %dс]\n", m.noticeSeconds)
		}
	}

	if m.entryCursor < len(m.entries) {
		e := m.entries[m.entryCursor]
		if len(e.Metadata) > 0 {
			b.WriteString("\nМетаданные:\n")
			keys := make([]string, 0, len(e.Metadata))
			for k := range e.Metadata {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(b, "  %s = %s\n", k, truncate(e.Metadata[k], 40))
			}
		}
	}

	b.WriteString("\nn — новая, e — изменить, d — удалить, p — показать, c — копировать, r — восстановить файл\n")
}

func (m model) viewActivity(b *strings.Builder) {
	b.WriteString("Журнал действий\n\n")
	if m.activitiesErr != nil {
		b.WriteString("Ошибка: ")
		b.WriteString(m.activitiesErr.Error())
		b.WriteString("\n")
		return
	}
	n := len(m.activities)
	if n == 0 {
		b.WriteString("Журнал пока пуст\n")
		return
	}

	page := m.activityPageSize()
	start := min(max(m.activitiesOffset, 0), max(n-page, 0))
	end := min(start+page, n)

	for _, a := range m.activities[start:end] {
		fmt.Fprintf(b, "%-19s  %s\n", truncate(a.Created, 19), activityLabel(a))
	}

	fmt.Fprintf(b, "\nЗаписи %d–%d из %d", start+1, end, n)
	if start > 0 {
		fmt.Fprintf(b, " · ↑ ещё %d", start)
	}
	if end < n {
		fmt.Fprintf(b, " · ↓ ещё %d", n-end)
	}
	b.WriteString("\n")
}

func activityLabel(a domain.Activity) string {
	switch a.Action {
	case domain.ActionRegister:
		return "Регистрация"
	case domain.ActionLogin:
		return "Вход"
	case domain.ActionLogout:
		return "Выход"
	case domain.ActionEntryCreated:
		return "Внесена запись типа " + kindLabel(a.EntryKind)
	case domain.ActionEntryUpdated:
		return "Изменена запись типа " + kindLabel(a.EntryKind)
	case domain.ActionEntryDeleted:
		return "Удалена запись типа " + kindLabel(a.EntryKind)
	default:
		return a.Action
	}
}

func (m model) viewWelcome(b *strings.Builder) {
	if m.session.User != nil {
		fmt.Fprintf(b, "Привет, %s!\n\n", m.session.User.Login)
		if m.syncKnown {
			fmt.Fprintf(b, "Синхронизация: %d%%\n", m.syncPercent)
			fmt.Fprintf(b, "Локально: %d · на сервере: %d · отправить: %d · получить: %d\n\n",
				m.syncLocalActive, m.syncServerActive, m.syncPendingPush, m.syncPendingPull)
		} else if m.session.ServerToken == "" {
			b.WriteString("Синхронизация: не настроена (нет входа на сервер)\n\n")
		}
	}
}

func (m model) viewMenu(b *strings.Builder) {
	for i, item := range menuItems {
		if i == m.cursor {
			b.WriteString(lipgloss.NewStyle().Reverse(true).Render("> " + item))
		} else {
			b.WriteString("  ")
			b.WriteString(item)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nКлюч хранится в памяти только во время работы приложения. Мастер-пароль не восстанавливается.\n")
	b.WriteString("Не оставляйте приложение запущенным без присмотра и используйте шифрование диска.\n")
}

func (m model) viewForm(b *strings.Builder) {
	switch m.screen {
	case screenEntryMeta:
		b.WriteString("Метаданные записи:\n\n")
	case screenTransferRequest:
		b.WriteString("Создание файла-запроса для переноса\n\n")
	case screenTransferExport:
		b.WriteString("Экспорт ключа на другое устройство\n\n")
		b.WriteString("Внимание: переносится только ключ шифрования. Записи и файлы должны быть уже синхронизированы с сервером.\n\n")
	case screenTransferImport:
		b.WriteString("Импорт ключа с другого устройства\n\n")
		if m.transferFingerprint != "" {
			fmt.Fprintf(b, "Отпечаток этого устройства: %s\n", m.transferFingerprint)
			b.WriteString("Сверьте его с отпечатком, который показало старое устройство при создании .gkt. Они должны совпадать.\n\n")
		}
	default:
		// Остальные экраны с формой не требуют заголовка.
	}
	if m.form != nil {
		b.WriteString(m.form.View())
	}
}
func (m model) viewQuitConfirm(b *strings.Builder) {
	b.WriteString("Вы уверены, что хотите выйти? (y/n)")
}

func (m model) viewDeleteConfirm(b *strings.Builder) {
	fmt.Fprintf(b, "Удалить запись «%s»? (y/n)", truncate(m.deleteEntryTitle, 40))
}

func (m model) viewConflict(b *strings.Builder) {
	b.WriteString("Конфликт синхронизации\n\n")
	if len(m.conflicts) == 0 {
		b.WriteString("Конфликтов нет.\n")
		return
	}
	c := m.conflicts[m.conflictIdx]
	fmt.Fprintf(b, "Запись: «%s» (%s)\n\n", truncate(c.Local.Title, 40), kindLabel(c.Local.Kind))

	localState := "изменена локально"
	if c.Local.Deleted {
		localState = "удалена локально"
	}
	remoteState := "изменена на сервере"
	if c.RemoteDeleted {
		remoteState = "удалена на сервере"
	}
	fmt.Fprintf(b, "Локальная версия: %s\n", localState)
	fmt.Fprintf(b, "Серверная версия: %s\n\n", remoteState)

	if c.Local.Deleted {
		b.WriteString("l — оставить удаление\n")
	} else {
		b.WriteString("l — сохранить локальную версию\n")
	}
	if c.RemoteDeleted {
		b.WriteString("s — принять удаление с сервера\n")
	} else {
		b.WriteString("s — принять серверную версию\n")
	}
	if len(m.conflicts) > 1 {
		fmt.Fprintf(b, "\nКонфликт %d из %d\n", m.conflictIdx+1, len(m.conflicts))
	}
}

func payloadDisplayValue(payload domain.EntryPayload) string {
	switch {
	case payload.Credentials != nil:
		return payload.Credentials.Login + " / " + payload.Credentials.Password
	case payload.Card != nil:
		return maskCard(payload.Card.Number) + " " + payload.Card.Expiry
	case payload.File != nil:
		return payload.File.OrigName
	case payload.Text != nil:
		return payload.Text.Value
	default:
		return ""
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func maskCard(number string) string {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, number)
	if len(digits) < 4 {
		return "••••"
	}
	return "•••• " + digits[len(digits)-4:]
}

func kindLabel(kind string) string {
	switch kind {
	case domain.KindText:
		return "text"
	case domain.KindCredentials:
		return "login"
	case domain.KindCard:
		return "card"
	case domain.KindFile:
		return "file"
	default:
		return kind
	}
}
