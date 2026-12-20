package domain

type Activity struct {
	ID        int64
	UserID    int64
	Action    string
	EntryKind string
	Created   string
}

const (
	ActionRegister     = "register"
	ActionLogin        = "login"
	ActionLogout       = "logout"
	ActionEntryCreated = "entry_created"
	ActionEntryUpdated = "entry_updated"
	ActionEntryDeleted = "entry_deleted"
)
