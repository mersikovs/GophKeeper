package domain

type SyncAck struct {
	SyncID        string
	ServerVersion int64
	ChangeSeq     int64
}

type PulledChange struct {
	SyncID        string
	Kind          string
	Title         string
	Payload       []byte
	Metadata      map[string]string
	ServerVersion int64
	ChangeSeq     int64
	Deleted       bool
	BlobID        string
}

type SyncState struct {
	UserID        int64
	LastPulledSeq int64
	LastSyncAt    string
}

type LocalSyncStats struct {
	Active int64
	Clean  int64
	Dirty  int64
}

type RecordChange struct {
	RecordID    string
	BaseVersion int64
	Ciphertext  []byte
	Deleted     bool
	BlobID      string
}

type RecordResult struct {
	RecordID   string
	Accepted   bool
	Version    int64
	ChangeSeq  int64
	Deleted    bool
	Ciphertext []byte
	BlobID     string
}

type PushResult struct {
	Results []RecordResult
}

type SyncRecord struct {
	RecordID   string
	Version    int64
	ChangeSeq  int64
	Ciphertext []byte
	Deleted    bool
	BlobID     string
}

type PullPage struct {
	Records []SyncRecord
	NextSeq int64
}

type SyncStateResponse struct {
	ServerActiveRecords int64
	ServerTotalRecords  int64
	LatestChangeSeq     int64
	ChangesSince        int64
}
