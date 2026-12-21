package transfer

import (
	"crypto/ecdh"
	"crypto/hpke"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
)

var transferInfo = []byte("gophkeeper-device-transfer-v1")

// Fingerprint возвращает короткий отпечаток публичного ключа устройства
func Fingerprint(pub []byte) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

// Seal запечатывает payload для устройства-получателя и возвращает содержимое
// файла переноса.
//
// Функция создаёт HPKE-контекст для X25519-публичного ключа получателя с
// HKDF-SHA256 и ChaCha20-Poly1305, используя transferInfo как info. В AAD входят
// magic GKT1, длина и значение enc, а также fingerprint получателя: подмена
// заголовка или fingerprint приведёт к ошибке при Open.
//
// Используется при создании .gkt для другого устройства.
func Seal(payload, recipientPub []byte, recipientFingerprint string) ([]byte, error) {
	pubKey, err := ecdh.X25519().NewPublicKey(recipientPub)
	if err != nil {
		return nil, err
	}
	hpkePub, err := hpke.NewDHKEMPublicKey(pubKey)
	if err != nil {
		return nil, err
	}
	enc, sender, err := hpke.NewSender(hpkePub, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), transferInfo)
	if err != nil {
		return nil, err
	}
	aadBytes, err := aad(enc, recipientFingerprint)
	if err != nil {
		return nil, err
	}
	ciphertext, err := sender.Seal(aadBytes, payload)
	if err != nil {
		return nil, err
	}
	return buildFile(enc, recipientFingerprint, ciphertext)
}

// Open открывает файл переноса, созданный для локального устройства, и
// возвращает расшифрованный payload.
//
// Функция разбирает заголовок через parseFile. Ссверяет fingerprint получателя
// из заголовка с localFingerprint. Затем создаётся HPKE-получатель с
// X25519-приватным ключом privRaw, HKDF-SHA256 и ChaCha20-Poly1305,
// и шифротекст открывается с AAD из magic, длины и значения enc и fingerprint.
// Используется при имопрте.
func Open(rawFile, privRaw []byte, localFingerprint string) ([]byte, error) {
	parsed, err := parseFile(rawFile)
	if err != nil {
		return nil, err
	}
	if parsed.recipientFingerprint != localFingerprint {
		return nil, fmt.Errorf(
			"файл переноса создан для другого устройства: получатель %s, локальный ключ %s. Создайте новый .gkreq на этом устройстве и повторите экспорт",
			parsed.recipientFingerprint, localFingerprint,
		)
	}

	priv, err := ecdh.X25519().NewPrivateKey(privRaw)
	if err != nil {
		return nil, err
	}
	hpkePriv, err := hpke.NewDHKEMPrivateKey(priv)
	if err != nil {
		return nil, err
	}
	recipient, err := hpke.NewRecipient(parsed.enc, hpkePriv, hpke.HKDFSHA256(), hpke.ChaCha20Poly1305(), transferInfo)
	if err != nil {
		slog.Warn("hpke recipient init failed",
			"err", err,
			"local_fingerprint", localFingerprint,
			"file_fingerprint", parsed.recipientFingerprint,
		)
		return nil, errors.New("не удалось открыть файл переноса: повреждён заголовок или ключ не подходит")
	}
	aadBytes, err := aad(parsed.enc, localFingerprint)
	if err != nil {
		return nil, err
	}
	plain, err := recipient.Open(aadBytes, parsed.ciphertext)
	if err != nil {
		slog.Warn("hpke open failed",
			"err", err,
			"local_fingerprint", localFingerprint,
			"file_fingerprint", parsed.recipientFingerprint,
		)
		return nil, fmt.Errorf("файл переноса повреждён (локальный ключ %s): проверьте, что .gkt не изменялся при передаче", localFingerprint)
	}
	return plain, nil
}
