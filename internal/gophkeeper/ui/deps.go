package ui

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
)

type Store interface {
	app.UserRepo
	app.EntryRepo
	app.ActivityRepo
	app.SyncRepo
}

type Remote interface {
	app.ServerAuth
	app.RemoteSync
	Ping(ctx context.Context) error
}

type Devices interface {
	app.DeviceIDProvider
	app.DeviceRequestReader
	app.DeviceKeyLoader
	app.DeviceRequestWriter
}
