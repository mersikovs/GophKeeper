package app

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

type failingEntryPayloadCodec struct {
	testCodecImpl
	err error
}

func (c failingEntryPayloadCodec) MarshalEntryPayload(domain.EntryPayload) ([]byte, error) {
	return nil, c.err
}

func TestEncryptEntryPayload(t *testing.T) {
	codec := testCodec()
	symKey := testSymKey()
	marshalErr := errors.New("marshal failed")

	tests := []struct {
		name       string
		codec      Codec
		payload    domain.EntryPayload
		symKey     []byte
		wantErr    error
		wantAnyErr bool
	}{
		{
			name:    "text payload",
			codec:   codec,
			payload: domain.EntryPayload{Text: &domain.TextPayload{Value: "secret-data"}},
			symKey:  symKey,
		},
		{
			name:  "credentials payload",
			codec: codec,
			payload: domain.EntryPayload{
				Credentials: &domain.CredentialsPayload{Login: "alice", Password: "p@ss"},
			},
			symKey: symKey,
		},
		{
			name:  "card payload",
			codec: codec,
			payload: domain.EntryPayload{
				Card: &domain.CardPayload{
					Number: "4111111111111111",
					Expiry: "12/30",
					Cvv:    "123",
					Holder: "ALICE",
				},
			},
			symKey: symKey,
		},
		{
			name:  "file payload",
			codec: codec,
			payload: domain.EntryPayload{
				File: &domain.FilePayload{
					StoredPath: "/tmp/file.bin",
					OrigName:   "file.bin",
					Size:       1024,
					MimeType:   "application/octet-stream",
				},
			},
			symKey: symKey,
		},
		{
			name:    "empty payload",
			codec:   codec,
			payload: domain.EntryPayload{},
			symKey:  symKey,
		},
		{
			name:    "marshal error",
			codec:   failingEntryPayloadCodec{err: marshalErr},
			payload: domain.EntryPayload{Text: &domain.TextPayload{Value: "secret-data"}},
			symKey:  symKey,
			wantErr: marshalErr,
		},
		{
			name:       "nil key",
			codec:      codec,
			payload:    domain.EntryPayload{Text: &domain.TextPayload{Value: "secret-data"}},
			symKey:     nil,
			wantAnyErr: true,
		},
		{
			name:       "short key",
			codec:      codec,
			payload:    domain.EntryPayload{Text: &domain.TextPayload{Value: "secret-data"}},
			symKey:     make([]byte, 16),
			wantAnyErr: true,
		},
		{
			name:       "long key",
			codec:      codec,
			payload:    domain.EntryPayload{Text: &domain.TextPayload{Value: "secret-data"}},
			symKey:     make([]byte, 33),
			wantAnyErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EncryptEntryPayload(tt.codec, tt.payload, tt.symKey)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				if got != nil {
					t.Fatalf("ciphertext = %x, want nil", got)
				}
				return
			}
			if tt.wantAnyErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				if got != nil {
					t.Fatalf("ciphertext = %x, want nil", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("EncryptEntryPayload: %v", err)
			}
			if len(got) == 0 {
				t.Fatal("ciphertext is empty")
			}

			plain, err := crypto.Decrypt(tt.symKey, got, nil)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			decoded, err := tt.codec.UnmarshalEntryPayload(plain)
			if err != nil {
				t.Fatalf("UnmarshalEntryPayload: %v", err)
			}
			if !reflect.DeepEqual(decoded, tt.payload) {
				t.Fatalf("payload = %+v, want %+v", decoded, tt.payload)
			}

			again, err := EncryptEntryPayload(tt.codec, tt.payload, tt.symKey)
			if err != nil {
				t.Fatalf("EncryptEntryPayload second call: %v", err)
			}
			if bytes.Equal(got, again) {
				t.Fatal("ciphertexts should differ because of random nonce")
			}
		})
	}
}

func TestDecryptEntryPayload(t *testing.T) {
	symKey := testSymKey()
	codec := testCodec()

	encrypt := func(payload domain.EntryPayload) []byte {
		t.Helper()
		encrypted, err := EncryptEntryPayload(codec, payload, symKey)
		if err != nil {
			t.Fatalf("EncryptEntryPayload: %v", err)
		}
		return encrypted
	}

	textPayload := domain.EntryPayload{
		Text: &domain.TextPayload{Value: "secret-data"},
	}
	credentialsPayload := domain.EntryPayload{
		Credentials: &domain.CredentialsPayload{Login: "alice", Password: "p@ss"},
	}
	filePayload := domain.EntryPayload{
		File: &domain.FilePayload{
			StoredPath: "/tmp/file.bin",
			OrigName:   "file.bin",
			Size:       1024,
			MimeType:   "application/octet-stream",
		},
	}
	textEncrypted := encrypt(textPayload)
	credentialsEncrypted := encrypt(credentialsPayload)
	fileEncrypted := encrypt(filePayload)

	malformedPlaintext, err := crypto.Encrypt(symKey, []byte{0xff, 0xff, 0xff}, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	tests := []struct {
		name          string
		symKey        []byte
		payload       []byte
		want          domain.EntryPayload
		wantErrSubstr string
	}{
		{
			name:    "text payload",
			symKey:  symKey,
			payload: textEncrypted,
			want:    textPayload,
		},
		{
			name:    "credentials payload",
			symKey:  symKey,
			payload: credentialsEncrypted,
			want:    credentialsPayload,
		},
		{
			name:    "file payload",
			symKey:  symKey,
			payload: fileEncrypted,
			want:    filePayload,
		},
		{
			name:          "wrong key",
			symKey:        make([]byte, 32),
			payload:       textEncrypted,
			wantErrSubstr: "ошибка расшифровки:",
		},
		{
			name:          "corrupted ciphertext",
			symKey:        symKey,
			payload:       []byte("not-a-ciphertext"),
			wantErrSubstr: "ошибка расшифровки:",
		},
		{
			name:          "malformed protobuf",
			symKey:        symKey,
			payload:       malformedPlaintext,
			wantErrSubstr: "ошибка разбора данных записи:",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecryptEntryPayload(codec, tt.symKey, domain.Entry{Payload: tt.payload})
			if tt.wantErrSubstr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr) {
					t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
				}
				if !reflect.DeepEqual(got, domain.EntryPayload{}) {
					t.Fatalf("payload = %+v, want zero value", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("DecryptEntryPayload: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("payload = %+v, want %+v", got, tt.want)
			}
		})
	}
}
