package app

import (
	"bytes"
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

func TestSyncEnvelopeRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		entry domain.Entry
	}{
		{
			name: "credentials with metadata",
			entry: domain.Entry{
				SyncID:   "rec-1",
				Kind:     domain.KindCredentials,
				Title:    "mail",
				Metadata: map[string]string{"env": "prod"},
				Payload:  []byte("encrypted-payload"),
			},
		},
		{
			name: "text without metadata and payload",
			entry: domain.Entry{
				SyncID: "rec-2",
				Kind:   domain.KindText,
				Title:  "note",
			},
		},
		{
			name: "unicode title and metadata",
			entry: domain.Entry{
				SyncID:   "rec-3",
				Kind:     domain.KindText,
				Title:    "заметка 🔐",
				Metadata: map[string]string{"язык": "русский", "empty": ""},
				Payload:  []byte("данные"),
			},
		},
		{
			name: "file with binary payload",
			entry: domain.Entry{
				SyncID:   "rec-4",
				Kind:     domain.KindFile,
				Title:    "archive.bin",
				Metadata: map[string]string{"mime": "application/octet-stream"},
				Payload:  []byte{0x00, 0xff, 0x10, 0x80},
			},
		},
	}

	symKey := testSymKey()
	codec := testCodec()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ciphertext, err := EncryptSyncEnvelope(codec, symKey, tt.entry)
			if err != nil {
				t.Fatalf("EncryptSyncEnvelope: %v", err)
			}
			env, err := DecryptSyncEnvelope(codec, symKey, tt.entry.SyncID, ciphertext)
			if err != nil {
				t.Fatalf("DecryptSyncEnvelope: %v", err)
			}
			if env.Version != syncEnvelopeVersion {
				t.Fatalf("version = %d, want %d", env.Version, syncEnvelopeVersion)
			}
			if env.Kind != tt.entry.Kind || env.Title != tt.entry.Title {
				t.Fatal("kind/title do not match")
			}
			if !maps.Equal(env.Metadata, tt.entry.Metadata) {
				t.Fatal("metadata does not match")
			}
			if !bytes.Equal(env.Payload, tt.entry.Payload) {
				t.Fatal("payload does not match")
			}
		})
	}
}

type failingSyncEnvelopeCodec struct {
	testCodecImpl
	err error
}

func (c failingSyncEnvelopeCodec) MarshalSyncEnvelope(domain.SyncEnvelope) ([]byte, error) {
	return nil, c.err
}

func TestEncryptSyncEnvelopeErrors(t *testing.T) {
	marshalErr := errors.New("marshal failed")
	tests := []struct {
		name       string
		codec      Codec
		symKey     []byte
		wantErr    error
		wantAnyErr bool
	}{
		{
			name:    "codec marshal error",
			codec:   failingSyncEnvelopeCodec{err: marshalErr},
			symKey:  testSymKey(),
			wantErr: marshalErr,
		},
		{
			name:       "nil key",
			codec:      testCodec(),
			symKey:     nil,
			wantAnyErr: true,
		},
		{
			name:       "short key",
			codec:      testCodec(),
			symKey:     make([]byte, 16),
			wantAnyErr: true,
		},
		{
			name:       "long key",
			codec:      testCodec(),
			symKey:     make([]byte, 33),
			wantAnyErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := EncryptSyncEnvelope(tt.codec, tt.symKey, domain.Entry{Kind: domain.KindText, Title: "note"})
			if got != nil {
				t.Fatalf("EncryptSyncEnvelope ciphertext = %x, want nil", got)
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("EncryptSyncEnvelope err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if tt.wantAnyErr && err == nil {
				t.Fatal("EncryptSyncEnvelope expected an error")
			}
		})
	}
}

func TestDecryptSyncEnvelopeErrors(t *testing.T) {
	symKey := testSymKey()
	codec := testCodec()
	const recordID = "rec-1"

	validCiphertext, err := EncryptSyncEnvelope(codec, symKey, domain.Entry{SyncID: recordID, Kind: domain.KindText})
	if err != nil {
		t.Fatalf("EncryptSyncEnvelope: %v", err)
	}
	unsupportedRaw, err := codec.MarshalSyncEnvelope(domain.SyncEnvelope{Version: 99, Kind: domain.KindText})
	if err != nil {
		t.Fatalf("MarshalSyncEnvelope: %v", err)
	}
	unsupportedVersionCiphertext, err := crypto.Encrypt(symKey, unsupportedRaw, syncEnvelopeAAD(recordID))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	malformedCiphertext, err := crypto.Encrypt(symKey, []byte{0xff, 0xff, 0xff}, syncEnvelopeAAD(recordID))
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	legacyRaw, err := codec.MarshalSyncEnvelope(domain.SyncEnvelope{Version: syncEnvelopeVersion, Kind: domain.KindText})
	if err != nil {
		t.Fatalf("MarshalSyncEnvelope: %v", err)
	}
	legacyCiphertext, err := crypto.Encrypt(symKey, legacyRaw, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	tests := []struct {
		name       string
		symKey     []byte
		recordID   string
		ciphertext []byte
		wantSubstr string
	}{
		{
			name:       "wrong key",
			symKey:     make([]byte, 32),
			recordID:   recordID,
			ciphertext: validCiphertext,
			wantSubstr: "не удалось расшифровать запись с сервера",
		},
		{
			name:       "wrong record id",
			symKey:     symKey,
			recordID:   "rec-2",
			ciphertext: validCiphertext,
			wantSubstr: "не удалось расшифровать запись с сервера",
		},
		{
			name:       "legacy envelope without aad",
			symKey:     symKey,
			recordID:   recordID,
			ciphertext: legacyCiphertext,
			wantSubstr: "не удалось расшифровать запись с сервера",
		},
		{
			name:       "corrupted ciphertext",
			symKey:     symKey,
			recordID:   recordID,
			ciphertext: []byte("not-a-ciphertext"),
			wantSubstr: "не удалось расшифровать запись с сервера",
		},
		{
			name:       "unsupported version",
			symKey:     symKey,
			recordID:   recordID,
			ciphertext: unsupportedVersionCiphertext,
			wantSubstr: "неподдерживаемая версия sync-envelope: 99",
		},
		{
			name:       "malformed protobuf",
			symKey:     symKey,
			recordID:   recordID,
			ciphertext: malformedCiphertext,
			wantSubstr: "повреждён sync-envelope",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecryptSyncEnvelope(codec, tt.symKey, tt.recordID, tt.ciphertext)
			if err == nil || !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantSubstr)
			}
			if got.Version != 0 || got.Kind != "" || got.Title != "" || got.Metadata != nil || len(got.Payload) != 0 {
				t.Fatalf("envelope = %+v, want zero value", got)
			}
		})
	}
}
