package ui

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/transfer"
)

type transferTestDevices struct {
	Devices
	priv   []byte
	pub    []byte
	keyErr error
}

func (d *transferTestDevices) LoadDevicePrivateKey() ([]byte, []byte, error) {
	if d.keyErr != nil {
		return nil, nil, d.keyErr
	}
	return d.priv, d.pub, nil
}

func TestTransferImportMenuShowsFingerprintAndRequiresConfirmation(t *testing.T) {
	pub := bytes.Repeat([]byte{7}, 32)
	wantFP := transfer.Fingerprint(pub)
	devices := &transferTestDevices{priv: bytes.Repeat([]byte{1}, 32), pub: pub}
	m := model{screen: screenMenu, cursor: 3, devices: devices}

	next, cmd := m.handleMenuKey(deviceKey("enter"))
	if cmd == nil {
		t.Fatal("import form should be initialized")
	}
	if next.screen != screenTransferImport {
		t.Fatalf("screen = %v, want screenTransferImport", next.screen)
	}
	if next.transferFingerprint != wantFP {
		t.Fatalf("transferFingerprint = %q, want %q", next.transferFingerprint, wantFP)
	}

	view := next.View().Content
	for _, want := range []string{wantFP, "Отпечаток этого устройства", "Сверьте его с отпечатком"} {
		if !strings.Contains(view, want) {
			t.Fatalf("import view missing %q:\n%s", want, view)
		}
	}

	next, cmd, _ = next.handleCompletedForm()
	if cmd != nil {
		t.Fatal("unconfirmed fingerprint must not start import command")
	}
	if next.screen != screenMenu || !strings.Contains(next.noticeText, "отпечаток устройства не подтверждён") {
		t.Fatalf("unconfirmed import state = screen %v notice %q", next.screen, next.noticeText)
	}
}

func TestTransferImportMenuWithoutDeviceKeyShowsError(t *testing.T) {
	devices := &transferTestDevices{keyErr: errors.New("сначала создайте файл-запрос на этом устройстве")}
	m := model{screen: screenMenu, cursor: 3, devices: devices}

	next, cmd := m.handleMenuKey(deviceKey("enter"))
	if cmd != nil || next.screen != screenMenu {
		t.Fatalf("without device key screen = %v cmd nil = %t", next.screen, cmd == nil)
	}
	if !strings.Contains(next.noticeText, "сначала создайте файл-запрос") {
		t.Fatalf("notice = %q", next.noticeText)
	}
}

func TestDeviceFingerprint(t *testing.T) {
	pub := bytes.Repeat([]byte{9}, 32)
	devices := &transferTestDevices{pub: pub}
	fp, err := deviceFingerprint(devices)
	if err != nil {
		t.Fatalf("deviceFingerprint() error = %v", err)
	}
	if fp != transfer.Fingerprint(pub) {
		t.Fatalf("fingerprint = %q, want %q", fp, transfer.Fingerprint(pub))
	}
	if _, err := deviceFingerprint(&transferTestDevices{keyErr: errors.New("no key")}); err == nil {
		t.Fatal("deviceFingerprint() error = nil, want error")
	}
}
