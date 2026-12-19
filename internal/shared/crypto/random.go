package crypto

import (
	"crypto/rand"
	"encoding/hex"
)

// RandomHex возвращает nBytes случайных байт в hex-кодировке.
func RandomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
