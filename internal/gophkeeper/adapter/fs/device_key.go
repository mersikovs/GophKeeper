package fs

import (
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"
)

func devicePrivateKeyPath() (string, error) {
	dir, err := paths.AppDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "device_hpke.key"), nil
}

// LoadOrCreateDeviceKey возвращает приватный и публичный X25519-ключи устройства
// из ~/.gophkeeper/device_hpke.key.
func LoadOrCreateDeviceKey() ([]byte, []byte, error) {
	path, err := devicePrivateKeyPath()
	if err != nil {
		return nil, nil, err
	}
	if raw, err := fsutil.ReadFile(path); err == nil {
		if len(raw) != 32 {
			return nil, nil, errors.New("некорректный файл ключа устройства")
		}
		priv, err := ecdh.X25519().NewPrivateKey(raw)
		if err != nil {
			return nil, nil, errors.New("некорректный ключ устройства")
		}
		return raw, priv.PublicKey().Bytes(), nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}

	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	raw := priv.Bytes()
	if err := fsutil.WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write(raw)
		return err
	}); err != nil {
		return nil, nil, err
	}
	return raw, priv.PublicKey().Bytes(), nil
}

// LoadDevicePrivateKey загружает существующий приватный ключ устройства и
// вычисляет соответствующий публичный ключ.
func LoadDevicePrivateKey() ([]byte, []byte, error) {
	path, err := devicePrivateKeyPath()
	if err != nil {
		return nil, nil, err
	}
	raw, err := fsutil.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, errors.New("сначала создайте файл-запрос на этом устройстве")
		}
		return nil, nil, err
	}
	if len(raw) != 32 {
		return nil, nil, errors.New("некорректный файл ключа устройства")
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return nil, nil, errors.New("некорректный ключ устройства")
	}
	return raw, priv.PublicKey().Bytes(), nil
}
