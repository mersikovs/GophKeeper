package fs

// DeviceKeyLoader — адаптер app.DeviceKeyLoader поверх LoadDevicePrivateKey.
type DeviceKeyLoader struct{}

// LoadDevicePrivateKey загружает приватный и публичный ключи устройства.
func (DeviceKeyLoader) LoadDevicePrivateKey() ([]byte, []byte, error) {
	return LoadDevicePrivateKey()
}
