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

func EnsureDeviceID(userID int64) (string, error) {
	path, err := deviceIDPath(userID)
	if err != nil {
		return "", err
	}
	if raw, err := os.ReadFile(path); err == nil {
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

type DeviceIDProvider struct{}

func (DeviceIDProvider) EnsureDeviceID(userID int64) (string, error) {
	return EnsureDeviceID(userID)
}
