package app

import (
	"context"
	"errors"
	"strings"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

// RemoteDevices — порт удалённого управления устройствами пользователя.
type RemoteDevices interface {
	ListDevices(ctx context.Context, token string) ([]domain.Device, error)
	RevokeDevice(ctx context.Context, token, deviceID string) error
}

// DeviceService — прикладной сервис управления устройствами пользователя.
type DeviceService struct {
	remote  RemoteDevices
	devices DeviceIDProvider
}

// NewDeviceService создаёт сервис управления устройствами.
func NewDeviceService(remote RemoteDevices, devices DeviceIDProvider) *DeviceService {
	return &DeviceService{remote: remote, devices: devices}
}

// List возвращает идентификатор текущего устройства и активные устройства
// пользователя на сервере.
func (s *DeviceService) List(ctx context.Context, sess SyncSession) (currentID string, devices []domain.Device, err error) {
	currentID, err = s.devices.EnsureDeviceID(sess.UserID)
	if err != nil {
		return "", nil, err
	}
	if sess.Token == "" {
		return currentID, nil, errors.New("no server token: sign in while the server is available")
	}
	devices, err = s.remote.ListDevices(ctx, sess.Token)
	if err != nil {
		return currentID, nil, err
	}
	return currentID, devices, nil
}

// Revoke отзывает устройство пользователя на сервере.
func (s *DeviceService) Revoke(ctx context.Context, sess SyncSession, deviceID string) error {
	if sess.Token == "" {
		return errors.New("no server token: sign in while the server is available")
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return errors.New("device id is required")
	}
	return s.remote.RevokeDevice(ctx, sess.Token, deviceID)
}
