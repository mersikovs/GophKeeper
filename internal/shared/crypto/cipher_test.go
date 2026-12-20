package crypto

import (
	"bytes"
	"errors"
	"testing"
)

func cipherTestKey(seed byte) []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = seed + byte(i)
	}
	return key
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	key := cipherTestKey(1)

	tests := []struct {
		name      string
		plaintext []byte
		aad       []byte
	}{
		{
			name:      "round trip",
			plaintext: []byte("secret payload"),
			aad:       []byte("record-1"),
		},
		{
			name:      "nil aad",
			plaintext: []byte("secret payload"),
			aad:       nil,
		},
		{
			name:      "empty plaintext",
			plaintext: []byte{},
			aad:       []byte("record-1"),
		},
		{
			name:      "nil plaintext",
			plaintext: nil,
			aad:       nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sealed, err := Encrypt(key, tt.plaintext, tt.aad)
			if err != nil {
				t.Fatalf("Encrypt: %v", err)
			}
			if len(sealed) == 0 {
				t.Fatal("ciphertext is empty")
			}

			again, err := Encrypt(key, tt.plaintext, tt.aad)
			if err != nil {
				t.Fatalf("Encrypt second call: %v", err)
			}
			if bytes.Equal(sealed, again) {
				t.Fatal("two encryptions should produce different ciphertexts because of random nonce")
			}

			got, err := Decrypt(key, sealed, tt.aad)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			if !bytes.Equal(got, tt.plaintext) {
				t.Fatalf("plaintext = %q, want %q", got, tt.plaintext)
			}
		})
	}
}

func TestEncryptDecryptErrors(t *testing.T) {
	key := cipherTestKey(1)
	otherKey := cipherTestKey(2)
	plaintext := []byte("secret payload")
	aad := []byte("aad-context")

	sealed, err := Encrypt(key, plaintext, aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	tamper := func(fn func([]byte) []byte) []byte {
		data := append([]byte(nil), sealed...)
		return fn(data)
	}

	tests := []struct {
		name       string
		encrypt    bool
		key        []byte
		sealed     []byte
		decryptAAD []byte
		wantErr    error
	}{
		{
			name:       "wrong key",
			key:        otherKey,
			sealed:     sealed,
			decryptAAD: aad,
		},
		{
			name:       "wrong aad",
			key:        key,
			sealed:     sealed,
			decryptAAD: []byte("other-aad"),
		},
		{
			name:       "missing aad",
			key:        key,
			sealed:     sealed,
			decryptAAD: nil,
		},
		{
			name: "corrupted ciphertext",
			key:  key,
			sealed: tamper(func(data []byte) []byte {
				data[len(data)-17] ^= 0xff
				return data
			}),
			decryptAAD: aad,
		},
		{
			name: "corrupted tag",
			key:  key,
			sealed: tamper(func(data []byte) []byte {
				data[len(data)-1] ^= 0xff
				return data
			}),
			decryptAAD: aad,
		},
		{
			name:       "too short ciphertext",
			key:        key,
			sealed:     []byte{1, 2, 3},
			decryptAAD: aad,
			wantErr:    ErrCiphertextTooShort,
		},
		{
			name:       "empty ciphertext",
			key:        key,
			sealed:     []byte{},
			decryptAAD: aad,
			wantErr:    ErrCiphertextTooShort,
		},
		{
			name:    "encrypt key too short",
			encrypt: true,
			key:     make([]byte, 16),
		},
		{
			name:    "encrypt key too long",
			encrypt: true,
			key:     make([]byte, 33),
		},
		{
			name:       "decrypt key too short",
			key:        make([]byte, 16),
			sealed:     sealed,
			decryptAAD: aad,
		},
		{
			name:       "decrypt key too long",
			key:        make([]byte, 33),
			sealed:     sealed,
			decryptAAD: aad,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []byte
			if tt.encrypt {
				got, err = Encrypt(tt.key, plaintext, aad)
			} else {
				got, err = Decrypt(tt.key, tt.sealed, tt.decryptAAD)
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			}
			if got != nil {
				t.Fatalf("result = %x, want nil", got)
			}
		})
	}
}
