package ui

import (
	"context"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/transfer"
)

func createTransferFile(ctx context.Context, reqPath, outPath string, st Store, devices Devices, codec app.Codec, login, password string) (string, error) {
	return app.NewTransferService(st, st, devices, devices, codec).Export(ctx, reqPath, outPath, login, password)
}

func importTransferFile(ctx context.Context, transferPath, password string, st Store, devices Devices, codec app.Codec) (string, error) {
	return app.NewTransferService(st, st, devices, devices, codec).Import(ctx, transferPath, password)
}

func deviceFingerprint(devices Devices) (string, error) {
	_, pub, err := devices.LoadDevicePrivateKey()
	if err != nil {
		return "", err
	}
	return transfer.Fingerprint(pub), nil
}
