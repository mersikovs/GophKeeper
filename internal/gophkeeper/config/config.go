// Package config разбирает конфигурацию клиента из флагов, переменных окружения
// и JSON-файла, выбирая адрес сервера по приоритету и проверяя формат host:port.
package config

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

const (
	defaultServerAddr = "127.0.0.1:50051"
	envConfigPath     = "GK_CONFIG"
	envServerAddr     = "GK_SERVER_ADDR"
	envTLS            = "GK_TLS"
	envCAFile         = "GK_CA_FILE"
)

// Config — настройки клиента.
type Config struct {
	ServerAddr string
	TLS        bool
	CAFile     string
}

type fileConfig struct {
	ServerAddr *string `json:"server_address"`
	TLS        *bool   `json:"tls"`
	CAFile     *string `json:"ca_file"`
}

// Parse собирает конфигурацию клиента из флагов, переменных окружения и
// JSON-файла и проверяет адрес сервера.
func Parse(args []string, getenv func(string) string, defaultPath string, output io.Writer) (Config, error) {
	fs := flag.NewFlagSet("gophkeeper", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {
		_, _ = fmt.Fprintln(fs.Output(), "Usage of gophkeeper:")
		fs.PrintDefaults()
	}

	var configPath string
	var serverAddr string
	var caFile string
	var tlsEnabled bool
	fs.StringVar(&configPath, "config", "", "путь к JSON-файлу конфигурации")
	fs.StringVar(&serverAddr, "server", "", "адрес gRPC-сервера (host:port)")
	fs.BoolVar(&tlsEnabled, "tls", true, "использовать TLS для подключения к серверу")
	fs.StringVar(&caFile, "ca-file", "", "путь к PEM-сертификату CA")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(output)
			fs.Usage()
		}
		return Config{}, err
	}
	if fs.NArg() > 0 {
		return Config{}, fmt.Errorf("неожиданные аргументы: %s", strings.Join(fs.Args(), " "))
	}

	setFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	path := defaultPath
	explicitPath := false
	if v := getenv(envConfigPath); v != "" {
		path = v
		explicitPath = true
	}
	if setFlags["config"] {
		if configPath == "" {
			return Config{}, errors.New("путь к конфигурации не может быть пустым")
		}
		path = configPath
		explicitPath = true
	}

	cfg := Config{ServerAddr: defaultServerAddr, TLS: true}
	if path != "" {
		fileCfg, found, err := readFile(path)
		if err != nil {
			return Config{}, err
		}
		if !found && explicitPath {
			return Config{}, fmt.Errorf("файл конфигурации %q не найден", path)
		}
		if found {
			if fileCfg.ServerAddr != nil {
				cfg.ServerAddr = *fileCfg.ServerAddr
			}
			if fileCfg.TLS != nil {
				cfg.TLS = *fileCfg.TLS
			}
			if fileCfg.CAFile != nil {
				if strings.TrimSpace(*fileCfg.CAFile) == "" {
					return Config{}, errors.New("путь к CA-сертификату не может быть пустым")
				}
				cfg.CAFile = *fileCfg.CAFile
			}
		}
	}

	if v := getenv(envServerAddr); v != "" {
		cfg.ServerAddr = v
	}
	if v := getenv(envTLS); v != "" {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("некорректное значение %s: %w", envTLS, err)
		}
		cfg.TLS = parsed
	}
	if v := getenv(envCAFile); v != "" {
		cfg.CAFile = v
	}
	if setFlags["server"] {
		if serverAddr == "" {
			return Config{}, errors.New("адрес сервера не может быть пустым")
		}
		cfg.ServerAddr = serverAddr
	}
	if setFlags["tls"] {
		cfg.TLS = tlsEnabled
	}
	if setFlags["ca-file"] {
		if strings.TrimSpace(caFile) == "" {
			return Config{}, errors.New("путь к CA-сертификату не может быть пустым")
		}
		cfg.CAFile = caFile
	}

	if err := validateServerAddr(cfg.ServerAddr); err != nil {
		return Config{}, err
	}
	if !cfg.TLS && cfg.CAFile != "" {
		return Config{}, errors.New("ca_file задан, но TLS отключён")
	}
	return cfg, nil
}

func readFile(path string) (fileConfig, bool, error) {
	f, err := fsutil.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return fileConfig{}, false, nil
	}
	if err != nil {
		return fileConfig{}, false, fmt.Errorf("не удалось открыть файл конфигурации %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()

	var cfg fileConfig
	if err := dec.Decode(&cfg); err != nil {
		return fileConfig{}, false, fmt.Errorf("не удалось разобрать файл конфигурации %q: %w", path, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("несколько JSON-значений")
		}
		return fileConfig{}, false, fmt.Errorf("не удалось разобрать файл конфигурации %q: %w", path, err)
	}
	return cfg, true, nil
}

func validateServerAddr(addr string) error {
	if addr == "" || strings.TrimSpace(addr) != addr {
		return fmt.Errorf("некорректный адрес сервера %q: ожидается host:port", addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return fmt.Errorf("некорректный адрес сервера %q: ожидается host:port", addr)
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("некорректный адрес сервера %q: порт должен быть от 1 до 65535", addr)
	}
	return nil
}
