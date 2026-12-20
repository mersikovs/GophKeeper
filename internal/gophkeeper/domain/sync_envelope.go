package domain

type SyncEnvelope struct {
	Version  int32
	Kind     string
	Title    string
	Metadata map[string]string
	Payload  []byte
}
