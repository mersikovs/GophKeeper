package grpcclient

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/app"

var (
	_ app.RemoteSync    = (*Client)(nil)
	_ app.ServerAuth    = (*Client)(nil)
	_ app.RemoteDevices = (*Client)(nil)
)
