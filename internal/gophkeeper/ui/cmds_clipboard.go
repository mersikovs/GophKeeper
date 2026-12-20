package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"golang.design/x/clipboard"
)

type valueCopiedMsg struct{ err error }

type clipboardCopiedMsg struct {
	expected string
}

type clipboardClearMsg struct {
	expected string
}

func copyTextCmd(ctx context.Context, text string) tea.Cmd {
	return func() tea.Msg {
		_, err := clipboard.Write(ctx, clipboard.FmtText, []byte(text))
		if err != nil {
			return valueCopiedMsg{err: err}
		}
		return clipboardCopiedMsg{expected: text}
	}
}
