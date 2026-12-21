// Package fsutil содержит утилиты файловой системы: атомарную запись файла
// через временный файл и очистку оставшихся временных файлов.
package fsutil

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WriteFileAtomic записывает файл через временный файл и атомарно заменяет им
// целевой path.
//
// Каталог для path должен существовать заранее. Используется для атомарной
// записи конфигурации, ключей, device_id, файлов переноса и импортированных
// файлов.
func WriteFileAtomic(path string, perm os.FileMode, write func(io.Writer) error) (err error) {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if committed {
			return
		}
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()

	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if err := write(tmp); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	committed = true

	if dirFile, err := os.Open(dir); err == nil {
		_ = dirFile.Sync()
		_ = dirFile.Close()
	}
	return nil
}

var removeFile = os.Remove

// CleanupAtomicTempFiles удаляет оставшиеся временные файлы WriteFileAtomic
// в дереве root и возвращает количество удалёных файлов.
//
// Удаляются только обычные файлы, имя которых начинается с точки и содержит
// ".tmp-"; каталоги, символические ссылки и остальные файлы не затрагиваются.
// Если root не существует, возвращает 0 и nil. Ошибки обхода и удаления
// собираются через errors.Join, обработка остальных файлов продолжаеться.
func CleanupAtomicTempFiles(root string) (removed int, err error) {
	if _, statErr := os.Stat(root); errors.Is(statErr, os.ErrNotExist) {
		return 0, nil
	} else if statErr != nil {
		return 0, statErr
	}

	var errs []error
	walkErr := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			errs = append(errs, walkErr)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, ".") || !strings.Contains(name, ".tmp-") {
			return nil
		}
		if removeErr := removeFile(path); removeErr != nil {
			errs = append(errs, fmt.Errorf("не удалось удалить %s: %w", path, removeErr))
			return nil
		}
		removed++
		return nil
	})
	if walkErr != nil {
		errs = append(errs, walkErr)
	}
	return removed, errors.Join(errs...)
}
