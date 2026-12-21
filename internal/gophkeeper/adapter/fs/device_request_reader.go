package fs

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/app"

// DeviceRequestReader — адаптер app.DeviceRequestReader, читающий файл запроса
// устройства (.gkreq) через ReadDeviceRequestFile.
type DeviceRequestReader struct{}

// ReadDeviceRequest читает файл запроса устройства и возвращает публичный ключ и
// fingerprint получателя в терминах app.DeviceRequest.
func (DeviceRequestReader) ReadDeviceRequest(path string) (*app.DeviceRequest, error) {
	req, err := ReadDeviceRequestFile(path)
	if err != nil {
		return nil, err
	}
	return &app.DeviceRequest{
		PublicKey:   req.PublicKey,
		Fingerprint: req.Fingerprint,
	}, nil
}

// DeviceRequestWriter — адаптер app.DeviceRequestWriter, создающий файл запроса
// устройства.
type DeviceRequestWriter struct{}

// WriteDeviceRequest создаёт .gkreq для текущего устройства в path и возвращает
// fingerprint его публичного ключа.
func (DeviceRequestWriter) WriteDeviceRequest(path string) (string, error) {
	return WriteDeviceRequestFile(path)
}

// Devices объединяет файловые адаптеры устройства (ID, чтение/запись .gkreq и
// загрузку ключа) в одну зависимость для UI и сервисов.
type Devices struct {
	DeviceIDProvider
	DeviceRequestReader
	DeviceKeyLoader
	DeviceRequestWriter
}
