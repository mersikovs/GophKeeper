package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// View строит текущее представление экрана и возвращает tea.View.
func (m model) View() tea.View {
	var b strings.Builder

	switch {
	case m.quitConfirming:
		m.viewQuitConfirm(&b)
	case m.deleteConfirming:
		m.viewDeleteConfirm(&b)
	default:
		switch m.screen {
		case screenEntries:
			m.viewEntries(&b)
		case screenActivity:
			m.viewActivity(&b)
		case screenDevices:
			m.viewDevices(&b)
		case screenConflict:
			m.viewConflict(&b)
		case screenWelcome:
			m.viewWelcome(&b)
		case screenMenu:
			m.viewMenu(&b)
		default:
			m.viewForm(&b)
		}
	}

	if m.noticeText != "" {
		b.WriteString("\n")
		b.WriteString(m.noticeText)
		b.WriteString("\n")
	}

	b.WriteString("\n")
	b.WriteString(m.renderStatusLine())
	b.WriteString("\n")

	if m.copying {
		b.WriteString("\nКопирование файла: ")
		pct := 0.0
		if m.copyTotal > 0 {
			pct = float64(m.copyDone) / float64(m.copyTotal)
		}
		b.WriteString(m.progress.ViewAs(pct))
	}

	v := tea.NewView(b.String())
	v.AltScreen = true
	v.WindowTitle = fmt.Sprintf("GophKeeper v%s", m.version)
	return v
}

func (m model) renderStatusLine() string {
	left := m.renderConnBadge()
	if badge := m.renderSyncBadge(); badge != "" {
		left += " │ " + badge
	}
	ver := footerStyle.Render(fmt.Sprintf("v%s", m.version))

	if hints := m.screenHints(); hints != "" {
		avail := m.width - lipgloss.Width(left) - lipgloss.Width(ver) - 4
		if avail >= 4 {
			if lipgloss.Width(hints) > avail {
				hints = truncate(hints, avail-1)
			}
			left += " │ " + footerStyle.Render(hints)
		}
	}

	gap := m.width - lipgloss.Width(left) - lipgloss.Width(ver)
	if gap < 2 {
		gap = 2
	}
	return left + strings.Repeat(" ", gap) + ver
}

func (m model) screenHints() string {
	if m.deleteConfirming {
		return "y/enter — удалить · n/esc — отмена"
	}
	if m.quitConfirming {
		return "y/enter — выйти · n/esc — остаться"
	}
	switch m.screen {
	case screenWelcome:
		return "e — записи · l — журнал · p — перенос · s — синхронизация · d — устройства · o — выйти · ctrl+q — выход"
	case screenDevices:
		if m.deviceConfirming {
			return "y/enter — отозвать · n/esc — отмена · ctrl+q — выход"
		}
		return "↑/↓ — выбор · r — отозвать · esc — назад · ctrl+q — выход"
	case screenMenu:
		return "↑/↓ — выбор · enter — выбрать · ctrl+q — выход"
	case screenEntries, screenActivity:
		return "↑/↓ — прокрутка · PgUp/PgDn — страница · esc — назад · ctrl+q — выход"
	case screenTransferRequest, screenTransferExport, screenTransferImport:
		return "enter — подтвердить · esc — отмена · ctrl+q — выход"
	case screenConflict:
		return "l — оставить локальную · s — принять серверную · ctrl+q — выход"
	case screenLogin, screenRegister:
		return "esc — назад в меню · ctrl+q — выход"
	default:
		return "ctrl+q — выход"
	}
}

func (m model) renderSyncBadge() string {
	if !m.syncKnown {
		return ""
	}
	if m.syncing {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("11")).
			Render("↻ синхронизация...")
	}
	total := max(m.syncLocalActive, m.syncServerActive)
	style := lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	if m.syncPercent >= 100 && m.syncPendingPush == 0 && m.syncPendingPull == 0 {
		style = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
		return style.Render(fmt.Sprintf("✓ %d/%d · 100%%", m.syncLocalClean, total))
	}
	return style.Render(fmt.Sprintf("↻ %d/%d · %d%%", m.syncLocalClean, total, m.syncPercent))
}

func (m model) renderConnBadge() string {
	if m.connected {
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color("10")).
			Render("● сервер доступен")
	}
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color("9")).
		Render("○ сервер недоступен")
}
