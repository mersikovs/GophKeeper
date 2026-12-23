package domain

// SyncAck — подтверждение серверу, что запись синхронизирована
type SyncAck struct {
	SyncID        string
	ServerVersion int64
	ChangeSeq     int64
	LocalRevision int64
}

// PulledChange — изменение записи, полученное с сервера и готовое к применению
// локально.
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

// SyncState — локальный курсор синхронизации
type SyncState struct {
	UserID        int64
	LastPulledSeq int64
	LastSyncAt    string
}

// LocalSyncStats — локальная статистик записей
type LocalSyncStats struct {
	Active int64
	Clean  int64
	Dirty  int64
}

// RecordChange — изменение записи, отправляемое клиентом на сервер в Push
type RecordChange struct {
	RecordID    string
	BaseVersion int64
	Ciphertext  []byte
	Deleted     bool
	BlobID      string
	OpID        string
}

// RecordResult — результат применения одного изменения сервером
type RecordResult struct {
	RecordID   string
	Accepted   bool
	Version    int64
	ChangeSeq  int64
	Deleted    bool
	Ciphertext []byte
	BlobID     string
}

// PushResult — ответ сервера на Push со списком результатов по изменениям.
type PushResult struct {
	Results []RecordResult
}

// SyncRecord — запись синхронизации, которую сервер отдаёт в Pull.
type SyncRecord struct {
	RecordID   string
	Version    int64
	ChangeSeq  int64
	Ciphertext []byte
	Deleted    bool
	BlobID     string
}

// PullPage — страница записей синхронизации и курсор для следующего запроса.
type PullPage struct {
	Records []SyncRecord
	NextSeq int64
	HasMore bool
}

// SyncStateResponse — статистика синхронизации, которую сервер возвращает по
// запросу State.
type SyncStateResponse struct {
	ServerActiveRecords int64
	ServerTotalRecords  int64
	LatestChangeSeq     int64
	ChangesSince        int64
}

// Device — активное устройство пользователя на сервере.
type Device struct {
	DeviceID       string
	LastAppliedSeq int64
	LastSeenAtUnix int64
}
