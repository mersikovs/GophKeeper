package config

import (
	"maps"
	"strings"
	"testing"
	"time"
)

var configEnvKeys = []string{
	"GK_GRPC_ADDR",
	"GK_DATABASE_URL",
	"GK_MINIO_ENDPOINT",
	"GK_MINIO_ACCESS_KEY",
	"GK_MINIO_SECRET_KEY",
	"GK_MINIO_BUCKET",
	"GK_MINIO_USE_SSL",
	"GK_DB_MAX_CONNS",
	"GK_DB_MIN_CONNS",
	"GK_DB_MAX_CONN_LIFETIME",
	"GK_DB_MAX_CONN_IDLE_TIME",
	"GK_SESSION_TTL",
	"GK_OPAQUE_KEY_PATH",
	"GK_TLS_CERT",
	"GK_TLS_KEY",
}

func TestLoad(t *testing.T) {
	// #nosec G101 -- тестовые данные, не секреты
	required := map[string]string{
		"GK_DATABASE_URL":     "postgres://u:p@localhost:5432/gk",
		"GK_MINIO_ACCESS_KEY": "access",
		"GK_MINIO_SECRET_KEY": "secret",
	}

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr string
	}{
		{
			name: "defaults",
			env:  required,
			// #nosec G101 -- тестовые данные, не секреты
			want: Config{
				GRPCAddr:          ":50051",
				DatabaseURL:       "postgres://u:p@localhost:5432/gk",
				DBMaxConns:        10,
				DBMinConns:        2,
				DBMaxConnLifetime: 30 * time.Minute,
				DBMaxConnIdleTime: 5 * time.Minute,
				MinioEndpoint:     "minio:9000",
				MinioAccessKey:    "access",
				MinioSecretKey:    "secret",
				MinioBucket:       "gophkeeper-blobs",
				MinioUseSSL:       false,
				SessionTTL:        2 * time.Hour,
				OpaqueKeyPath:     "opaque_server.key",
			},
		},
		{
			name: "custom values",
			// #nosec G101 -- тестовые данные, не секреты
			env: map[string]string{
				"GK_GRPC_ADDR":             ":60051",
				"GK_DATABASE_URL":          "postgres://u:p@db:5432/custom",
				"GK_MINIO_ENDPOINT":        "storage:9000",
				"GK_MINIO_ACCESS_KEY":      "ak",
				"GK_MINIO_SECRET_KEY":      "sk",
				"GK_MINIO_BUCKET":          "bucket",
				"GK_MINIO_USE_SSL":         "true",
				"GK_DB_MAX_CONNS":          "20",
				"GK_DB_MIN_CONNS":          "3",
				"GK_DB_MAX_CONN_LIFETIME":  "1h",
				"GK_DB_MAX_CONN_IDLE_TIME": "10m",
				"GK_SESSION_TTL":           "2h",
				"GK_OPAQUE_KEY_PATH":       "/app/keys/opaque.key",
				"GK_TLS_CERT":              "/app/certs/server.crt",
				"GK_TLS_KEY":               "/app/certs/server.key",
			},
			// #nosec G101 -- тестовые данные, не секреты
			want: Config{
				GRPCAddr:          ":60051",
				DatabaseURL:       "postgres://u:p@db:5432/custom",
				DBMaxConns:        20,
				DBMinConns:        3,
				DBMaxConnLifetime: time.Hour,
				DBMaxConnIdleTime: 10 * time.Minute,
				MinioEndpoint:     "storage:9000",
				MinioAccessKey:    "ak",
				MinioSecretKey:    "sk",
				MinioBucket:       "bucket",
				MinioUseSSL:       true,
				SessionTTL:        2 * time.Hour,
				OpaqueKeyPath:     "/app/keys/opaque.key",
				TLSCert:           "/app/certs/server.crt",
				TLSKey:            "/app/certs/server.key",
			},
		},
		{
			name:    "missing database url",
			env:     map[string]string{"GK_MINIO_ACCESS_KEY": "access", "GK_MINIO_SECRET_KEY": "secret"},
			wantErr: "GK_DATABASE_URL is required",
		},
		{
			name:    "missing access key",
			env:     map[string]string{"GK_DATABASE_URL": "postgres://db", "GK_MINIO_SECRET_KEY": "secret"},
			wantErr: "GK_MINIO_ACCESS_KEY",
		},
		{
			name:    "missing secret key",
			env:     map[string]string{"GK_DATABASE_URL": "postgres://db", "GK_MINIO_ACCESS_KEY": "access"},
			wantErr: "GK_MINIO_SECRET_KEY",
		},
		{
			name:    "invalid ssl flag",
			env:     mergeEnv(required, map[string]string{"GK_MINIO_USE_SSL": "maybe"}),
			wantErr: "parse GK_MINIO_USE_SSL",
		},
		{
			name:    "invalid max conns",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONNS": "many"}),
			wantErr: "parse GK_DB_MAX_CONNS",
		},
		{
			name:    "invalid min conns",
			env:     mergeEnv(required, map[string]string{"GK_DB_MIN_CONNS": "many"}),
			wantErr: "parse GK_DB_MIN_CONNS",
		},
		{
			name:    "invalid conn lifetime",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONN_LIFETIME": "long"}),
			wantErr: "parse GK_DB_MAX_CONN_LIFETIME",
		},
		{
			name:    "invalid conn idle time",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONN_IDLE_TIME": "long"}),
			wantErr: "parse GK_DB_MAX_CONN_IDLE_TIME",
		},
		{
			name:    "invalid session ttl",
			env:     mergeEnv(required, map[string]string{"GK_SESSION_TTL": "long"}),
			wantErr: "parse GK_SESSION_TTL",
		},
		{
			name:    "non-positive max conns",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONNS": "0"}),
			wantErr: "GK_DB_MAX_CONNS must be positive",
		},
		{
			name:    "negative min conns",
			env:     mergeEnv(required, map[string]string{"GK_DB_MIN_CONNS": "-1"}),
			wantErr: "GK_DB_MIN_CONNS must be between",
		},
		{
			name:    "min conns above max conns",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONNS": "4", "GK_DB_MIN_CONNS": "5"}),
			wantErr: "GK_DB_MIN_CONNS must be between",
		},
		{
			name:    "non-positive conn lifetime",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONN_LIFETIME": "0s"}),
			wantErr: "GK_DB_MAX_CONN_LIFETIME must be positive",
		},
		{
			name:    "non-positive conn idle time",
			env:     mergeEnv(required, map[string]string{"GK_DB_MAX_CONN_IDLE_TIME": "0s"}),
			wantErr: "GK_DB_MAX_CONN_IDLE_TIME must be positive",
		},
		{
			name:    "zero session ttl",
			env:     mergeEnv(required, map[string]string{"GK_SESSION_TTL": "0s"}),
			wantErr: "GK_SESSION_TTL must be positive",
		},
		{
			name:    "negative session ttl",
			env:     mergeEnv(required, map[string]string{"GK_SESSION_TTL": "-1h"}),
			wantErr: "GK_SESSION_TTL must be positive",
		},
		{
			name:    "tls cert without key",
			env:     mergeEnv(required, map[string]string{"GK_TLS_CERT": "/certs/server.crt"}),
			wantErr: "GK_TLS_CERT and GK_TLS_KEY must be set together",
		},
		{
			name:    "tls key without cert",
			env:     mergeEnv(required, map[string]string{"GK_TLS_KEY": "/certs/server.key"}),
			wantErr: "GK_TLS_CERT and GK_TLS_KEY must be set together",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range configEnvKeys {
				t.Setenv(key, "")
			}
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			got, err := Load()
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Load() error = nil, want containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Load() error = %q, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func mergeEnv(base, overrides map[string]string) map[string]string {
	merged := make(map[string]string, len(base)+len(overrides))
	maps.Copy(merged, base)
	maps.Copy(merged, overrides)
	return merged
}
