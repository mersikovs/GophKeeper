package app

import (
	"errors"
	"fmt"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

const (
	syncEnvelopeVersion   = 1
	syncEnvelopeAADPrefix = "gk:sync-envelope:v1\x00"
)

// syncEnvelopeAAD формирует additional authenticated data для шифротекста
// sync-envelope, привязанное к идентификатору записи.
func syncEnvelopeAAD(recordID string) []byte {
	aad := make([]byte, 0, len(syncEnvelopeAADPrefix)+len(recordID))
	aad = append(aad, syncEnvelopeAADPrefix...)
	return append(aad, recordID...)
}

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
// В конверт попадают только данные, нужные другому устройству. Шифротекст
// привязан к e.SyncID через AAD: конверт одной записи не расшифруется под
// идентификатором другой.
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
	return crypto.Encrypt(symKey, raw, syncEnvelopeAAD(e.SyncID))
}

// DecryptSyncEnvelope расшифровывает sync-envelope симметричным ключом и проверяет
// его версию.
//
// Сначала crypto.Decrypt снимает AEAD-шифрование с AAD, привязанным к recordID;
// при неверном ключе, несовпадении recordID или повреждённом шифротексте
// возвращается общее сообщение. Затем codec разбирает protobuf. Поддерживается
// только версия syncEnvelopeVersion, для другой версии возвращается ошибка с её
// номером.
//
// Используется при получении записей с сервера в applyRemoteRecord: из конверта
// берутся kind, title, metadata и payload для сохранения в локальной базе.
func DecryptSyncEnvelope(codec Codec, symKey []byte, recordID string, ciphertext []byte) (domain.SyncEnvelope, error) {
	raw, err := crypto.Decrypt(symKey, ciphertext, syncEnvelopeAAD(recordID))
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
