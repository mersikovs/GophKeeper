package paths

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathBuilders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	tests := []struct {
		name string
		call func() (string, error)
		want string
	}{
		{
			name: "app dir",
			call: AppDir,
			want: filepath.Join(home, ".gophkeeper"),
		},
		{
			name: "db path",
			call: DBPath,
			want: filepath.Join(home, ".gophkeeper", "app.db"),
		},
		{
			name: "config path",
			call: ConfigPath,
			want: filepath.Join(home, ".gophkeeper", "config.json"),
		},
		{
			name: "files dir",
			call: func() (string, error) { return FilesDir(42) },
			want: filepath.Join(home, ".gophkeeper", "files", "42"),
		},
		{
			name: "restored dir",
			call: RestoredDir,
			want: filepath.Join(home, ".gophkeeper", "restored"),
		},
		{
			name: "lock path",
			call: LockPath,
			want: filepath.Join(home, ".gophkeeper", "instance.lock"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.call()
			if err != nil {
				t.Fatalf("call error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}

	info, err := os.Stat(filepath.Join(home, ".gophkeeper"))
	if err != nil {
		t.Fatalf("Stat app dir: %v", err)
	}
	if !info.IsDir() {
		t.Fatal("app dir is not a directory")
	}
}

func TestPathBuildersWithHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	tests := []struct {
		name string
		got  string
		want string
	}{
		{
			name: "device request",
			got:  DefaultDeviceRequestPath(),
			want: filepath.Join(home, "gophkeeper-device-request.gkreq"),
		},
		{
			name: "transfer",
			got:  DefaultTransferPath(),
			want: filepath.Join(home, "gophkeeper-transfer.gkt"),
		},
		{
			name: "expand tilde",
			got:  ExpandUserPath("~"),
			want: home,
		},
		{
			name: "expand tilde path",
			got:  ExpandUserPath("~/dir/file.gkt"),
			want: filepath.Join(home, "dir", "file.gkt"),
		},
		{
			name: "expand backslash path",
			got:  ExpandUserPath(`~\dir\file.gkt`),
			want: filepath.Join(home, `dir\file.gkt`),
		},
		{
			name: "trim whitespace",
			got:  ExpandUserPath("  relative/path  "),
			want: "relative/path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}
