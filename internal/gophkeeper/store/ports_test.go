package store

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/app"

var (
	_ app.UserRepo  = (*Store)(nil)
	_ app.EntryRepo = (*Store)(nil)
	_ app.SyncRepo  = (*Store)(nil)
)
