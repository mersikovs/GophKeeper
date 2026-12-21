package crypto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"

	"golang.org/x/crypto/chacha20poly1305"
)

func TestEncryptDecryptStreamRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	plain := bytes.Repeat([]byte("gophkeeper"), 120_000)

	var enc bytes.Buffer
	n, err := EncryptStream(key, bytes.NewReader(plain), &enc)
	if err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}
	if n != int64(len(plain)) {
		t.Fatalf("EncryptStream wrote %d bytes, want %d", n, len(plain))
	}

	var dec bytes.Buffer
	n, err = DecryptStream(key, bytes.NewReader(enc.Bytes()), &dec)
	if err != nil {
		t.Fatalf("DecryptStream: %v", err)
	}
	if n != int64(len(plain)) || !bytes.Equal(dec.Bytes(), plain) {
		t.Fatalf("DecryptStream mismatch: n=%d, len=%d", n, dec.Len())
	}
}

func TestWriteChunkTooLarge(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		t.Fatalf("NewX: %v", err)
	}

	var out bytes.Buffer
	err = writeChunk(&out, aead, make([]byte, ChunkSize+1), chunkAAD(0, false))
	if !errors.Is(err, ErrChunkTooLarge) {
		t.Fatalf("writeChunk error = %v, want %v", err, ErrChunkTooLarge)
	}
	if out.Len() != 0 {
		t.Fatalf("writeChunk wrote %d bytes, want 0", out.Len())
	}
}

func TestEncryptStreamBoundaries(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	tests := []struct {
		name string
		size int
	}{
		{name: "empty input", size: 0},
		{name: "less than one chunk", size: 1024},
		{name: "exactly one chunk", size: ChunkSize},
		{name: "one chunk plus one byte", size: ChunkSize + 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plain := bytes.Repeat([]byte("a"), tt.size)
			var enc bytes.Buffer
			n, err := EncryptStream(key, bytes.NewReader(plain), &enc)
			if err != nil {
				t.Fatalf("EncryptStream: %v", err)
			}
			if n != int64(tt.size) {
				t.Fatalf("EncryptStream read = %d, want %d", n, tt.size)
			}

			var dec bytes.Buffer
			dn, err := DecryptStream(key, bytes.NewReader(enc.Bytes()), &dec)
			if err != nil {
				t.Fatalf("DecryptStream: %v", err)
			}
			if dn != int64(tt.size) || !bytes.Equal(dec.Bytes(), plain) {
				t.Fatalf("DecryptStream mismatch: read=%d, got=%d bytes", dn, dec.Len())
			}
		})
	}
}

type failingStreamReader struct {
	data []byte
	sent bool
	err  error
}

func (r *failingStreamReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, r.data), nil
	}
	return 0, r.err
}

func TestEncryptStreamReadError(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	readErr := errors.New("read failed")
	var out bytes.Buffer

	n, err := EncryptStream(key, &failingStreamReader{data: []byte("partial"), err: readErr}, &out)
	if !errors.Is(err, readErr) {
		t.Fatalf("EncryptStream err = %v, want %v", err, readErr)
	}
	if n != 0 {
		t.Fatalf("EncryptStream read = %d, want 0", n)
	}
}

type failingStreamWriter struct {
	remaining int
	err       error
}

func (w *failingStreamWriter) Write(p []byte) (int, error) {
	if len(p) > w.remaining {
		n := w.remaining
		if n < 0 {
			n = 0
		}
		w.remaining -= n
		return n, w.err
	}
	w.remaining -= len(p)
	return len(p), nil
}

func TestEncryptStreamWriteError(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	writeErr := errors.New("write failed")
	tests := []struct {
		name      string
		failAfter int
	}{
		{name: "header write", failAfter: 0},
		{name: "chunk length write", failAfter: len(streamHeader)},
		{name: "chunk data write", failAfter: len(streamHeader) + 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &failingStreamWriter{remaining: tt.failAfter, err: writeErr}
			n, err := EncryptStream(key, bytes.NewReader([]byte("payload")), w)
			if !errors.Is(err, writeErr) {
				t.Fatalf("EncryptStream err = %v, want %v", err, writeErr)
			}
			if n != 0 {
				t.Fatalf("EncryptStream read = %d, want 0", n)
			}
		})
	}
}

func TestEncryptStreamInvalidKey(t *testing.T) {
	tests := []struct {
		name string
		key  []byte
	}{
		{name: "nil key", key: nil},
		{name: "16-byte key", key: make([]byte, 16)},
		{name: "33-byte key", key: make([]byte, 33)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			n, err := EncryptStream(tt.key, bytes.NewReader([]byte("payload")), &out)
			if err == nil {
				t.Fatal("expected EncryptStream error")
			}
			if n != 0 {
				t.Fatalf("EncryptStream read = %d, want 0", n)
			}
			if out.Len() != 0 {
				t.Fatalf("output length = %d, want 0", out.Len())
			}
		})
	}
}

func TestDecryptStreamInvalidHeader(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	var enc bytes.Buffer
	if _, err := EncryptStream(key, bytes.NewReader([]byte("secret")), &enc); err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}

	raw := enc.Bytes()
	raw[0] ^= 0xff

	if _, err := DecryptStream(key, bytes.NewReader(raw), &bytes.Buffer{}); !errors.Is(err, ErrStreamInvalidHeader) {
		t.Fatalf("DecryptStream error = %v, want %v", err, ErrStreamInvalidHeader)
	}
}

func TestDecryptStreamEmptyPlaintext(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	var enc bytes.Buffer
	if _, err := EncryptStream(key, bytes.NewReader(nil), &enc); err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}

	var dec bytes.Buffer
	n, err := DecryptStream(key, bytes.NewReader(enc.Bytes()), &dec)
	if err != nil {
		t.Fatalf("DecryptStream: %v", err)
	}
	if n != 0 {
		t.Fatalf("DecryptStream read = %d, want 0", n)
	}
	if dec.Len() != 0 {
		t.Fatalf("DecryptStream wrote %d bytes, want 0", dec.Len())
	}
}

func TestDecryptStreamErrors(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	var enc bytes.Buffer
	if _, err := EncryptStream(key, bytes.NewReader([]byte("secret payload")), &enc); err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}
	raw := enc.Bytes()
	clone := func() []byte { return append([]byte(nil), raw...) }
	corrupt := clone()
	corrupt[len(corrupt)-1] ^= 0xff

	var multi bytes.Buffer
	if _, err := EncryptStream(key, bytes.NewReader(bytes.Repeat([]byte("a"), 2*ChunkSize)), &multi); err != nil {
		t.Fatalf("EncryptStream multi-chunk: %v", err)
	}
	multiRaw := multi.Bytes()
	chunkRecordLen := func(data []byte, start int) int {
		plainLen := int(binary.BigEndian.Uint32(data[start : start+4]))
		return 4 + plainLen + 24 + 16 // length prefix + nonce + ciphertext + tag
	}
	firstStart := len(streamHeader)
	firstEnd := firstStart + chunkRecordLen(multiRaw, firstStart)
	secondEnd := firstEnd + chunkRecordLen(multiRaw, firstEnd)
	swappedChunks := make([]byte, 0, len(multiRaw))
	swappedChunks = append(swappedChunks, multiRaw[:firstStart]...)
	swappedChunks = append(swappedChunks, multiRaw[firstEnd:secondEnd]...)
	swappedChunks = append(swappedChunks, multiRaw[firstStart:firstEnd]...)
	swappedChunks = append(swappedChunks, multiRaw[secondEnd:]...)

	tooLargeChunk := append([]byte(nil), streamHeader...)
	tooLargeChunk = binary.BigEndian.AppendUint32(tooLargeChunk, uint32(ChunkSize+1))

	tests := []struct {
		name string
		key  []byte
		data []byte
		want error
	}{
		{"empty stream", key, nil, ErrStreamTooShort},
		{"header without final chunk", key, raw[:len(streamHeader)], ErrStreamIncomplete},
		{"truncated", key, raw[:len(raw)-1], ErrStreamTooShort},
		{"corrupt byte", key, corrupt, ErrStreamCorrupt},
		{"trailing data", key, append(clone(), 0), ErrStreamCorrupt},
		{"wrong key", bytes.Repeat([]byte{8}, KeyLen), raw, ErrStreamCorrupt},
		{"swapped chunks", key, swappedChunks, ErrStreamCorrupt},
		{"chunk length too large", key, tooLargeChunk, ErrStreamCorrupt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := DecryptStream(tt.key, bytes.NewReader(tt.data), &bytes.Buffer{})
			if !errors.Is(err, tt.want) {
				t.Fatalf("DecryptStream error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestDecryptStreamWriteError(t *testing.T) {
	key := bytes.Repeat([]byte{7}, KeyLen)
	writeErr := errors.New("write failed")

	tests := []struct {
		name      string
		plaintext []byte
		failAfter int
		wantRead  int64
	}{
		{
			name:      "first chunk write",
			plaintext: []byte("secret payload"),
			failAfter: 0,
			wantRead:  0,
		},
		{
			name:      "second chunk write",
			plaintext: bytes.Repeat([]byte("a"), ChunkSize+10),
			failAfter: ChunkSize,
			wantRead:  ChunkSize,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var enc bytes.Buffer
			if _, err := EncryptStream(key, bytes.NewReader(tt.plaintext), &enc); err != nil {
				t.Fatalf("EncryptStream: %v", err)
			}
			w := &failingStreamWriter{remaining: tt.failAfter, err: writeErr}

			n, err := DecryptStream(key, bytes.NewReader(enc.Bytes()), w)
			if !errors.Is(err, writeErr) {
				t.Fatalf("DecryptStream err = %v, want %v", err, writeErr)
			}
			if n != tt.wantRead {
				t.Fatalf("DecryptStream read = %d, want %d", n, tt.wantRead)
			}
		})
	}
}

func TestDecryptStreamInvalidKey(t *testing.T) {
	validKey := bytes.Repeat([]byte{7}, KeyLen)
	var enc bytes.Buffer
	if _, err := EncryptStream(validKey, bytes.NewReader([]byte("payload")), &enc); err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}

	tests := []struct {
		name string
		key  []byte
	}{
		{name: "nil key", key: nil},
		{name: "16-byte key", key: make([]byte, 16)},
		{name: "33-byte key", key: make([]byte, 33)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			n, err := DecryptStream(tt.key, bytes.NewReader(enc.Bytes()), &out)
			if err == nil {
				t.Fatal("expected DecryptStream error")
			}
			if n != 0 {
				t.Fatalf("DecryptStream read = %d, want 0", n)
			}
			if out.Len() != 0 {
				t.Fatalf("output length = %d, want 0", out.Len())
			}
		})
	}
}
