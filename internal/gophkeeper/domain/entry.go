package domain

// Entry — локальная запись пользователя.
//
// Payload хранится в зашифрованном виде (protobuf EntryPayload), Metadata —
// произвольные пары ключ-значение. SyncID связывает запись с серверной,
// ServerVersion и ChangeSeq отслеживают синхронизацию, Dirty означает наличие
// локальных изменений, Deleted — tombstone.
type Entry struct {
	ID            int64
	UserID        int64
	Kind          string
	Title         string
	Payload       []byte
	Metadata      map[string]string
	Created       string
	Updated       string
	SyncID        string
	ServerVersion int64
	ChangeSeq     int64
	Revision      int64
	OpID          string
	Dirty         bool
	Deleted       bool
	BlobID        string
}

// KindText, KindCredentials, KindCard и KindFile — допустимые виды записей.
const (
	KindText        = "text"
	KindCredentials = "credentials"
	KindCard        = "card"
	KindFile        = "file"
)
