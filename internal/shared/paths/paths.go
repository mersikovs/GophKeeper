// Package paths вычисляет пути клиентского приложения: каталог ~/.gophkeeper,
// файлы БД и конфигурации, каталоги файлов и восстановления, а также раскрывает
// "~" в пользовательских путях.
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

// DBPath возвращает путь к локальной базе данных клиента
// (~/.gophkeeper/app.db). Используется в cmd/gophkeeper/main.go при открытии
// хранилища.
func DBPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "app.db"), nil
}

// ConfigPath возвращает путь к локальному конфигу клиента
// (~/.gophkeeper/config.json). Используется в cmd/gophkeeper/main.go при
// загрузке настроек.
func ConfigPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// FilesDir возвращает каталог зашифрованных файлов пользователя
// (~/.gophkeeper/files/<userID>). Используется при импорте файлов и
// синхронизации.
func FilesDir(userID int64) (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "files", fmt.Sprintf("%d", userID)), nil
}

// DeviceIDPath возвращает путь к файлу device_id пользователя
// (~/.gophkeeper/devices/<userID>/device_id). Используется адаптером fs.
func DeviceIDPath(userID int64) (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "devices", fmt.Sprintf("%d", userID), "device_id"), nil
}

// RestoredDir возвращает каталог для восстановленных файлов
// (~/.gophkeeper/restored). Используется UI при восстановлении файла.
func RestoredDir() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "restored"), nil
}

// LockPath возвращает путь к файлу блокировки экземпляра
// (~/.gophkeeper/instance.lock). Используется в cmd/gophkeeper/main.go для
// защиты от одновременного запуска.
func LockPath() (string, error) {
	dir, err := AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "instance.lock"), nil
}

// DefaultDeviceRequestPath возвращает путь по умолчанию для файла запроса
// устройства: ~/gophkeeper-device-request.gkreq, либо имя файла в текущем
// каталоге, если домашний каталог не определён.
func DefaultDeviceRequestPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "gophkeeper-device-request.gkreq"
	}
	return filepath.Join(home, "gophkeeper-device-request.gkreq")
}

// DefaultTransferPath возвращает путь по умолчанию для файла переноса
func DefaultTransferPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "gophkeeper-transfer.gkt"
	}
	return filepath.Join(home, "gophkeeper-transfer.gkt")
}

// ExpandUserPath обрезает пробелы по краям и заменяет ведущий "~" или "~/" на
// домашний каталог пользователя; остальные пути возвращает без изменений.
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
