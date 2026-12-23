package domain

import "time"

// User — пользователь сервера с OPAQUE-записью для аутентификации.
type User struct {
	ID           int64
	Login        string
	OpaqueRecord []byte
}

// LoginPending — состояние незавершённого OPAQUE-входа между LoginStart и
// LoginFinish; хранится до ExpiresAt.
type LoginPending struct {
	ExchangeID    string
	Login         string
	ClientIP      string
	UserID        int64
	ClientMAC     []byte
	SessionSecret []byte
	ExpiresAt     time.Time
}

// Change — одно изменение записи, отправленное клиентом в Push.
type Change struct {
	RecordID    string
	BaseVersion int64
	Ciphertext  []byte
	Deleted     bool
	BlobID      string
	OpID        string
}

// PushResult — результат применения изменения: принято ли оно, версия и
// актуальное состояние записи на сервере при конфликте.
type PushResult struct {
	RecordID   string
	Accepted   bool
	Version    int64
	ChangeSeq  int64
	Deleted    bool
	Ciphertext []byte
	BlobID     string
}

// Device — активное устройство пользователя для синхронизации.
type Device struct {
	DeviceID       string
	LastAppliedSeq int64
	LastSeenAt     time.Time
}

// Record — запись синхронизации, которую сервер отдаёт в Pull.
type Record struct {
	RecordID   string
	Version    int64
	ChangeSeq  int64
	Ciphertext []byte
	Deleted    bool
	BlobID     string
}

// PullPage — страница записей синхронизации.
type PullPage struct {
	Records []Record
	NextSeq int64
	HasMore bool
}
