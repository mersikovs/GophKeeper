package domain

type EntryPayload struct {
	Text        *TextPayload
	Credentials *CredentialsPayload
	Card        *CardPayload
	File        *FilePayload
}

type TextPayload struct {
	Value string
}

type CredentialsPayload struct {
	Login    string
	Password string
}

type CardPayload struct {
	Number string
	Expiry string
	Cvv    string
	Holder string
}

type FilePayload struct {
	StoredPath string
	OrigName   string
	Size       int64
	MimeType   string
}
