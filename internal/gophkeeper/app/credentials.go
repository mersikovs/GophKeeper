package app

import (
	"encoding/base64"
	"errors"

	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

var errInvalidMasterPassword = errors.New("неверный мастер-пароль")

// ProtectSymKey создаёт случайную соль и шифрует symKey мастер-паролем.
//
// Из пароля и соли через Argon2idd получается мастер-ключ, из него через HKDF —
// отдельный ключ для симметричного ключа пользователя, после чего symKey
// шифруется XChaCha20-Poly1305 (AEAD - с проверкой целосности).
// Сам мастер-пароль на диске не хранится и не проверяется
// отдельным хешем: корректность пароля подтверждается только успешной
// AEAD-расшифровкой protectedSymKey в UnlockSymKey.
//
// Используется при регистрации пользователя на клиенте
func ProtectSymKey(password string, symKey []byte) (salt, protectedSymKey []byte, err error) {
	salt, err = crypto.NewSalt()
	if err != nil {
		return nil, nil, err
	}
	masterKey := crypto.DeriveMasterKey(password, salt)
	stretchedKey, err := crypto.DeriveKey(masterKey, "user-sym-key")
	if err != nil {
		return nil, nil, err
	}
	protectedSymKey, err = crypto.Encrypt(stretchedKey, symKey, nil)
	if err != nil {
		return nil, nil, err
	}
	return salt, protectedSymKey, nil
}

// UnlockSymKey расшифровывает symKey по мастер-паролю и сохранённым salt/protectedSymKey.
//
// Соль и защищённый ключ ожидаются в base64 (StdEncoding). Ошибки декодирования
// base64 возвращаются как есть, а любая ошибка расшифровки — неверный пароль,
// повреждённый или слишком короткий шифротекст — превращается в
// errInvalidMasterPassword. Поэтому по этой ошибке нельзя отличить неверный
// пароль от повреждённых данных.
//
// Используется при входе на клиенте, а также при экспорте и импорте
// данных: для проверки пароля и восстановления symKey из локальной базы или
// transfer-файла.
func UnlockSymKey(password, saltB64, protectedSymKeyB64 string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(saltB64)
	if err != nil {
		return nil, err
	}
	protectedSymKey, err := base64.StdEncoding.DecodeString(protectedSymKeyB64)
	if err != nil {
		return nil, err
	}
	masterKey := crypto.DeriveMasterKey(password, salt)
	stretchedKey, err := crypto.DeriveKey(masterKey, "user-sym-key")
	if err != nil {
		return nil, err
	}
	symKey, err := crypto.Decrypt(stretchedKey, protectedSymKey, nil)
	if err != nil {
		return nil, errInvalidMasterPassword
	}
	return symKey, nil
}
