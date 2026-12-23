package app

import (
	"bytes"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/shared/crypto"
)

func TestProtectSymKey(t *testing.T) {
	tests := []struct {
		name     string
		password string
		symKey   []byte
	}{
		{
			name:     "ascii password",
			password: "secret",
			symKey:   bytes.Repeat([]byte{0x01}, 32),
		},
		{
			name:     "empty password",
			password: "",
			symKey:   bytes.Repeat([]byte{0x02}, 32),
		},
		{
			name:     "unicode password",
			password: "пароль-🔐", // #nosec G101 -- тестовые данные, не секреты
			symKey:   bytes.Repeat([]byte{0x03}, 32),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			salt, protected, err := ProtectSymKey(tt.password, tt.symKey)
			if err != nil {
				t.Fatalf("ProtectSymKey: %v", err)
			}
			if len(salt) != 16 {
				t.Fatalf("salt len = %d, want 16", len(salt))
			}
			if len(protected) == 0 {
				t.Fatal("protected symKey is empty")
			}

			masterKey := crypto.DeriveMasterKey(tt.password, salt)
			stretchedKey, err := crypto.DeriveKey(masterKey, "user-sym-key")
			if err != nil {
				t.Fatalf("DeriveKey: %v", err)
			}
			got, err := crypto.Decrypt(stretchedKey, protected, nil)
			if err != nil {
				t.Fatalf("Decrypt: %v", err)
			}
			if !bytes.Equal(got, tt.symKey) {
				t.Fatal("decrypted symKey does not match original")
			}

			unlocked, err := UnlockSymKey(
				tt.password,
				base64.StdEncoding.EncodeToString(salt),
				base64.StdEncoding.EncodeToString(protected),
			)
			if err != nil {
				t.Fatalf("UnlockSymKey: %v", err)
			}
			if !bytes.Equal(unlocked, tt.symKey) {
				t.Fatal("unlocked symKey does not match original")
			}

			salt2, protected2, err := ProtectSymKey(tt.password, tt.symKey)
			if err != nil {
				t.Fatalf("ProtectSymKey second call: %v", err)
			}
			if bytes.Equal(salt, salt2) || bytes.Equal(protected, protected2) {
				t.Fatal("salt and protected key should differ between calls")
			}
		})
	}
}

func TestUnlockSymKey(t *testing.T) {
	const password = "secret"
	symKey := bytes.Repeat([]byte{0x42}, 32)

	salt, protected, err := ProtectSymKey(password, symKey)
	if err != nil {
		t.Fatalf("ProtectSymKey: %v", err)
	}
	saltB64 := base64.StdEncoding.EncodeToString(salt)
	protectedB64 := base64.StdEncoding.EncodeToString(protected)

	tampered := append([]byte(nil), protected...)
	tampered[0] ^= 0xff

	tests := []struct {
		name         string
		password     string
		saltB64      string
		protectedB64 string
		want         []byte
		wantErr      error
		wantAnyErr   bool
	}{
		{
			name:         "valid",
			password:     password,
			saltB64:      saltB64,
			protectedB64: protectedB64,
			want:         symKey,
		},
		{
			name:         "wrong password",
			password:     "wrong",
			saltB64:      saltB64,
			protectedB64: protectedB64,
			wantErr:      errInvalidMasterPassword,
		},
		{
			name:         "invalid salt base64",
			password:     password,
			saltB64:      "not-base64!",
			protectedB64: protectedB64,
			wantAnyErr:   true,
		},
		{
			name:         "invalid protected key base64",
			password:     password,
			saltB64:      saltB64,
			protectedB64: "not-base64!",
			wantAnyErr:   true,
		},
		{
			name:         "tampered protected key",
			password:     password,
			saltB64:      saltB64,
			protectedB64: base64.StdEncoding.EncodeToString(tampered),
			wantErr:      errInvalidMasterPassword,
		},
		{
			name:         "too short protected key",
			password:     password,
			saltB64:      saltB64,
			protectedB64: base64.StdEncoding.EncodeToString([]byte{1, 2, 3}),
			wantErr:      errInvalidMasterPassword,
		},
		{
			name:         "empty protected key",
			password:     password,
			saltB64:      saltB64,
			protectedB64: "",
			wantErr:      errInvalidMasterPassword,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := UnlockSymKey(tt.password, tt.saltB64, tt.protectedB64)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("UnlockSymKey error = %v, want %v", err, tt.wantErr)
				}
				if got != nil {
					t.Fatalf("UnlockSymKey key = %x, want nil", got)
				}
				return
			}
			if tt.wantAnyErr {
				if err == nil {
					t.Fatal("UnlockSymKey expected an error")
				}
				if got != nil {
					t.Fatalf("UnlockSymKey key = %x, want nil", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("UnlockSymKey: %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Fatalf("UnlockSymKey key = %x, want %x", got, tt.want)
			}
		})
	}
}
