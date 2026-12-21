package domain

// Activity — запись локальной ленты действий пользователя.
type Activity struct {
	ID        int64
	UserID    int64
	Action    string
	EntryKind string
	Created   string
}

// ActionRegister, ActionLogin, ActionLogout и ActionEntry* — коды действий,
// которые сохраняются в ленте активности.
const (
	ActionRegister     = "register"
	ActionLogin        = "login"
	ActionLogout       = "logout"
	ActionEntryCreated = "entry_created"
	ActionEntryUpdated = "entry_updated"
	ActionEntryDeleted = "entry_deleted"
)
