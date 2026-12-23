// Package config загружает конфигурацию сервера из переменных окружения и
// проверяет обязательные параметры, лимиты подключений и длительности.
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config — конфигурация сервера
type Config struct {
	GRPCAddr          string
	DatabaseURL       string
	DBMaxConns        int32
	DBMinConns        int32
	DBMaxConnLifetime time.Duration
	DBMaxConnIdleTime time.Duration
	MinioEndpoint     string
	MinioAccessKey    string
	MinioSecretKey    string
	MinioBucket       string
	MinioUseSSL       bool
	SessionTTL        time.Duration
	OpaqueKeyPath     string
	TLSCert           string
	TLSKey            string
}

// Load читает конфигурацию сервера из переменных окружения и проверяет её.
//
// Значения по умолчанию заданы для адреса gRPC, параметров MinIO, пути ключа
// OPAQUE, лимитов подключений к БД и SessionTTL. Обязательны GK_DATABASE_URL,
// GK_MINIO_ACCESS_KEY и GK_MINIO_SECRET_KEY. Числа и длительности разбираются с
// ошибкой при неверном формате; проверяются положительность лимитов БД и
// SessionTTL, а также DBMinConns <= DBMaxConns.
func Load() (Config, error) {
	cfg := Config{
		GRPCAddr:       getEnv("GK_GRPC_ADDR", ":50051"),
		DatabaseURL:    os.Getenv("GK_DATABASE_URL"),
		MinioEndpoint:  getEnv("GK_MINIO_ENDPOINT", "minio:9000"),
		MinioAccessKey: os.Getenv("GK_MINIO_ACCESS_KEY"),
		MinioSecretKey: os.Getenv("GK_MINIO_SECRET_KEY"),
		MinioBucket:    getEnv("GK_MINIO_BUCKET", "gophkeeper-blobs"),
		OpaqueKeyPath:  getEnv("GK_OPAQUE_KEY_PATH", "opaque_server.key"),
		TLSCert:        os.Getenv("GK_TLS_CERT"),
		TLSKey:         os.Getenv("GK_TLS_KEY"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, fmt.Errorf("GK_DATABASE_URL is required")
	}
	if cfg.MinioAccessKey == "" || cfg.MinioSecretKey == "" {
		return Config{}, fmt.Errorf("GK_MINIO_ACCESS_KEY and GK_MINIO_SECRET_KEY are required")
	}
	useSSL, err := strconv.ParseBool(getEnv("GK_MINIO_USE_SSL", "false"))
	if err != nil {
		return Config{}, fmt.Errorf("parse GK_MINIO_USE_SSL: %w", err)
	}
	cfg.MinioUseSSL = useSSL

	if cfg.DBMaxConns, err = getEnvInt32("GK_DB_MAX_CONNS", 10); err != nil {
		return Config{}, err
	}
	if cfg.DBMinConns, err = getEnvInt32("GK_DB_MIN_CONNS", 2); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxConnLifetime, err = getEnvDuration("GK_DB_MAX_CONN_LIFETIME", 30*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxConnIdleTime, err = getEnvDuration("GK_DB_MAX_CONN_IDLE_TIME", 5*time.Minute); err != nil {
		return Config{}, err
	}
	if cfg.SessionTTL, err = getEnvDuration("GK_SESSION_TTL", 2*time.Hour); err != nil {
		return Config{}, err
	}
	if cfg.DBMaxConns <= 0 {
		return Config{}, fmt.Errorf("GK_DB_MAX_CONNS must be positive")
	}
	if cfg.DBMinConns < 0 || cfg.DBMinConns > cfg.DBMaxConns {
		return Config{}, fmt.Errorf("GK_DB_MIN_CONNS must be between 0 and GK_DB_MAX_CONNS")
	}
	if cfg.DBMaxConnLifetime <= 0 {
		return Config{}, fmt.Errorf("GK_DB_MAX_CONN_LIFETIME must be positive")
	}
	if cfg.DBMaxConnIdleTime <= 0 {
		return Config{}, fmt.Errorf("GK_DB_MAX_CONN_IDLE_TIME must be positive")
	}
	if cfg.SessionTTL <= 0 {
		return Config{}, fmt.Errorf("GK_SESSION_TTL must be positive")
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return Config{}, fmt.Errorf("GK_TLS_CERT and GK_TLS_KEY must be set together")
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt32(key string, fallback int32) (int32, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return int32(v), nil
}

func getEnvDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	v, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return v, nil
}
