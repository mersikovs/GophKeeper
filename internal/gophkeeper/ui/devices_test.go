package ui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/app"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

type devicesTestRemote struct {
	Remote
	devices     []domain.Device
	listToken   string
	listErr     error
	revokeToken string
	revokeID    string
	revokeCalls int
	revokeErr   error
}

func (r *devicesTestRemote) ListDevices(_ context.Context, token string) ([]domain.Device, error) {
	r.listToken = token
	return r.devices, r.listErr
}

func (r *devicesTestRemote) RevokeDevice(_ context.Context, token, deviceID string) error {
	r.revokeCalls++
	r.revokeToken = token
	r.revokeID = deviceID
	return r.revokeErr
}

type devicesTestFS struct {
	Devices
	id  string
	err error
}

func (f *devicesTestFS) EnsureDeviceID(int64) (string, error) {
	return f.id, f.err
}

func deviceKey(s string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Code: rune(s[0]), Text: s})
}

func TestWelcomeDevicesKeyWithoutToken(t *testing.T) {
	m := model{
		loggedIn: true,
		screen:   screenWelcome,
		session:  app.Session{User: &domain.User{ID: 1, Login: "alice"}},
	}

	next, cmd, handled := m.handleWelcomeKey(deviceKey("d"))
	if !handled {
		t.Fatal("d key should be handled on welcome screen")
	}
	if next.screen != screenWelcome {
		t.Fatalf("screen = %v, want screenWelcome", next.screen)
	}
	if cmd != nil {
		t.Fatal("command should not be returned without server token")
	}
	if !strings.Contains(next.noticeText, "нет серверного токена") {
		t.Fatalf("notice = %q", next.noticeText)
	}
}

func TestWelcomeDevicesKeyOpensDevices(t *testing.T) {
	remote := &devicesTestRemote{devices: []domain.Device{{DeviceID: "other", LastAppliedSeq: 2}}}
	fs := &devicesTestFS{id: "current"}
	m := model{
		loggedIn: true,
		screen:   screenWelcome,
		client:   remote,
		devices:  fs,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			ServerToken: "token",
		},
	}

	next, cmd, handled := m.handleWelcomeKey(deviceKey("d"))
	if !handled {
		t.Fatal("d key should be handled on welcome screen")
	}
	if next.screen != screenDevices {
		t.Fatalf("screen = %v, want screenDevices", next.screen)
	}
	if next.devicesLoaded || cmd == nil {
		t.Fatal("devices screen should start loading via command")
	}

	msg, ok := cmd().(devicesLoadedMsg)
	if !ok {
		t.Fatalf("cmd msg = %T, want devicesLoadedMsg", msg)
	}
	if msg.err != nil || msg.currentID != "current" || len(msg.devices) != 1 || msg.devices[0].DeviceID != "other" {
		t.Fatalf("devicesLoadedMsg = %+v", msg)
	}
	if remote.listToken != "token" {
		t.Fatalf("list token = %q, want token", remote.listToken)
	}
}

func TestDevicesKeyFlow(t *testing.T) {
	remote := &devicesTestRemote{}
	fs := &devicesTestFS{id: "current"}
	m := model{
		loggedIn: true,
		screen:   screenDevices,
		client:   remote,
		devices:  fs,
		session: app.Session{
			User:        &domain.User{ID: 7, Login: "alice"},
			ServerToken: "token",
		},
		devicesLoaded:   true,
		deviceCurrentID: "current",
		deviceList: []domain.Device{
			{DeviceID: "current"},
			{DeviceID: "other"},
		},
	}

	next, cmd, _ := m.handleDevicesKey(deviceKey("r"))
	if cmd != nil || next.deviceConfirming {
		t.Fatal("current device must not be revocable")
	}
	if !strings.Contains(next.noticeText, "Нельзя отозвать текущее устройство") {
		t.Fatalf("notice = %q", next.noticeText)
	}

	next, cmd, _ = next.handleDevicesKey(deviceKey("j"))
	if cmd != nil || next.deviceCursor != 1 {
		t.Fatalf("cursor after down = %d", next.deviceCursor)
	}

	next, cmd, _ = next.handleDevicesKey(deviceKey("r"))
	if cmd != nil || !next.deviceConfirming || next.revokeDeviceID != "other" {
		t.Fatalf("revoke confirmation = %+v", next)
	}

	next, cmd, _ = next.handleDevicesKey(deviceKey("n"))
	if cmd != nil || next.deviceConfirming || next.revokeDeviceID != "" {
		t.Fatal("n should cancel revoke confirmation")
	}

	next, _, _ = next.handleDevicesKey(deviceKey("r"))
	next, cmd, _ = next.handleDevicesKey(deviceKey("y"))
	if cmd == nil || next.deviceConfirming {
		t.Fatal("y should confirm revoke and return command")
	}
	msg, ok := cmd().(deviceRevokedMsg)
	if !ok || msg.err != nil || msg.deviceID != "other" {
		t.Fatalf("cmd msg = %+v, want successful deviceRevokedMsg for other", msg)
	}
	if remote.revokeCalls != 1 || remote.revokeToken != "token" || remote.revokeID != "other" {
		t.Fatalf("revoke call = calls %d token %q id %q", remote.revokeCalls, remote.revokeToken, remote.revokeID)
	}

	next, cmd, _ = next.handleDevicesKey(deviceKey("esc"))
	if cmd != nil || next.screen != screenWelcome {
		t.Fatalf("esc should return to welcome, screen = %v", next.screen)
	}
}

func TestDevicesMessages(t *testing.T) {
	remote := &devicesTestRemote{}
	fs := &devicesTestFS{id: "current"}
	m := model{
		loggedIn:     true,
		screen:       screenDevices,
		client:       remote,
		devices:      fs,
		session:      app.Session{User: &domain.User{ID: 7}, ServerToken: "token"},
		deviceCursor: 5,
	}

	updated, cmd := m.Update(devicesLoadedMsg{
		currentID: "current",
		devices:   []domain.Device{{DeviceID: "current"}, {DeviceID: "other"}},
	})
	got := updated.(model)
	if cmd != nil || !got.devicesLoaded || got.deviceCurrentID != "current" || len(got.deviceList) != 2 || got.deviceCursor != 1 {
		t.Fatalf("after devicesLoadedMsg = %+v", got)
	}

	updated, _ = got.Update(devicesLoadedMsg{currentID: "current", err: errors.New("server down")})
	got = updated.(model)
	if got.deviceErr == nil || len(got.deviceList) != 0 || got.deviceCursor != 0 {
		t.Fatalf("after devicesLoadedMsg error = %+v", got)
	}

	updated, cmd = got.Update(deviceRevokedMsg{deviceID: "other", err: errors.New("revoke failed")})
	got = updated.(model)
	if cmd != nil || !strings.Contains(got.noticeText, "Ошибка отзыва устройства") {
		t.Fatalf("after revoked error notice = %q", got.noticeText)
	}

	updated, cmd = got.Update(deviceRevokedMsg{deviceID: "other"})
	got = updated.(model)
	if cmd == nil || got.noticeText != "Устройство отозвано." {
		t.Fatalf("after revoked success notice = %q cmd nil = %t", got.noticeText, cmd == nil)
	}
	msg, ok := cmd().(devicesLoadedMsg)
	if !ok || msg.err != nil {
		t.Fatalf("reload cmd msg = %+v", msg)
	}
}

func TestViewDevices(t *testing.T) {
	m := model{
		screen:          screenDevices,
		devicesLoaded:   true,
		deviceCurrentID: "current-id",
		deviceList: []domain.Device{
			{DeviceID: "current-id", LastAppliedSeq: 4, LastSeenAtUnix: 1767225600},
			{DeviceID: "other-id", LastAppliedSeq: 2, LastSeenAtUnix: 1767225600},
		},
	}

	view := m.View().Content
	for _, want := range []string{"Текущее устройство: current-id", "(текущее)", "other-id", "seq 4"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}
