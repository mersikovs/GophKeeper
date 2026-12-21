package ui

import (
	"bytes"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/protocodec"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestEditEntryOpensEntryFormAndRoutesKeysToForm(t *testing.T) {
	key := bytes.Repeat([]byte{1}, 32)
	codec := protocodec.Codec{}
	payload, err := app.EncryptEntryPayload(codec, domain.EntryPayload{
		Text: &domain.TextPayload{Value: "old-value"},
	}, key)
	if err != nil {
		t.Fatalf("EncryptEntryPayload() error = %v", err)
	}
	m := model{
		screen:      screenEntries,
		codec:       codec,
		session:     app.Session{SymKey: key},
		entryCursor: 0,
		entries: []domain.Entry{{
			ID:      42,
			Kind:    domain.KindText,
			Title:   "old-title",
			Payload: payload,
		}},
	}

	next, cmd := m.handleEntriesKey(deviceKey("e"))
	if cmd == nil {
		t.Fatal("edit command should return form init cmd")
	}
	if next.screen != screenEntryNew {
		t.Fatalf("screen = %v, want screenEntryNew", next.screen)
	}
	if next.editingEntryID != 42 {
		t.Fatalf("editingEntryID = %d, want 42", next.editingEntryID)
	}
	if next.form == nil {
		t.Fatal("edit form should be created")
	}

	if _, _, handled := next.handleKey(deviceKey("n")); handled {
		t.Fatal("key on edit form must go to the form, not reopen the new entry flow")
	}

	next2, _ := m.handleEntriesKey(deviceKey("n"))
	if next2.editingEntryID != 0 {
		t.Fatalf("new entry must reset editingEntryID, got %d", next2.editingEntryID)
	}
}
