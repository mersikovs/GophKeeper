package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExpandUserPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home dir: %v", err)
	}
	if got, want := ExpandUserPath("~/dir/file.gkt"), filepath.Join(home, "dir", "file.gkt"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if got := ExpandUserPath("~"); got != home {
		t.Fatalf("got %q want %q", got, home)
	}
	if got := ExpandUserPath("relative/path"); got != "relative/path" {
		t.Fatalf("unexpected path: %q", got)
	}
}

func TestDeviceIDPathIsPerUser(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home dir: %v", err)
	}
	p1, err := DeviceIDPath(1)
	if err != nil {
		t.Fatalf("DeviceIDPath(1): %v", err)
	}
	p2, err := DeviceIDPath(2)
	if err != nil {
		t.Fatalf("DeviceIDPath(2): %v", err)
	}
	if p1 == p2 {
		t.Fatalf("paths for different users are equal: %q", p1)
	}
	if got, want := p1, filepath.Join(home, ".gophkeeper", "devices", "1", "device_id"); got != want {
		t.Fatalf("DeviceIDPath(1) = %q, want %q", got, want)
	}
}

func TestDefaultPaths(t *testing.T) {
	if got := filepath.Base(DefaultDeviceRequestPath()); got != "gophkeeper-device-request.gkreq" {
		t.Fatalf("device request default file = %q", got)
	}
	if got := filepath.Base(DefaultTransferPath()); got != "gophkeeper-transfer.gkt" {
		t.Fatalf("transfer default file = %q", got)
	}
}
