package ui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type devicesLoadedMsg struct {
	currentID string
	devices   []domain.Device
	err       error
}

type deviceRevokedMsg struct {
	deviceID string
	err      error
}

func loadDevicesCmd(ctx context.Context, client Remote, devices Devices, token string, userID int64) tea.Cmd {
	return func() tea.Msg {
		sess := app.SyncSession{UserID: userID, Token: token}
		currentID, list, err := app.NewDeviceService(client, devices).List(ctx, sess)
		return devicesLoadedMsg{currentID: currentID, devices: list, err: err}
	}
}

func revokeDeviceCmd(ctx context.Context, client Remote, devices Devices, token string, userID int64, deviceID string) tea.Cmd {
	return func() tea.Msg {
		sess := app.SyncSession{UserID: userID, Token: token}
		err := app.NewDeviceService(client, devices).Revoke(ctx, sess, deviceID)
		return deviceRevokedMsg{deviceID: deviceID, err: err}
	}
}
