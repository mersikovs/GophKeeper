package transfer

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	fingerprintLen = 16
	maxEncLen      = 0xffff
)

var magic = []byte("GKT1")

func appendEncLen(dst, enc []byte) ([]byte, error) {
	n := len(enc)
	if n == 0 || n > maxEncLen {
		return nil, errors.New("некорректная длина зашифрованного ключа")
	}
	return binary.BigEndian.AppendUint16(dst, uint16(n)), nil
}

func aad(enc []byte, recipientFingerprint string) ([]byte, error) {
	aad := make([]byte, 0, len(magic)+2+len(enc)+len(recipientFingerprint))
	aad = append(aad, magic...)
	aad, err := appendEncLen(aad, enc)
	if err != nil {
		return nil, err
	}
	aad = append(aad, enc...)
	aad = append(aad, []byte(recipientFingerprint)...)
	return aad, nil
}

type parsedFile struct {
	recipientFingerprint string
	enc                  []byte
	ciphertext           []byte
}

func buildFile(enc []byte, recipientFingerprint string, ciphertext []byte) ([]byte, error) {
	if len(recipientFingerprint) != fingerprintLen {
		return nil, errors.New("некорректный fingerprint получателя")
	}
	fileData := make([]byte, 0, len(magic)+2+fingerprintLen+len(enc)+len(ciphertext))
	fileData = append(fileData, magic...)
	fileData, err := appendEncLen(fileData, enc)
	if err != nil {
		return nil, err
	}
	fileData = append(fileData, []byte(recipientFingerprint)...)
	fileData = append(fileData, enc...)
	fileData = append(fileData, ciphertext...)
	return fileData, nil
}

func parseFile(raw []byte) (*parsedFile, error) {
	headerLen := len(magic) + 2 + fingerprintLen
	if !bytes.HasPrefix(raw, magic) {
		return nil, errors.New("некорректный файл переноса: ожидается файл .gkt")
	}
	if len(raw) < headerLen {
		return nil, errors.New("повреждён заголовок файла переноса")
	}
	encLen := int(binary.BigEndian.Uint16(raw[4:6]))
	if encLen <= 0 || headerLen+encLen > len(raw) {
		return nil, errors.New("повреждён заголовок файла переноса")
	}
	return &parsedFile{
		recipientFingerprint: string(raw[6:headerLen]),
		enc:                  raw[headerLen : headerLen+encLen],
		ciphertext:           raw[headerLen+encLen:],
	}, nil
}
