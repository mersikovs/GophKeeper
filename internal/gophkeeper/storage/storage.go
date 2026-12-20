package storage

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type User = domain.User
type Entry = domain.Entry
type Activity = domain.Activity
type SyncAck = domain.SyncAck
type PulledChange = domain.PulledChange
type SyncState = domain.SyncState
type LocalSyncStats = domain.LocalSyncStats

const (
	KindText        = domain.KindText
	KindCredentials = domain.KindCredentials
	KindCard        = domain.KindCard
	KindFile        = domain.KindFile
)

const (
	ActionRegister     = domain.ActionRegister
	ActionLogin        = domain.ActionLogin
	ActionLogout       = domain.ActionLogout
	ActionEntryCreated = domain.ActionEntryCreated
	ActionEntryUpdated = domain.ActionEntryUpdated
	ActionEntryDeleted = domain.ActionEntryDeleted
)

var (
	ErrUserNotFound    = domain.ErrUserNotFound
	ErrInvalidPassword = domain.ErrInvalidPassword
	ErrEntryNotFound   = domain.ErrEntryNotFound
)

type UserStore interface {
	CreateUser(ctx context.Context, login, kdfSalt, protectedSymKey string) (int64, error)
	GetUserByLogin(ctx context.Context, login string) (*User, error)
	ListUsers(ctx context.Context) ([]User, error)
	UpdateUserCredentials(ctx context.Context, userID int64, kdfSalt, protectedSymKey string) error
	SetServerUserID(ctx context.Context, userID, serverUserID int64) error
}

type EntryStore interface {
	CreateEntry(ctx context.Context, userID int64, kind, title string, payload []byte, meta map[string]string) (int64, error)
	ListEntries(ctx context.Context, userID int64) ([]Entry, error)
	HasEntries(ctx context.Context, userID int64) (bool, error)
	UpdateEntry(ctx context.Context, userID, entryID int64, kind, title string, payload []byte, meta map[string]string) error
	DeleteEntry(ctx context.Context, userID, entryID int64) error
}

type ActivityStore interface {
	AddActivity(ctx context.Context, userID int64, action, entryKind string) error
	ListActivities(ctx context.Context, userID int64) ([]Activity, error)
}

type SyncStore interface {
	ListDirtyEntries(ctx context.Context, userID int64) ([]Entry, error)
	MarkSynced(ctx context.Context, userID int64, acks []SyncAck) error
	ApplyPulledChange(ctx context.Context, userID int64, change PulledChange) error
	GetSyncState(ctx context.Context, userID int64) (SyncState, error)
	GetLocalSyncStats(ctx context.Context, userID int64) (LocalSyncStats, error)
	SetLastPulledSeq(ctx context.Context, userID, seq int64) error
	SetEntryBlobID(ctx context.Context, userID, entryID int64, blobID string) error
}

type Storage interface {
	UserStore
	EntryStore
	ActivityStore
	SyncStore
}
