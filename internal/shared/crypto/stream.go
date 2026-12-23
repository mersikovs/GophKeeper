package crypto

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"

	"golang.org/x/crypto/chacha20poly1305"
)

// ChunkSize — размер чанка открытого текста (1 МиБ) в EncryptStream и
// DecryptStream.
const ChunkSize = 1 << 20 // 1 MiB

var streamHeader = []byte{'G', 'K', 'S', 'T', 'R', 'M', '1', 0}

var (
	// ErrStreamTooShort возвращается DecryptStream, если входной поток оборвался
	// неожиданно: не хватило байт заголовка, длины чанка или данных самого чанка.
	ErrStreamTooShort = errors.New("поток слишком короткий")
	// ErrStreamCorrupt возвращается, если шифротекст, тег, длина чанка, порядок
	// чанков или финальный маркер повреждены либо ключ неверен.
	ErrStreamCorrupt = errors.New("поток повреждён")
	// ErrStreamIncomplete возвращается, если поток закончился на границе чанка без
	// финального маркера.
	ErrStreamIncomplete = errors.New("поток неполон")
	// ErrStreamInvalidHeader возвращается, если заголовок потока не совпадает с
	// ожидаемым.
	ErrStreamInvalidHeader = errors.New("некорректный заголовок потока")
	// ErrChunkTooLarge возвращается writeChunk, если размер чанка превышает
	// ChunkSize и не помещается в 32-битное поле длины.
	ErrChunkTooLarge = errors.New("чанк слишком большой")
)

func chunkAAD(index uint64, final bool) []byte {
	var aad [9]byte
	binary.BigEndian.PutUint64(aad[:8], index)
	if final {
		aad[8] = 1
	}
	return aad[:]
}

func writeChunk(w io.Writer, aead cipher.AEAD, plain []byte, aad []byte) error {
	n := len(plain)
	if n > ChunkSize {
		return ErrChunkTooLarge
	}
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(n))
	if _, err := w.Write(lenBuf[:]); err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	// nonce || ciphertext || tag
	out := aead.Seal(nonce, nonce, plain, aad)
	_, err := w.Write(out)
	return err
}

// EncryptStream читает данные из r, шифрует их чанками и записывает в w.
//
// Ключ должен быть длиной 32 байта (XChaCha20-Poly1305). Сначала пишется
// фиксированный 8-байтовый заголовок потока, затем чанки: 4-байтовая длина
// открытого текста, случайный 24-байтовый nonce, шифротекст и тег. В AAD чанка
// входят его номер и признак финальности, поэтому перестановка чанков или
// обрезание потока обнаруживаются при расшифровке. В конце пишется пустой
// финальный чанк, фиксирующий конец потока.
//
// Возвращает количество прочитанных и зашифрованных байт открытого текста (без
// заголовка, nonce, тегов и финального чанка). При ошибке чтения или записи
// возвращает уже обработанное количество и ошибку.
//
// Используется  для потокового шифрования файлов.
func EncryptStream(key []byte, r io.Reader, w io.Writer) (int64, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return 0, err
	}
	if _, err := w.Write(streamHeader); err != nil {
		return 0, err
	}

	buf := make([]byte, ChunkSize)
	var total int64
	var index uint64

	for {
		n, rerr := io.ReadFull(r, buf)
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return total, rerr
		}
		if n > 0 {
			if err := writeChunk(w, aead, buf[:n], chunkAAD(index, false)); err != nil {
				return total, err
			}
			total += int64(n)
			index++
		}
		if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
			break
		}
	}

	if err := writeChunk(w, aead, nil, chunkAAD(index, true)); err != nil {
		return total, err
	}
	return total, nil
}

// DecryptStream читает зашифрованные чанки из r, расшифровывает их и пишет
// открытый текст в w.
//
// Ожидает поток формата EncryptStream: заголовок, чанки и пустой финальный
// чанк. Для каждого чанка проверяются номер и AAD, а финальный чанк должен быть
// единственным чанком с нулевой длиной, после которого нет лишних данных.
// Расшифрованные байты записываются в w по мере обработки чанков; при ошибке
// уже записанная в w часть остаётся.
//
// Ошибки:
// ErrStreamInvalidHeader — неверный заголовок;
// ErrStreamTooShort — поток оборвался раньше времени;
// ErrStreamIncomplete — после чанков нет финального маркера;
// ErrStreamCorrupt — поврежденны длина, шифротекст или тег, неверный ключ,
// переставлены чанки или есть лишние данные.
//
// Используется в FileService.Restore для потоковой расшифровки файлов; Атомарно
func DecryptStream(key []byte, r io.Reader, w io.Writer) (int64, error) {
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return 0, err
	}

	header := make([]byte, len(streamHeader))
	if _, err := io.ReadFull(r, header); err != nil {
		return 0, ErrStreamTooShort
	}
	if !bytes.Equal(header, streamHeader) {
		return 0, ErrStreamInvalidHeader
	}

	nonceSize := aead.NonceSize()
	overhead := nonceSize + aead.Overhead() // nonce + tag
	chunkBuf := make([]byte, ChunkSize+overhead)
	var total int64
	var index uint64

	for {
		var lenBuf [4]byte
		if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
			if err == io.EOF {
				return total, ErrStreamIncomplete
			}
			if err == io.ErrUnexpectedEOF {
				return total, ErrStreamTooShort
			}
			return total, err
		}
		plainLen := binary.BigEndian.Uint32(lenBuf[:])
		if plainLen > ChunkSize {
			return total, ErrStreamCorrupt
		}

		recordLen := int(plainLen) + overhead
		if _, err := io.ReadFull(r, chunkBuf[:recordLen]); err != nil {
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				return total, ErrStreamTooShort
			}
			return total, err
		}

		nonce := chunkBuf[:nonceSize]
		ciphertext := chunkBuf[nonceSize:recordLen]

		if plainLen == 0 {
			plain, err := aead.Open(nil, nonce, ciphertext, chunkAAD(index, true))
			if err != nil || len(plain) != 0 {
				return total, ErrStreamCorrupt
			}
			var extra [1]byte
			if n, err := io.ReadFull(r, extra[:]); n > 0 || (err != nil && err != io.EOF) {
				return total, ErrStreamCorrupt
			}
			return total, nil
		}

		plain, err := aead.Open(nil, nonce, ciphertext, chunkAAD(index, false))
		if err != nil {
			return total, ErrStreamCorrupt
		}
		if _, werr := w.Write(plain); werr != nil {
			return total, werr
		}
		total += int64(len(plain))
		index++
	}
}
