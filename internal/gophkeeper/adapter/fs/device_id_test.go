package fs

import (
	"encoding/hex"
	"os"
	"runtime"
	"testing"
)

func TestEnsureDeviceID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	id, err := EnsureDeviceID(7)
	if err != nil {
		t.Fatalf("EnsureDeviceID: %v", err)
	}
	if len(id) != 32 {
		t.Fatalf("len(id) = %d, want 32", len(id))
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Fatalf("id is not hex: %v", err)
	}

	again, err := EnsureDeviceID(7)
	if err != nil {
		t.Fatalf("second EnsureDeviceID: %v", err)
	}
	if again != id {
		t.Fatalf("second call returned %q, want %q", again, id)
	}

	other, err := EnsureDeviceID(8)
	if err != nil {
		t.Fatalf("EnsureDeviceID for other user: %v", err)
	}
	if other == id {
		t.Fatalf("different users got the same device id %q", id)
	}

	path, err := deviceIDPath(7)
	if err != nil {
		t.Fatalf("deviceIDPath: %v", err)
	}
	// #nosec G304 -- это не ввод пользователя, тестовая директория.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read device_id: %v", err)
	}
	if string(raw) != id {
		t.Fatalf("file contains %q, want %q", raw, id)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat device_id: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestDeviceIDProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	id, err := DeviceIDProvider{}.EnsureDeviceID(42)
	if err != nil {
		t.Fatalf("EnsureDeviceID: %v", err)
	}
	if len(id) != 32 {
		t.Fatalf("len(id) = %d, want 32", len(id))
	}
}
