package fs

import "github.com/mersikovs/GophKeeper/internal/gophkeeper/app"

type DeviceRequestReader struct{}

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

type DeviceRequestWriter struct{}

func (DeviceRequestWriter) WriteDeviceRequest(path string) (string, error) {
	return WriteDeviceRequestFile(path)
}

type Devices struct {
	DeviceIDProvider
	DeviceRequestReader
	DeviceKeyLoader
	DeviceRequestWriter
}
