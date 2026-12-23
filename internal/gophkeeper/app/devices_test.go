package app

import (
	"context"
	"errors"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type fakeRemoteDevices struct {
	devices     []domain.Device
	listErr     error
	listToken   string
	revokeErr   error
	revokeToken string
	revokeID    string
	revokeCalls int
}

func (f *fakeRemoteDevices) ListDevices(_ context.Context, token string) ([]domain.Device, error) {
	f.listToken = token
	return f.devices, f.listErr
}

func (f *fakeRemoteDevices) RevokeDevice(_ context.Context, token, deviceID string) error {
	f.revokeCalls++
	f.revokeToken = token
	f.revokeID = deviceID
	return f.revokeErr
}

func TestDeviceServiceList(t *testing.T) {
	ctx := context.Background()
	remote := &fakeRemoteDevices{devices: []domain.Device{{DeviceID: "device-1", LastAppliedSeq: 3}}}
	ids := &fakeDeviceIDProvider{id: "current-device"}
	svc := NewDeviceService(remote, ids)
	sess := SyncSession{UserID: 7, Token: "token"}

	currentID, devices, err := svc.List(ctx, sess)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if currentID != "current-device" {
		t.Fatalf("currentID = %q, want current-device", currentID)
	}
	if remote.listToken != "token" {
		t.Fatalf("list token = %q, want token", remote.listToken)
	}
	if len(devices) != 1 || devices[0].DeviceID != "device-1" {
		t.Fatalf("devices = %+v", devices)
	}

	t.Run("empty token returns current id", func(t *testing.T) {
		remote := &fakeRemoteDevices{}
		svc := NewDeviceService(remote, &fakeDeviceIDProvider{id: "current-device"})
		currentID, devices, err := svc.List(ctx, SyncSession{UserID: 7})
		if err == nil || currentID != "current-device" || devices != nil {
			t.Fatalf("List(empty token) = (%q, %+v, %v)", currentID, devices, err)
		}
		if remote.listToken != "" {
			t.Fatalf("remote ListDevices should not be called")
		}
	})

	t.Run("device id error", func(t *testing.T) {
		svc := NewDeviceService(remote, &fakeDeviceIDProvider{err: errors.New("id failed")})
		if _, _, err := svc.List(ctx, sess); err == nil {
			t.Fatal("List() error = nil, want device id error")
		}
	})

	t.Run("remote error still returns current id", func(t *testing.T) {
		remote := &fakeRemoteDevices{listErr: errors.New("list failed")}
		svc := NewDeviceService(remote, &fakeDeviceIDProvider{id: "current-device"})
		currentID, devices, err := svc.List(ctx, sess)
		if err == nil || currentID != "current-device" || devices != nil {
			t.Fatalf("List(remote error) = (%q, %+v, %v)", currentID, devices, err)
		}
	})
}

func TestDeviceServiceRevoke(t *testing.T) {
	ctx := context.Background()
	remote := &fakeRemoteDevices{}
	svc := NewDeviceService(remote, &fakeDeviceIDProvider{id: "current-device"})
	sess := SyncSession{UserID: 7, Token: "token"}

	if err := svc.Revoke(ctx, sess, " device-2 "); err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}
	if remote.revokeCalls != 1 || remote.revokeToken != "token" || remote.revokeID != "device-2" {
		t.Fatalf("revoke call = calls %d token %q id %q", remote.revokeCalls, remote.revokeToken, remote.revokeID)
	}

	if err := svc.Revoke(ctx, sess, " "); err == nil {
		t.Fatal("Revoke(empty id) error = nil, want error")
	}
	if remote.revokeCalls != 1 {
		t.Fatal("remote RevokeDevice should not be called for empty id")
	}

	if err := svc.Revoke(ctx, SyncSession{UserID: 7}, "device-2"); err == nil {
		t.Fatal("Revoke(empty token) error = nil, want error")
	}
	if remote.revokeCalls != 1 {
		t.Fatal("remote RevokeDevice should not be called without token")
	}

	remote.revokeErr = errors.New("revoke failed")
	if err := svc.Revoke(ctx, sess, "device-2"); err == nil {
		t.Fatal("Revoke(remote error) error = nil, want error")
	}
}
