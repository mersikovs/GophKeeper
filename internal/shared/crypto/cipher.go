package crypto

import (
	"crypto/rand"
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
)

// ErrCiphertextTooShort возвращается Decrypt, если sealed короче размера nonce
// (24 байта для XChaCha20-Poly1305).
var ErrCiphertextTooShort = errors.New("шифротекст слишком короткий")

// Encrypt шифрует plaintext ключом key через XChaCha20-Poly1305 с AEAD.
//
// Ключ должен быть длиной 32 байта.
// Для каждого вызова генерируется случайный
// Используется EntryPayload, sync-envelope, symKey и т.д
// aad = nil нужен ли.
func Encrypt(key, plaintext, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}

	return aead.Seal(nonce, nonce, plaintext, aad), nil
}

// Decrypt расшифровывает данные, созданные Encrypt, и проверяет тег целостности.
//
// Ожидает формат nonce || ciphertext || tag, созданный с тем же 32-байтовым
// ключом и тем же aad. Если sealed короче 24 байт (размер nonce), возвращается
// ErrCiphertextTooShort. При неверном ключе, неверном aad или повреждённом
// шифротексте возвращается ошибка AEAD. Открытый текст возвращается только после
// успешной проверки тэга.
func Decrypt(key, sealed, aad []byte) ([]byte, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize() {
		return nil, ErrCiphertextTooShort
	}
	nonce, ciphertext := sealed[:aead.NonceSize()], sealed[aead.NonceSize():]
	return aead.Open(nil, nonce, ciphertext, aad)
}
