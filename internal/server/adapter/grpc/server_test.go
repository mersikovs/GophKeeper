package grpcadapter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNewServerTLSValidation(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "server.crt")
	keyPath := filepath.Join(dir, "server.key")
	if err := os.WriteFile(certPath, []byte("not a cert"), 0600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("not a key"), 0600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	tests := []struct {
		name string
		opts Options
	}{
		{
			name: "cert without key",
			opts: Options{TLSCertFile: certPath},
		},
		{
			name: "key without cert",
			opts: Options{TLSKeyFile: keyPath},
		},
		{
			name: "invalid cert pair",
			opts: Options{TLSCertFile: certPath, TLSKeyFile: keyPath},
		},
		{
			name: "missing files",
			opts: Options{
				TLSCertFile: filepath.Join(dir, "missing.crt"),
				TLSKeyFile:  filepath.Join(dir, "missing.key"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, err := NewServer(&fakeSessionChecker{}, tt.opts)
			if err == nil {
				srv.Stop()
				t.Fatal("NewServer() error = nil, want error")
			}
		})
	}
}

func TestNewServerPlaintext(t *testing.T) {
	srv, err := NewServer(&fakeSessionChecker{}, Options{})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.Stop()
}
