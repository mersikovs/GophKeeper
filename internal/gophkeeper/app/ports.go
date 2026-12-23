package app

import (
	"context"
	"errors"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

// ErrServerUnavailable означает, что сервер недоступен или не ответил вовремя
var ErrServerUnavailable = errors.New("server unavailable")

// ErrServerAuthFailed означает, что сервер отклонил логин или пароль.
var ErrServerAuthFailed = errors.New("server authentication failed")

// UserRepo — порт локального хранилища пользователей.
type UserRepo interface {
	ListUsers(ctx context.Context) ([]domain.User, error)
	CreateUser(ctx context.Context, login, kdfSalt, protectedSymKey string) (int64, error)
	UpdateUserCredentials(ctx context.Context, userID int64, kdfSalt, protectedSymKey string) error
	GetUserByLogin(ctx context.Context, login string) (*domain.User, error)
	SetServerUserID(ctx context.Context, userID, serverUserID int64) error
}

// ServerAuth — порт удалённой аутентификации на сервере.
type ServerAuth interface {
	Register(ctx context.Context, login, password string) (token string, userID int64, err error)
	Login(ctx context.Context, login, password string) (token string, userID int64, err error)
	Logout(ctx context.Context, token string) error
	LogoutAll(ctx context.Context, token string) error
}

// EntryRepo — порт локального хранилища записей и их состояния синхронизации.
type EntryRepo interface {
	CreateEntry(ctx context.Context, userID int64, kind, title string, payload []byte, meta map[string]string) (int64, error)
	UpdateEntry(ctx context.Context, userID, entryID int64, kind, title string, payload []byte, meta map[string]string) error
	DeleteEntry(ctx context.Context, userID, entryID int64) error
	ListEntries(ctx context.Context, userID int64) ([]domain.Entry, error)
	ListDirtyEntries(ctx context.Context, userID int64) ([]domain.Entry, error)
	HasEntries(ctx context.Context, userID int64) (bool, error)
}

// ActivityRepo — порт локальной ленты действий пользователя.(журнала)
type ActivityRepo interface {
	AddActivity(ctx context.Context, userID int64, action, entryKind string) error
	ListActivities(ctx context.Context, userID int64) ([]domain.Activity, error)
}

// DeviceRequest — данные из файла запроса устройства
type DeviceRequest struct {
	PublicKey   []byte
	Fingerprint string
}

// DeviceRequestReader читает файл запроса устройства.
type DeviceRequestReader interface {
	ReadDeviceRequest(path string) (*DeviceRequest, error)
}

// DeviceRequestWriter создаёт файл запроса устройства для этого устройства.
type DeviceRequestWriter interface {
	WriteDeviceRequest(path string) (string, error)
}

// DeviceKeyLoader загружает приватный ключ устройства и соответствующий публичный
// ключ для переноса данных.
type DeviceKeyLoader interface {
	LoadDevicePrivateKey() (privRaw, pub []byte, err error)
}

// DeviceIDProvider возвращает или создаёт постоянный идентификатор устройства
// для пользователя.
type DeviceIDProvider interface {
	EnsureDeviceID(userID int64) (string, error)
}

// Codec — порт сериализации доменных структур клиента.
type Codec interface {
	MarshalEntryPayload(domain.EntryPayload) ([]byte, error)
	UnmarshalEntryPayload([]byte) (domain.EntryPayload, error)
	MarshalSyncEnvelope(domain.SyncEnvelope) ([]byte, error)
	UnmarshalSyncEnvelope([]byte) (domain.SyncEnvelope, error)
	MarshalTransferPayload(domain.TransferPayload) ([]byte, error)
	UnmarshalTransferPayload([]byte) (domain.TransferPayload, error)
}
