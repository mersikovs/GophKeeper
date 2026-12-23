package ui

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
)

// Store — объединённый интерфейс локального хранилища для UI
type Store interface {
	app.UserRepo
	app.EntryRepo
	app.ActivityRepo
	app.SyncRepo
}

// Remote — интерфейс удалённого сервера для UI
type Remote interface {
	app.ServerAuth
	app.RemoteSync
	app.RemoteDevices
	Ping(ctx context.Context) error
}

// Devices — интерфейс файловых адаптеров устройств
type Devices interface {
	app.DeviceIDProvider
	app.DeviceRequestReader
	app.DeviceKeyLoader
	app.DeviceRequestWriter
}
