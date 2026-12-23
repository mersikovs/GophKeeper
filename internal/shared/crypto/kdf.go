package crypto

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"

	"golang.org/x/crypto/argon2"
)

// Параметры Argon2id для DeriveMasterKey.
const (
	// ArgonTime — число проходов Argon2id.
	ArgonTime = 3
	// ArgonMemory — объём памяти в КиБ (64 МиБ).
	ArgonMemory = 64 * 1024 // 64 MiB
	// ArgonThreads — число потоков.
	ArgonThreads = 4
	// KeyLen — длина производного ключа в байтах.
	KeyLen = 32
)

// DeriveMasterKey выводит 32-байтовый мастер-ключ из пароля и соли через Argon2id
// с параметрами ArgonTime, ArgonMemory и ArgonThreads.
func DeriveMasterKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, ArgonTime, ArgonMemory, ArgonThreads, KeyLen)
}

// DeriveKey выводит 32-байтовый ключ из мастер-ключа через HKDF-SHA256 с
// контекстом info: разные info дают разные ключи.
func DeriveKey(masterKey []byte, info string) ([]byte, error) {
	return hkdf.Key(sha256.New, masterKey, nil, info, KeyLen)
}

// NewSalt генерирует 16 случайных байт соли через crypto/rand.
func NewSalt() ([]byte, error) {
	salt := make([]byte, 16)
	_, err := rand.Read(salt)
	return salt, err
}
