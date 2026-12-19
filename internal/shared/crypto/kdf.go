package crypto

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"

	"golang.org/x/crypto/argon2"
)

const (
	ArgonTime    = 3
	ArgonMemory  = 64 * 1024 // 64 MiB
	ArgonThreads = 4
	KeyLen       = 32
)

func DeriveMasterKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, ArgonTime, ArgonMemory, ArgonThreads, KeyLen)
}

// DeriveKey использует стандартный crypto/hkdf Go 1.27
func DeriveKey(masterKey []byte, info string) ([]byte, error) {
	return hkdf.Key(sha256.New, masterKey, nil, info, KeyLen)
}

func NewSalt() ([]byte, error) {
	salt := make([]byte, 16)
	_, err := rand.Read(salt)
	return salt, err
}
