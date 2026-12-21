package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/transfer"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

const transferPayloadVersion = 1

// TransferService — сервис экспорта и импорта аккаунта между устройствами
type TransferService struct {
	users    UserRepo
	entries  EntryRepo
	requests DeviceRequestReader
	keys     DeviceKeyLoader
	codec    Codec
}

// NewTransferService создаёт сервис экспорта и импорта файла переноса аккаунта.
//
// Принимает репозитории пользователей и записей, чтение файла запроса
// устройства, загрузку ключа устройства и codec для сериализации TransferPayload.
// Сервис не хранит изменяемого состояния, а только собирает зависимости.
func NewTransferService(users UserRepo, entries EntryRepo, requests DeviceRequestReader, keys DeviceKeyLoader, codec Codec) *TransferService {
	return &TransferService{users: users, entries: entries, requests: requests, keys: keys, codec: codec}
}

// Export создаёт зашифрованный файл переноса аккаунта для другого устройства.
//
// Функция проверяет контекст, находит пользователя по логину и наличие
// сохранённых KDFSalt и ProtectedSymKey. Пароль проверяется расшифровкой symKey
// через UnlockSymKey, после чего ключ сразу зачищается. Экспорт запрещён, если
// аккаунт не привязан к серверу, есть несинхронизированные записи или файловая
// запись ещё не загружена на сервер.
// Возвращает fingerprint устройства-получателя. Используется из UI-команды
// при экспорте данных на другое устройство.
func (s *TransferService) Export(ctx context.Context, reqPath, outPath, login, password string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	user, err := s.users.GetUserByLogin(ctx, login)
	if err != nil {
		return "", err
	}
	if user.KDFSalt == "" || user.ProtectedSymKey == "" {
		return "", errors.New("повреждены локальные данные защиты ключа")
	}
	symKey, err := UnlockSymKey(password, user.KDFSalt, user.ProtectedSymKey)
	if err != nil {
		return "", err
	}
	clear(symKey)
	if user.ServerUserID == 0 {
		return "", errors.New("аккаунт не привязан к серверу: сначала войдите при доступном сервере")
	}
	dirty, err := s.entries.ListDirtyEntries(ctx, user.ID)
	if err != nil {
		return "", err
	}
	if len(dirty) > 0 {
		return "", fmt.Errorf("перед экспортом синхронизируйте данные: несинхронизированных записей — %d", len(dirty))
	}
	entries, err := s.entries.ListEntries(ctx, user.ID)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		if e.Kind == domain.KindFile && e.BlobID == "" {
			return "", fmt.Errorf("файл записи %q ещё не загружен на сервер", e.Title)
		}
	}
	req, err := s.requests.ReadDeviceRequest(reqPath)
	if err != nil {
		return "", err
	}

	payload := domain.TransferPayload{
		Version:         transferPayloadVersion,
		Login:           login,
		KDFSalt:         user.KDFSalt,
		ProtectedSymKey: user.ProtectedSymKey,
		ServerUserID:    user.ServerUserID,
	}
	raw, err := s.codec.MarshalTransferPayload(payload)
	if err != nil {
		return "", err
	}

	fileData, err := transfer.Seal(raw, req.PublicKey, req.Fingerprint)
	if err != nil {
		return "", err
	}

	if err := fsutil.WriteFileAtomic(outPath, 0600, func(w io.Writer) error {
		_, err := w.Write(fileData)
		return err
	}); err != nil {
		return "", err
	}
	slog.Info("transfer file created", "path", outPath, "recipient_fingerprint", req.Fingerprint)
	return req.Fingerprint, nil
}

// Import импортирует аккаунт из файла переноса на локальное устройство.
//
// Функция проверяет контекст, загружает ключ устройства, читает файл переноса и
// открывает его через transfer.Open для этого устройства. Затем проверяются
// версия payload (transferPayloadVersion), логин и наличие KDFSalt/ProtectedSymKey.
//
// # Файлы загрузятся после входа на сервер тут их нет
//
// Возвращает логин импортированного пользователя. Используется из UI-команды
// при импорте файла переноса на другое устройство.
func (s *TransferService) Import(ctx context.Context, transferPath, password string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	privRaw, pub, err := s.keys.LoadDevicePrivateKey()
	if err != nil {
		return "", err
	}
	recipientFingerprint := transfer.Fingerprint(pub)

	rawFile, err := os.ReadFile(transferPath)
	if err != nil {
		return "", fmt.Errorf("не удалось прочитать файл переноса %s: %w", transferPath, err)
	}
	plain, err := transfer.Open(rawFile, privRaw, recipientFingerprint)
	if err != nil {
		slog.Warn("transfer import failed", "path", transferPath, "local_fingerprint", recipientFingerprint, "err", err)
		return "", err
	}
	defer clear(plain)
	payload, err := s.codec.UnmarshalTransferPayload(plain)
	if err != nil {
		return "", errors.New("повреждено содержимое файла переноса")
	}
	if payload.Version != transferPayloadVersion {
		return "", fmt.Errorf("неподдерживаемая версия файла переноса: %d", payload.Version)
	}
	if payload.Login == "" {
		return "", errors.New("в файле переноса отсутствует логин")
	}
	if payload.KDFSalt == "" || payload.ProtectedSymKey == "" {
		return "", errors.New("в файле переноса отсутствуют данные защиты ключа")
	}

	users, err := s.users.ListUsers(ctx)
	if err != nil {
		return "", err
	}
	var existingID int64
	for _, u := range users {
		if u.Login != payload.Login {
			continue
		}
		hasData, err := s.entries.HasEntries(ctx, u.ID)
		if err != nil {
			return "", err
		}
		if hasData {
			return "", fmt.Errorf("локальный аккаунт %q уже содержит данные; импорт переноса остановлен", payload.Login)
		}
		existingID = u.ID
		break
	}

	symKey, err := UnlockSymKey(password, payload.KDFSalt, payload.ProtectedSymKey)
	if err != nil {
		return "", err
	}
	if len(symKey) != 32 {
		clear(symKey)
		return "", errors.New("некорректный ключ в файле переноса")
	}
	clear(symKey)

	var userID int64
	if existingID != 0 {
		if err := s.users.UpdateUserCredentials(ctx, existingID, payload.KDFSalt, payload.ProtectedSymKey); err != nil {
			return "", fmt.Errorf("не удалось обновить локального пользователя: %w", err)
		}
		userID = existingID
	} else {
		userID, err = s.users.CreateUser(ctx, payload.Login, payload.KDFSalt, payload.ProtectedSymKey)
		if err != nil {
			return "", fmt.Errorf("не удалось создать локального пользователя: %w", err)
		}
	}
	if payload.ServerUserID != 0 {
		if err := s.users.SetServerUserID(ctx, userID, payload.ServerUserID); err != nil {
			slog.Warn("set server user id failed", "err", err)
		}
	}
	return payload.Login, nil
}
