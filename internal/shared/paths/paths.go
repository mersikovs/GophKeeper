package paths

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const appDirName = ".gophkeeper"

// AppDir возвращает ~/.gophkeeper, создавая директорию при необходимости.
func AppDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(home, appDirName)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return dir, nil
}

func DBPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "app.db"), nil
}

func ConfigPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func FilesDir(userID int64) (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "files", fmt.Sprintf("%d", userID)), nil
}

func DeviceIDPath(userID int64) (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "devices", fmt.Sprintf("%d", userID), "device_id"), nil
}

func RestoredDir() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "restored"), nil
}

func LockPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "instance.lock"), nil
}

func DefaultDeviceRequestPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "gophkeeper-device-request.gkreq"
	}
	return filepath.Join(home, "gophkeeper-device-request.gkreq")
}

func DefaultTransferPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "gophkeeper-transfer.gkt"
	}
	return filepath.Join(home, "gophkeeper-transfer.gkt")
}

func ExpandUserPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
