package domain

import "time"

type User struct {
	ID           int64
	Login        string
	OpaqueRecord []byte
}

type LoginPending struct {
	ExchangeID    string
	Login         string
	ClientIP      string
	UserID        int64
	ClientMAC     []byte
	SessionSecret []byte
	ExpiresAt     time.Time
}

type Change struct {
	RecordID    string
	BaseVersion int64
	Ciphertext  []byte
	Deleted     bool
	BlobID      string
}

type PushResult struct {
	RecordID   string
	Accepted   bool
	Version    int64
	ChangeSeq  int64
	Deleted    bool
	Ciphertext []byte
	BlobID     string
}

type Record struct {
	RecordID   string
	Version    int64
	ChangeSeq  int64
	Ciphertext []byte
	Deleted    bool
	BlobID     string
}
