package opaqueconf

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestIDs(t *testing.T) {
	tests := []struct {
		name  string
		login string
	}{
		{name: "empty", login: ""},
		{name: "alice", login: "alice"},
		{name: "dash", login: "alice-1"},
	}

	seen := make(map[string]string)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(ClientID(tt.login)); got != tt.login {
				t.Fatalf("ClientID(%q) = %q, want %q", tt.login, got, tt.login)
			}
			got := CredentialID(tt.login)
			if len(got) != 32 {
				t.Fatalf("len(CredentialID(%q)) = %d, want 32", tt.login, len(got))
			}
			if !bytes.Equal(got, CredentialID(tt.login)) {
				t.Fatalf("CredentialID(%q) is not deterministic", tt.login)
			}
			key := string(got)
			if prev, ok := seen[key]; ok {
				t.Fatalf("CredentialID(%q) collides with CredentialID(%q)", tt.login, prev)
			}
			seen[key] = tt.login
		})
	}
}

func TestConfiguration(t *testing.T) {
	if Configuration() == nil {
		t.Fatal("Configuration() = nil")
	}
}

func TestLoadOrCreateServerKeyMaterial(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "opaque.key")

	created, err := LoadOrCreateServerKeyMaterial(path)
	if err != nil {
		t.Fatalf("LoadOrCreateServerKeyMaterial() error = %v", err)
	}
	if created == nil {
		t.Fatal("LoadOrCreateServerKeyMaterial() = nil")
	}
	createdData := created.Encode()

	loaded, err := LoadOrCreateServerKeyMaterial(path)
	if err != nil {
		t.Fatalf("LoadOrCreateServerKeyMaterial() reload error = %v", err)
	}
	if !bytes.Equal(loaded.Encode(), createdData) {
		t.Fatal("reloaded key material differs from created key material")
	}

	if err := os.WriteFile(path, []byte("corrupted"), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := LoadOrCreateServerKeyMaterial(path); err == nil {
		t.Fatal("LoadOrCreateServerKeyMaterial() error = nil, want decode error")
	}
}

func TestLoadOrCreateServerKeyMaterialReadError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dir")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}
	if _, err := LoadOrCreateServerKeyMaterial(path); err == nil {
		t.Fatal("LoadOrCreateServerKeyMaterial() error = nil, want read error")
	}
}
