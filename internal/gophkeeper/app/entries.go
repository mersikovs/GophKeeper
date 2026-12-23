package app

import (
	"context"
	"log/slog"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

// EntryService — прикладной сервис записей
type EntryService struct {
	entries  EntryRepo
	activity ActivityRepo
	codec    Codec
}

// NewEntryService создаёт EntryService с репозиториями записей, журналом и сериализатором
func NewEntryService(entries EntryRepo, activity ActivityRepo, codec Codec) *EntryService {
	return &EntryService{entries: entries, activity: activity, codec: codec}
}

// Create шифрует payload новой записи и сохраняет её в локальном хранилище.
// Возвращает ID созданной записи. При ошибке шифрования или сохранения запись
// не создаётся и событие не записываеться.
func (s *EntryService) Create(ctx context.Context, userID int64, kind, title string, payload domain.EntryPayload, meta map[string]string, symKey []byte) (int64, error) {
	encrypted, err := EncryptEntryPayload(s.codec, payload, symKey)
	if err != nil {
		return 0, err
	}
	id, err := s.entries.CreateEntry(ctx, userID, kind, title, encrypted, meta)
	if err == nil {
		if err := s.activity.AddActivity(ctx, userID, domain.ActionEntryCreated, kind); err != nil {
			slog.Warn("add activity failed", "action", domain.ActionEntryCreated, "err", err)
		}
	}
	return id, err
}

// Update шифрует новый payload существующей записи и сохраняет изменения локально.
//
// При ошибке шифрования или сохранения изменения не применяются и событие не
// записывается.
//
// Используется при редактировании записи.
func (s *EntryService) Update(ctx context.Context, userID, entryID int64, kind, title string, payload domain.EntryPayload, meta map[string]string, symKey []byte) error {
	encrypted, err := EncryptEntryPayload(s.codec, payload, symKey)
	if err != nil {
		return err
	}
	err = s.entries.UpdateEntry(ctx, userID, entryID, kind, title, encrypted, meta)
	if err == nil {
		if err := s.activity.AddActivity(ctx, userID, domain.ActionEntryUpdated, kind); err != nil {
			slog.Warn("add activity failed", "action", domain.ActionEntryUpdated, "err", err)
		}
	}
	return err
}

// Delete помечает запись удалённой (tombstone) и фиксирует событие удаления.
//
// Данные и локальный файл удаляются не сразу  после успешной синхронизации
// и разрешения конфликтов.
//
// Если запись не найдена или удалить её не удалось, возвращается ошибка
// репозитория.
func (s *EntryService) Delete(ctx context.Context, userID, entryID int64, kind string) error {
	err := s.entries.DeleteEntry(ctx, userID, entryID)
	if err == nil {
		if err := s.activity.AddActivity(ctx, userID, domain.ActionEntryDeleted, kind); err != nil {
			slog.Warn("add activity failed", "action", domain.ActionEntryDeleted, "err", err)
		}
	}
	return err
}

// List возвращает активные записи пользователя и логирует их количество.
func (s *EntryService) List(ctx context.Context, userID int64) ([]domain.Entry, error) {
	entries, err := s.entries.ListEntries(ctx, userID)
	slog.Info("listEntries", "userID", userID, "count", len(entries), "err", err)
	return entries, err
}

// ActivityService — прикладной сервис чтения локальной ленты активности.
type ActivityService struct {
	activity ActivityRepo
}

// NewActivityService создаёт ActivityService.
func NewActivityService(activity ActivityRepo) *ActivityService {
	return &ActivityService{activity: activity}
}

// List возвращает ленту действий пользователя.
func (s *ActivityService) List(ctx context.Context, userID int64) ([]domain.Activity, error) {
	return s.activity.ListActivities(ctx, userID)
}
