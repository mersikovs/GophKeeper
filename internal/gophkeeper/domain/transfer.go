package domain

type TransferPayload struct {
	Version         int32
	Login           string
	KDFSalt         string
	ProtectedSymKey string
	ServerUserID    int64
}
