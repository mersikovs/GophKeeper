package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

type noticeTickMsg struct{}

func noticeTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return noticeTickMsg{}
	})
}
