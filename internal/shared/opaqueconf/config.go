// Package opaqueconf хранит общую конфигурацию протокола OPAQUE для клиента и
// сервера: идентификатор сервера, преобразование логина в идентификаторы
// OPAQUE и загрузку ключевого материала сервера.
package opaqueconf

import (
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"

	"github.com/bytemare/opaque"

	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

// ServerID — идентификатор OPAQUE-сервера, одинаковый у клиента и сервера.
var ServerID = []byte("gophkeeper-server")

// Configuration возвращает стандартную конфигурацию OPAQUE
func Configuration() *opaque.Configuration {
	return opaque.DefaultConfiguration()
}

// ClientID возвращает OPAQUE-идентификатор клиента — байты логина без
// нормализации.
func ClientID(login string) []byte {
	return []byte(login)
}

// CredentialID возвращает SHA-256 от "gophkeeper-credential:" + логин —
// псевдоним пользователя для OPAQUE
func CredentialID(login string) []byte {
	sum := sha256.Sum256([]byte("gophkeeper-credential:" + login))
	return sum[:]
}

// LoadOrCreateServerKeyMaterial читает ключевой материал OPAQUE из path или
// создаёт новый, если файла ещё нет.
func LoadOrCreateServerKeyMaterial(path string) (*opaque.ServerKeyMaterial, error) {
	conf := Configuration()
	if data, err := fsutil.ReadFile(path); err == nil {
		return conf.DecodeServerKeyMaterial(data)
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	seed := conf.GenerateOPRFSeed()
	privateKey, publicKey := conf.KeyGen()
	skm := &opaque.ServerKeyMaterial{
		Identity:       ServerID,
		PrivateKey:     privateKey,
		PublicKeyBytes: publicKey.Encode(),
		OPRFGlobalSeed: seed,
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	data := skm.Encode()
	if err := fsutil.WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}); err != nil {
		return nil, err
	}
	return skm, nil
}
