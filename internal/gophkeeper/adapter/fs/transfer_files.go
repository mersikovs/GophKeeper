package fs

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/transfer"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

const transferRequestVersion = 1

// DeviceRequest — содержимое файла запроса устройства
type DeviceRequest struct {
	Version     int    `json:"version"`
	PublicKey   []byte `json:"public_key"`
	Fingerprint string `json:"fingerprint"`
}

// WriteDeviceRequestFile создаёт файл запроса устройства в path.
func WriteDeviceRequestFile(path string) (string, error) {
	_, pub, err := LoadOrCreateDeviceKey()
	if err != nil {
		return "", err
	}
	req := DeviceRequest{
		Version:     transferRequestVersion,
		PublicKey:   pub,
		Fingerprint: transfer.Fingerprint(pub),
	}
	raw, err := json.MarshalIndent(req, "", "  ")
	if err != nil {
		return "", err
	}
	if err := fsutil.WriteFileAtomic(path, 0600, func(w io.Writer) error {
		_, err := w.Write(raw)
		return err
	}); err != nil {
		return "", err
	}
	return req.Fingerprint, nil
}

// ReadDeviceRequestFile читает и проверяет файл запроса устройства
func ReadDeviceRequestFile(path string) (*DeviceRequest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var req DeviceRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, fmt.Errorf("повреждён файл запроса %s: %w", path, err)
	}
	if req.Version != transferRequestVersion {
		return nil, fmt.Errorf("неподдерживаемая версия файла запроса: %d", req.Version)
	}
	if len(req.PublicKey) != 32 {
		return nil, errors.New("некорректный публичный ключ в файле запроса")
	}
	if req.Fingerprint != transfer.Fingerprint(req.PublicKey) {
		return nil, errors.New("fingerprint файла запроса не совпадает")
	}
	return &req, nil
}
