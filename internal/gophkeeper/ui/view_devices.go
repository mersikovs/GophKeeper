package ui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
)

func (m model) viewDevices(b *strings.Builder) {
	b.WriteString(titleStyle.Render("Устройства"))
	b.WriteString("\n\n")

	current := m.deviceCurrentID
	if current == "" {
		current = "—"
	}
	fmt.Fprintf(b, "Текущее устройство: %s\n\n", current)

	if m.deviceErr != nil {
		b.WriteString("Ошибка: ")
		b.WriteString(m.deviceErr.Error())
		b.WriteString("\n")
		return
	}
	if !m.devicesLoaded {
		b.WriteString("Загрузка...\n")
		return
	}
	if len(m.deviceList) == 0 {
		b.WriteString("Активных устройств нет.\n")
		return
	}

	for i, d := range m.deviceList {
		mark := ""
		if d.DeviceID == m.deviceCurrentID {
			mark = " (текущее)"
		}
		seen := "—"
		if d.LastSeenAtUnix > 0 {
			seen = time.Unix(d.LastSeenAtUnix, 0).Format("2006-01-02 15:04")
		}
		line := fmt.Sprintf("%s%s  seq %d  %s", d.DeviceID, mark, d.LastAppliedSeq, seen)
		if i == m.deviceCursor {
			b.WriteString(lipgloss.NewStyle().Reverse(true).Render("> " + line))
		} else {
			b.WriteString("  ")
			b.WriteString(line)
		}
		b.WriteString("\n")
	}

	if m.deviceConfirming {
		fmt.Fprintf(b, "\nОтозвать устройство %s? (y/n)\n", m.revokeDeviceID)
		return
	}
	b.WriteString("\nr — отозвать выбранное устройство (кроме текущего)\n")
}
