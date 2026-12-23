package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

const (
	maxPushChanges     = 100
	maxCiphertextSize  = 8 << 20
	maxPushBatchBytes  = 16 << 20
	pullPageByteBudget = 16 << 20
)

// Sync — прикладной сервис синхронизации
type Sync struct {
	store     SyncStore
	blobMeta  BlobMetaStore
	blobs     BlobDeleter
	now       func() time.Time
	gcTimeout time.Duration

	gcMu   sync.Mutex
	gcRuns map[int64]*gcRunState
}

// NewSync создаёт сервис синхронизации с хранилищем изменений и метаданных blob
// и удалением blob.
func NewSync(st SyncStore, meta BlobMetaStore, blobs BlobDeleter) *Sync {
	return &Sync{store: st, blobMeta: meta, blobs: blobs, now: time.Now, gcTimeout: defaultGCTimeout}
}

func (s *Sync) ensureDevice(ctx context.Context, userID int64, deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return invalidArgument("не указан идентификатор устройства (device_id)")
	}
	if err := s.store.EnsureDevice(ctx, userID, deviceID, s.now()); err != nil {
		if errors.Is(err, domain.ErrDeviceRevoked) {
			return permissionDenied("устройство отозвано")
		}
		return internal("не удалось зарегистрировать устройство", err)
	}
	return nil
}

// Push принимает пакет изменений от устройства и сохраняет их через хранилище.
//
// Сначала проверяется и при необходимости регистрируется устройство через
// ensureDevice. Затем проверяются лимит записей (maxPushChanges), непустой
// RecordID, размер шифротекста, общий размер пакета и наличие шифротекста для
// неудалённых записей; BlobID обрезается по краям. Конфликты версий разрешает
// хранилище в PushChanges через DecidePush под блокировкой строки.
//
// Ошибки валидации возвращаются как InvalidArgument, отозванное устройство — как
// PermissionDenied, сбои хранилища — как Internal.
func (s *Sync) Push(ctx context.Context, userID int64, deviceID string, changes []domain.Change) ([]domain.PushResult, error) {
	if err := s.ensureDevice(ctx, userID, deviceID); err != nil {
		return nil, err
	}
	if len(changes) > maxPushChanges {
		return nil, invalidArgument(fmt.Sprintf("слишком много изменений в одном запросе: максимум %d", maxPushChanges))
	}
	normalized := make([]domain.Change, 0, len(changes))
	totalBytes := 0
	for _, ch := range changes {
		if ch.RecordID == "" {
			return nil, invalidArgument("не указан идентификатор записи (record_id)")
		}

		ciphertext := ch.Ciphertext
		if ch.Deleted {
			ciphertext = []byte{}
		}

		if len(ciphertext) > maxCiphertextSize {
			return nil, invalidArgument(fmt.Sprintf("шифротекст слишком большой: максимум %d байт", maxCiphertextSize))
		}
		totalBytes += len(ciphertext)
		if totalBytes > maxPushBatchBytes {
			return nil, invalidArgument(fmt.Sprintf("тело запроса слишком большое: максимум %d байт", maxPushBatchBytes))
		}
		if len(ciphertext) == 0 && !ch.Deleted {
			return nil, invalidArgument("для неудалённой записи требуется шифротекст")
		}
		normalized = append(normalized, domain.Change{
			RecordID:    ch.RecordID,
			BaseVersion: ch.BaseVersion,
			Ciphertext:  ciphertext,
			Deleted:     ch.Deleted,
			BlobID:      strings.TrimSpace(ch.BlobID),
			OpID:        strings.TrimSpace(ch.OpID),
		})
	}
	results, err := s.store.PushChanges(ctx, userID, normalized)
	if err != nil {
		if errors.Is(err, domain.ErrBlobNotFound) {
			return nil, notFound("файл не найден", err)
		}
		return nil, internal("не удалось отправить изменения", err)
	}
	return results, nil
}

// Pull проверяет/регистрирует устройство и возвращает порцию записей после
// sinceSeq с учётом limit. Ошибка хранилища возвращается как Internal.
func (s *Sync) Pull(ctx context.Context, userID int64, deviceID string, sinceSeq int64, limit int) (domain.PullPage, error) {
	if err := s.ensureDevice(ctx, userID, deviceID); err != nil {
		return domain.PullPage{}, err
	}
	page, err := s.store.PullChanges(ctx, userID, sinceSeq, limit, pullPageByteBudget)
	if err != nil {
		return domain.PullPage{}, internal("не удалось получить изменения", err)
	}
	return page, nil
}

// Ack подтверждает, что устройство применило изменения, и запускает фоновую очистку.
//
// Проверяет и при необходимости регистрирует deviceID через ensureDevice, затем
// обновляет позицию устройства в хранилище. Для отозванного устройства
// возвращается PermissionDenied, для прочих ошибок хранилища — Internal. После
// успешного Ack асинхронно запускается startGC, который удаляет устаревшие blob
// и tombstone; ошибка GC не влияет на ответ основному вызову.
func (s *Sync) Ack(ctx context.Context, userID int64, deviceID string, appliedSeq int64) error {
	deviceID = strings.TrimSpace(deviceID)
	if err := s.ensureDevice(ctx, userID, deviceID); err != nil {
		return err
	}
	if err := s.store.AckDevice(ctx, userID, deviceID, appliedSeq); err != nil {
		if errors.Is(err, domain.ErrDeviceRevoked) {
			return permissionDenied("устройство отозвано")
		}
		return internal("не удалось подтвердить изменения устройства", err)
	}
	s.startGC(ctx, userID)
	return nil
}

// RevokeDevice отзывает устройство пользователя и запускает очистку.
//
// Обрезает deviceID и проверяет его непустоту. В отличие от Ack функция не
// вызывает ensureDevice, поэтому отозвать можно только уже существующее
// устройство: при ErrDeviceNotFound возвращается NotFound, при прочих ошибках
// хранилища — Internal. После успешного отзыва асинхронно запускается startGC,
// чтобы освободить устаревшие blob и tombstone.
func (s *Sync) RevokeDevice(ctx context.Context, userID int64, deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return invalidArgument("device_id is required")
	}
	if err := s.store.RevokeDevice(ctx, userID, deviceID, s.now()); err != nil {
		if errors.Is(err, domain.ErrDeviceNotFound) {
			return notFound("device not found", err)
		}
		return internal("failed to revoke device", err)
	}
	s.startGC(ctx, userID)
	return nil
}

// ListDevices возвращает активные устройства пользователя.
func (s *Sync) ListDevices(ctx context.Context, userID int64) ([]domain.Device, error) {
	devices, err := s.store.ListDevices(ctx, userID)
	if err != nil {
		return nil, internal("failed to list devices", err)
	}
	return devices, nil
}

// State возвращает статистику синхронизации устройства.
func (s *Sync) State(ctx context.Context, userID int64, deviceID string, sinceSeq int64) (active, total, latestSeq, changesSince int64, err error) {
	if err := s.ensureDevice(ctx, userID, deviceID); err != nil {
		return 0, 0, 0, 0, err
	}
	active, total, latestSeq, changesSince, err = s.store.GetSyncState(ctx, userID, sinceSeq)
	if err != nil {
		return 0, 0, 0, 0, internal("failed to load sync state", err)
	}
	return active, total, latestSeq, changesSince, nil
}
