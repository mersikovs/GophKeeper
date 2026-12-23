package app

import (
	"fmt"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

// EncryptEntryPayload сериализует EntryPayload в protobuf и шифрует его
// симметричным ключом пользователя.
//
// В protobuf попадают все поля EntryPayload. Результат crypto.Encrypt содержит
// случайный nonce, шифротекст и тег целостности;
//
// Используется в клиентском сервисе записей.
func EncryptEntryPayload(codec Codec, payload domain.EntryPayload, symKey []byte) ([]byte, error) {
	raw, err := codec.MarshalEntryPayload(payload)
	if err != nil {
		return nil, err
	}
	return crypto.Encrypt(symKey, raw, nil)
}

// DecryptEntryPayload расшифровывает payload записи и разбирает его из protobuf.
//
// Шифротекстом считается поле e.Payload, ключ symKey передаёт вызывающий код.
//
// Используется в интерфейсе при просмотре, редактировании, копировании и
// восстановлении записи.
func DecryptEntryPayload(codec Codec, symKey []byte, e domain.Entry) (domain.EntryPayload, error) {
	plain, err := decryptEntry(symKey, e)
	if err != nil {
		return domain.EntryPayload{}, err
	}
	payload, err := codec.UnmarshalEntryPayload(plain)
	if err != nil {
		return domain.EntryPayload{}, fmt.Errorf("ошибка разбора данных записи: %w", err)
	}
	return payload, nil
}

func decryptEntry(symKey []byte, e domain.Entry) ([]byte, error) {
	plain, err := crypto.Decrypt(symKey, e.Payload, nil)
	if err != nil {
		return nil, fmt.Errorf("ошибка расшифровки: %w", err)
	}
	return plain, nil
}
