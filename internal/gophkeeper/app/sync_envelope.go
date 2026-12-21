package app

import (
	"errors"
	"fmt"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

const syncEnvelopeVersion = 1

// Conflict — конфликт версий записи: локальная запись и актуальное состояние
// этой же записи на сервере (версия, change_seq, признак удаления, шифротекст и
// blob_id).
type Conflict struct {
	SyncID           string
	Local            domain.Entry
	RemoteVersion    int64
	RemoteChangeSeq  int64
	RemoteDeleted    bool
	RemoteCiphertext []byte
	RemoteBlobID     string
}

// EncryptSyncEnvelope упаковывает запись пользователя в sync-envelope и шифрует
// его симметричным ключом.
//
// В конверт попадают только данные, нужные другому устройству.
//
// Используется при отправке изменений на сервер.
func EncryptSyncEnvelope(codec Codec, symKey []byte, e domain.Entry) ([]byte, error) {
	raw, err := codec.MarshalSyncEnvelope(domain.SyncEnvelope{
		Version:  syncEnvelopeVersion,
		Kind:     e.Kind,
		Title:    e.Title,
		Metadata: e.Metadata,
		Payload:  e.Payload,
	})
	if err != nil {
		return nil, err
	}
	return crypto.Encrypt(symKey, raw, nil)
}

// DecryptSyncEnvelope расшифровывает sync-envelope симметричным ключом и проверяет
// его версию.
//
// Сначала crypto.Decrypt снимает AEAD-шифрование; при неверном ключе или
// повреждённом шифротексте возвращается общее сообщение. Затем codec разбирает protobuf. Поддерживается только версия
// syncEnvelopeVersion, для другой версии возвращается ошибка с её номером.
// AAD не используется.
//
// Используется при получении записей с сервера в applyRemoteRecord: из конверта
// берутся kind, title, metadata и payload для сохранения в локальной базе.
func DecryptSyncEnvelope(codec Codec, symKey, ciphertext []byte) (domain.SyncEnvelope, error) {
	raw, err := crypto.Decrypt(symKey, ciphertext, nil)
	if err != nil {
		return domain.SyncEnvelope{}, errors.New("не удалось расшифровать запись с сервера")
	}
	envelope, err := codec.UnmarshalSyncEnvelope(raw)
	if err != nil {
		return domain.SyncEnvelope{}, errors.New("повреждён sync-envelope")
	}
	if envelope.Version != syncEnvelopeVersion {
		return domain.SyncEnvelope{}, fmt.Errorf("неподдерживаемая версия sync-envelope: %d", envelope.Version)
	}
	return envelope, nil
}
