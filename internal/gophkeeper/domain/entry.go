package domain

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
	Dirty         bool
	Deleted       bool
	BlobID        string
}

const (
	KindText        = "text"
	KindCredentials = "credentials"
	KindCard        = "card"
	KindFile        = "file"
)
