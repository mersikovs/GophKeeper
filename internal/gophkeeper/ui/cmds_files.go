package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type copyProgressMsg struct{ percent float64 }
type copyDoneMsg struct {
	payload *domain.EntryPayload
	err     error
}

func copyFileCmd(ctx context.Context, srcPath, dstDir, dstName string, size int64, symKey []byte, sendProgress func(float64)) tea.Cmd {
	return func() tea.Msg {
		file, err := app.NewFileService().Import(ctx, srcPath, dstDir, dstName, size, symKey, sendProgress)
		if err != nil {
			return copyDoneMsg{err: err}
		}
		return copyDoneMsg{
			payload: &domain.EntryPayload{File: file},
		}
	}
}

type restoreDoneMsg struct {
	path string
	err  error
}

func restoreFileCmd(ctx context.Context, srcPath, dstPath string, symKey []byte) tea.Cmd {
	return func() tea.Msg {
		if err := app.NewFileService().Restore(ctx, srcPath, dstPath, symKey); err != nil {
			return restoreDoneMsg{err: err}
		}
		return restoreDoneMsg{path: dstPath}
	}
}
