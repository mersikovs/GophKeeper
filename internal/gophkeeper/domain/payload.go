package domain

// EntryPayload — расшифрованное содержимое записи; заполнено ровно одно из
// полей в зависимости от вида записи.
type EntryPayload struct {
	Text        *TextPayload
	Credentials *CredentialsPayload
	Card        *CardPayload
	File        *FilePayload
}

// TextPayload — содержимое текстовой заметки.
type TextPayload struct {
	Value string
}

// CredentialsPayload — логин и пароль учётной записи.
type CredentialsPayload struct {
	Login    string
	Password string
}

// CardPayload — данные банковской карты.
type CardPayload struct {
	Number string
	Expiry string
	Cvv    string
	Holder string
}

// FilePayload — метаданные файла: локальный путь, исходное имя, размер и MIME-тип.
type FilePayload struct {
	StoredPath string
	OrigName   string
	Size       int64
	MimeType   string
}
