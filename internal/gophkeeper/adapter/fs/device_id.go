package fs

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

func deviceIDPath(userID int64) (string, error) {
	return paths.DeviceIDPath(userID)
}

// EnsureDeviceID возвращает постоянный идентификатор устройства пользователя.
//
// Если файл с ID уже есть, возвращается его обрезанное содержимое. Если файла нет
// или он пуст, генерируется случайный hex-ID из 16 байт, создаётся каталог с
// правами 0700 и файл атомарно записывается с правами 0600.
func EnsureDeviceID(userID int64) (string, error) {
	path, err := deviceIDPath(userID)
	if err != nil {
		return "", err
	}
	if raw, err := fsutil.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(raw)); id != "" {
			return id, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", err
	}
	id, err := crypto.RandomHex(16)
	if err != nil {
		return "", err
	}
	if err := fsutil.WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, id)
		return err
	}); err != nil {
		return "", err
	}
	return id, nil
}

// DeviceIDProvider — адаптер app.DeviceIDProvider поверх EnsureDeviceID.
type DeviceIDProvider struct{}

// EnsureDeviceID возвращает постоянный идентификатор устройства пользователя.
func (DeviceIDProvider) EnsureDeviceID(userID int64) (string, error) {
	return EnsureDeviceID(userID)
}
