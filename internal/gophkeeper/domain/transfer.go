package domain

// TransferPayload — данные аккаунта, которые переносятся между устройствами в
// запечатанном файле
type TransferPayload struct {
	Version         int32
	Login           string
	KDFSalt         string
	ProtectedSymKey string
	ServerUserID    int64
}
