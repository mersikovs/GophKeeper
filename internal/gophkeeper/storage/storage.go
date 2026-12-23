// Package storage описывает порты локального хранилища клиента и реэкспортирует
// доменные типы, константы и ошибки для удобства реализаций и прикладного слоя.
package storage

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

// User — алиас domain.User.
type User = domain.User

// Entry — алиас domain.Entry.
type Entry = domain.Entry

// Activity — алиас domain.Activity.
type Activity = domain.Activity

// SyncAck — алиас domain.SyncAck.
type SyncAck = domain.SyncAck

// PulledChange — алиас domain.PulledChange.
type PulledChange = domain.PulledChange

// SyncState — алиас domain.SyncState.
type SyncState = domain.SyncState

// LocalSyncStats — алиас domain.LocalSyncStats.
type LocalSyncStats = domain.LocalSyncStats

// KindText, KindCredentials, KindCard, KindFile — алиасы видов записей из domain.
const (
	KindText        = domain.KindText
	KindCredentials = domain.KindCredentials
	KindCard        = domain.KindCard
	KindFile        = domain.KindFile
)

// ActionRegister, ActionLogin, ActionLogout и ActionEntry* — алиасы действий
// ленты активности из domain.
const (
	ActionRegister     = domain.ActionRegister
	ActionLogin        = domain.ActionLogin
	ActionLogout       = domain.ActionLogout
	ActionEntryCreated = domain.ActionEntryCreated
	ActionEntryUpdated = domain.ActionEntryUpdated
	ActionEntryDeleted = domain.ActionEntryDeleted
)

// ErrUserNotFound, ErrInvalidPassword и ErrEntryNotFound — алиасы доменных ошибок.
var (
	ErrUserNotFound      = domain.ErrUserNotFound
	ErrInvalidPassword   = domain.ErrInvalidPassword
	ErrEntryNotFound     = domain.ErrEntryNotFound
	ErrLocalEntryChanged = domain.ErrLocalEntryChanged
)

// UserStore — операции локального хранилища пользователей.
type UserStore interface {
	CreateUser(ctx context.Context, login, kdfSalt, protectedSymKey string) (int64, error)
	GetUserByLogin(ctx context.Context, login string) (*User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateUserCredentials(ctx context.Context, userID int64, kdfSalt, protectedSymKey string) error
	SetServerUserID(ctx context.Context, userID, serverUserID int64) error
}

// EntryStore — операции локального хранилища записей.
type EntryStore interface {
	CreateEntry(ctx context.Context, userID int64, kind, title string, payload []byte, meta map[string]string) (int64, error)
	ListEntries(ctx context.Context, userID int64) ([]Entry, error)
	HasEntries(ctx context.Context, userID int64) (bool, error)
	UpdateEntry(ctx context.Context, userID, entryID int64, kind, title string, payload []byte, meta map[string]string) error
	DeleteEntry(ctx context.Context, userID, entryID int64) error
}

// ActivityStore — операции локальной ленты активности журнала.
type ActivityStore interface {
	AddActivity(ctx context.Context, userID int64, action, entryKind string) error
	ListActivities(ctx context.Context, userID int64) ([]Activity, error)
}

// SyncStore — операции, нужные синхронизации
type SyncStore interface {
	ListDirtyEntries(ctx context.Context, userID int64) ([]Entry, error)
	GetEntryBySyncID(ctx context.Context, userID int64, syncID string) (Entry, error)
	MarkSynced(ctx context.Context, userID int64, acks []SyncAck) error
	ApplyPulledChange(ctx context.Context, userID int64, change PulledChange) error
	AcceptPulledChange(ctx context.Context, userID int64, change PulledChange, expectedRevision int64) error
	GetSyncState(ctx context.Context, userID int64) (SyncState, error)
	GetLocalSyncStats(ctx context.Context, userID int64) (LocalSyncStats, error)
	SetLastPulledSeq(ctx context.Context, userID, seq int64) error
	SetEntryBlobID(ctx context.Context, userID, entryID int64, blobID string, expectedRevision int64) (bool, error)
}

// Storage объединяет все порты локального хранилища клиента.
type Storage interface {
	UserStore
	EntryStore
	ActivityStore
	SyncStore
}
