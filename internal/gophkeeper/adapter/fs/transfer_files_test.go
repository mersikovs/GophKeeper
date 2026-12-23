package fs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceRequestFileRoundTrip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	path := filepath.Join(t.TempDir(), "device.gkreq")
	fp, err := WriteDeviceRequestFile(path)
	if err != nil {
		t.Fatalf("WriteDeviceRequestFile: %v", err)
	}
	if len(fp) != 16 {
		t.Fatalf("len(fingerprint) = %d, want 16", len(fp))
	}

	req, err := ReadDeviceRequestFile(path)
	if err != nil {
		t.Fatalf("ReadDeviceRequestFile: %v", err)
	}
	if req.Version != transferRequestVersion {
		t.Fatalf("version = %d, want %d", req.Version, transferRequestVersion)
	}
	if len(req.PublicKey) != 32 {
		t.Fatalf("len(public key) = %d, want 32", len(req.PublicKey))
	}
	if req.Fingerprint != fp {
		t.Fatalf("fingerprint = %q, want %q", req.Fingerprint, fp)
	}
}

func TestDeviceRequestReader(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	path := filepath.Join(t.TempDir(), "device.gkreq")
	fp, err := WriteDeviceRequestFile(path)
	if err != nil {
		t.Fatalf("WriteDeviceRequestFile: %v", err)
	}
	req, err := DeviceRequestReader{}.ReadDeviceRequest(path)
	if err != nil {
		t.Fatalf("ReadDeviceRequest: %v", err)
	}
	if req.Fingerprint != fp || len(req.PublicKey) != 32 {
		t.Fatalf("unexpected request: %+v", req)
	}
}

func TestReadDeviceRequestFileValidation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	dir := t.TempDir()
	validPath := filepath.Join(dir, "valid.gkreq")
	if _, err := WriteDeviceRequestFile(validPath); err != nil {
		t.Fatalf("WriteDeviceRequestFile: %v", err)
	}
	// #nosec G304 -- это не ввод пользователя, тестовая директория.
	raw, err := os.ReadFile(validPath)
	if err != nil {
		t.Fatalf("read valid request: %v", err)
	}

	tests := []struct {
		name    string
		modify  func(*DeviceRequest)
		wantSub string
	}{
		{"bad version", func(r *DeviceRequest) { r.Version = 99 }, "неподдерживаемая версия"},
		{"bad fingerprint", func(r *DeviceRequest) { r.Fingerprint = strings.Repeat("0", 16) }, "fingerprint"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var req DeviceRequest
			if err := json.Unmarshal(raw, &req); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			tt.modify(&req)
			modified, err := json.Marshal(req)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			path := filepath.Join(dir, tt.name+".gkreq")
			if err := os.WriteFile(path, modified, 0600); err != nil {
				t.Fatalf("write modified request: %v", err)
			}
			if _, err := ReadDeviceRequestFile(path); err == nil || !strings.Contains(err.Error(), tt.wantSub) {
				t.Fatalf("ReadDeviceRequestFile error = %v, want substring %q", err, tt.wantSub)
			}
		})
	}
}
