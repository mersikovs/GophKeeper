package domain

// SyncEnvelope — содержимое записи, которое передаётся между устройствами в
// зашифрованном виде при синхронизации.
type SyncEnvelope struct {
	Version  int32
	Kind     string
	Title    string
	Metadata map[string]string
	Payload  []byte
}
