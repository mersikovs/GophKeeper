package config

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testDefaultAddr = "127.0.0.1:50051"
	testLANAddr     = "gophkeeper.lan:50051"
)

func TestParseDefaultsWhenFileIsMissing(t *testing.T) {
	cfg, err := Parse(nil, env(nil), filepath.Join(t.TempDir(), "config.json"), nil)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.ServerAddr != testDefaultAddr {
		t.Fatalf("ServerAddr = %q, want %q", cfg.ServerAddr, testDefaultAddr)
	}
	if !cfg.TLS {
		t.Fatal("TLS = false, want true by default")
	}
	if cfg.CAFile != "" {
		t.Fatalf("CAFile = %q, want empty", cfg.CAFile)
	}
}

func TestParseTLSPrecedence(t *testing.T) {
	dir := t.TempDir()
	defaultPath := writeConfig(t, dir, "config.json",
		`{"server_address":"file.lan:50051","tls":true,"ca_file":"file-ca.pem"}`)
	tests := []struct {
		name       string
		args       []string
		env        map[string]string
		wantTLS    bool
		wantCAFile string
	}{
		{
			name:       "file",
			wantTLS:    true,
			wantCAFile: "file-ca.pem",
		},
		{
			name:       "env overrides file",
			env:        map[string]string{envTLS: "true", envCAFile: "env-ca.pem"},
			wantTLS:    true,
			wantCAFile: "env-ca.pem",
		},
		{
			name:       "flag overrides env and file",
			args:       []string{"--tls=true", "--ca-file", "flag-ca.pem"},
			env:        map[string]string{envTLS: "false", envCAFile: "env-ca.pem"},
			wantTLS:    true,
			wantCAFile: "flag-ca.pem",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse(tt.args, env(tt.env), defaultPath, nil)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if cfg.TLS != tt.wantTLS {
				t.Fatalf("TLS = %v, want %v", cfg.TLS, tt.wantTLS)
			}
			if cfg.CAFile != tt.wantCAFile {
				t.Fatalf("CAFile = %q, want %q", cfg.CAFile, tt.wantCAFile)
			}
		})
	}
}

func TestParseTLSDisabledExplicitly(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		content string
	}{
		{
			name:    "json",
			content: `{"tls":false}`,
		},
		{
			name: "env",
			env:  map[string]string{envTLS: "false"},
		},
		{
			name: "flag",
			args: []string{"--tls=false"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := ""
			if tt.content != "" {
				path = writeConfig(t, t.TempDir(), "config.json", tt.content)
			}
			cfg, err := Parse(tt.args, env(tt.env), path, nil)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if cfg.TLS {
				t.Fatal("TLS = true, want false")
			}
		})
	}
}

func TestParsePrecedence(t *testing.T) {
	dir := t.TempDir()
	defaultPath := writeConfig(t, dir, "config.json", `{"server_address":"file.lan:50051"}`)
	otherPath := writeConfig(t, dir, "other.json", `{"server_address":"other.lan:50052"}`)

	tests := []struct {
		name string
		args []string
		env  map[string]string
		want string
	}{
		{
			name: "file",
			want: "file.lan:50051",
		},
		{
			name: "env overrides file",
			env:  map[string]string{envServerAddr: "env.lan:50051"},
			want: "env.lan:50051",
		},
		{
			name: "flag overrides env and file",
			args: []string{"--server", "flag.lan:50051"},
			env:  map[string]string{envServerAddr: "env.lan:50051"},
			want: "flag.lan:50051",
		},
		{
			name: "config flag overrides config env",
			args: []string{"--config", otherPath},
			env:  map[string]string{envConfigPath: defaultPath},
			want: "other.lan:50052",
		},
		{
			name: "empty env is ignored",
			env:  map[string]string{envConfigPath: "", envServerAddr: ""},
			want: "file.lan:50051",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse(tt.args, env(tt.env), defaultPath, nil)
			if err != nil {
				t.Fatalf("Parse() error = %v", err)
			}
			if cfg.ServerAddr != tt.want {
				t.Fatalf("ServerAddr = %q, want %q", cfg.ServerAddr, tt.want)
			}
		})
	}
}

func TestParseConfigFromEnv(t *testing.T) {
	path := writeConfig(t, t.TempDir(), "custom.json", `{"server_address":"env-file.lan:50051"}`)

	cfg, err := Parse(nil, env(map[string]string{envConfigPath: path}), filepath.Join(t.TempDir(), "missing.json"), nil)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if cfg.ServerAddr != "env-file.lan:50051" {
		t.Fatalf("ServerAddr = %q, want %q", cfg.ServerAddr, "env-file.lan:50051")
	}
}

func TestParseErrors(t *testing.T) {
	dir := t.TempDir()
	defaultPath := writeConfig(t, dir, "config.json", `{"server_address":"file.lan:50051"}`)

	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		content string
		wantErr string
	}{
		{
			name:    "unknown field",
			content: `{"server_address":"gk.lan:50051","address":"gk.lan:50051"}`,
			wantErr: `unknown field "address"`,
		},
		{
			name:    "malformed JSON",
			content: `{"server_address":`,
			wantErr: "не удалось разобрать файл конфигурации",
		},
		{
			name:    "empty file value",
			content: `{"server_address":""}`,
			wantErr: "некорректный адрес сервера",
		},
		{
			name:    "invalid port",
			content: `{"server_address":"gk.lan:not-a-port"}`,
			wantErr: "некорректный адрес сервера",
		},
		{
			name:    "missing host",
			content: `{"server_address":":50051"}`,
			wantErr: "некорректный адрес сервера",
		},
		{
			name:    "explicit config file missing",
			args:    []string{"--config", filepath.Join(dir, "missing.json")},
			wantErr: "не найден",
		},
		{
			name:    "config env file missing",
			env:     map[string]string{envConfigPath: filepath.Join(dir, "missing.json")},
			wantErr: "не найден",
		},
		{
			name:    "empty config flag",
			args:    []string{"--config", ""},
			wantErr: "путь к конфигурации не может быть пустым",
		},
		{
			name:    "empty server flag",
			args:    []string{"--server", ""},
			wantErr: "адрес сервера не может быть пустым",
		},
		{
			name:    "empty server env",
			env:     map[string]string{envServerAddr: "   "},
			wantErr: "некорректный адрес сервера",
		},
		{
			name:    "unexpected argument",
			args:    []string{"extra"},
			wantErr: "неожиданные аргументы",
		},
		{
			name:    "invalid tls env",
			env:     map[string]string{envTLS: "maybe"},
			wantErr: "некорректное значение GK_TLS",
		},
		{
			name:    "empty ca file flag",
			args:    []string{"--ca-file", ""},
			wantErr: "путь к CA-сертификату не может быть пустым",
		},
		{
			name:    "empty ca file json",
			content: `{"server_address":"gk.lan:50051","ca_file":""}`,
			wantErr: "путь к CA-сертификату не может быть пустым",
		},
		{
			name:    "ca file with tls disabled",
			content: `{"server_address":"gk.lan:50051","tls":false,"ca_file":"ca.pem"}`,
			wantErr: "ca_file задан, но TLS отключён",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := defaultPath
			if tt.content != "" {
				path = writeConfig(t, dir, strings.ReplaceAll(tt.name, " ", "_")+".json", tt.content)
			}
			_, err := Parse(tt.args, env(tt.env), path, nil)
			if err == nil {
				t.Fatal("Parse() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Parse() error = %q, want substring %q", err, tt.wantErr)
			}
		})
	}
}

func TestParseHelp(t *testing.T) {
	var out bytes.Buffer
	_, err := Parse([]string{"--help"}, env(nil), "", &out)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("Parse() error = %v, want flag.ErrHelp", err)
	}
	if !strings.Contains(out.String(), "-config") || !strings.Contains(out.String(), "-server") ||
		!strings.Contains(out.String(), "-tls") || !strings.Contains(out.String(), "-ca-file") {
		t.Fatalf("help output = %q, want flags", out.String())
	}
}

func env(values map[string]string) func(string) string {
	return func(key string) string {
		return values[key]
	}
}

func writeConfig(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}
