package ui

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type entriesLoadedMsg struct {
	entries []domain.Entry
	err     error
}

func listEntriesCmd(ctx context.Context, st Store, codec app.Codec, userID int64) tea.Cmd {
	return func() tea.Msg {
		entries, err := app.NewEntryService(st, st, codec).List(ctx, userID)
		return entriesLoadedMsg{entries: entries, err: err}
	}
}

type activitiesLoadedMsg struct {
	activities []domain.Activity
	err        error
}

func listActivitiesCmd(ctx context.Context, st Store, userID int64) tea.Cmd {
	return func() tea.Msg {
		activities, err := app.NewActivityService(st).List(ctx, userID)
		return activitiesLoadedMsg{activities: activities, err: err}
	}
}

type entryCreatedMsg struct {
	id  int64
	err error
}

func createEntryCmd(ctx context.Context, st Store, codec app.Codec, userID int64, kind, title string, payload *domain.EntryPayload, meta map[string]string, symKey []byte) tea.Cmd {
	return func() tea.Msg {
		id, err := app.NewEntryService(st, st, codec).Create(ctx, userID, kind, title, *payload, meta, symKey)
		return entryCreatedMsg{id: id, err: err}
	}
}

type entryDeletedMsg struct{ err error }

func deleteEntryCmd(ctx context.Context, st Store, codec app.Codec, userID, entryID int64, kind string) tea.Cmd {
	return func() tea.Msg {
		err := app.NewEntryService(st, st, codec).Delete(ctx, userID, entryID, kind)
		return entryDeletedMsg{err: err}
	}
}

type hideRevealedMsg struct {
	entryID int64
}

func hideAfter(d time.Duration, entryID int64) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg {
		return hideRevealedMsg{entryID: entryID}
	})
}

type entryUpdatedMsg struct{ err error }

func updateEntryCmd(ctx context.Context, st Store, codec app.Codec, userID, entryID int64, kind, title string, payload *domain.EntryPayload, meta map[string]string, symKey []byte) tea.Cmd {
	return func() tea.Msg {
		err := app.NewEntryService(st, st, codec).Update(ctx, userID, entryID, kind, title, *payload, meta, symKey)
		return entryUpdatedMsg{err: err}
	}
}
