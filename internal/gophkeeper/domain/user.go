package domain

// User — локальная учётная запись клиента.
type User struct {
	ID              int64
	Login           string
	KDFSalt         string
	ProtectedSymKey string
	Created         string
	ServerUserID    int64
}
