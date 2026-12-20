package fs

type DeviceKeyLoader struct{}

func (DeviceKeyLoader) LoadDevicePrivateKey() ([]byte, []byte, error) {
	return LoadDevicePrivateKey()
}
