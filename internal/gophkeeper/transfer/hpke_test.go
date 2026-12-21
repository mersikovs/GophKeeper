package transfer

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/binary"
	"strings"
	"testing"
)

func testDeviceKey(t *testing.T) ([]byte, []byte) {
	t.Helper()
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return priv.Bytes(), priv.PublicKey().Bytes()
}

func TestTransferFileRoundTrip(t *testing.T) {
	privRaw, pub := testDeviceKey(t)
	fp := Fingerprint(pub)
	payload := []byte("secret payload")

	fileData, err := Seal(payload, pub, fp)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !strings.HasPrefix(string(fileData), string(magic)) {
		t.Fatalf("expected magic %q, got %q", magic, fileData[:4])
	}
	got, err := Open(fileData, privRaw, fp)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("payload mismatch: got %q want %q", got, payload)
	}
}

func TestTransferFileWrongDevice(t *testing.T) {
	_, pub1 := testDeviceKey(t)
	fp1 := Fingerprint(pub1)
	priv2, pub2 := testDeviceKey(t)
	fp2 := Fingerprint(pub2)

	fileData, err := Seal([]byte("secret"), pub1, fp1)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	_, err = Open(fileData, priv2, fp2)
	if err == nil {
		t.Fatal("expected error for another device")
	}
	if !strings.Contains(err.Error(), "другого устройства") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestTransferFileTampered(t *testing.T) {
	privRaw, pub := testDeviceKey(t)
	fp := Fingerprint(pub)

	fileData, err := Seal([]byte("secret"), pub, fp)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	tampered := append([]byte(nil), fileData...)
	tampered[len(tampered)-1] ^= 0xff
	_, err = Open(tampered, privRaw, fp)
	if err == nil {
		t.Fatal("expected error for tampered file")
	}
	if !strings.Contains(err.Error(), "повреждён") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestSealErrors(t *testing.T) {
	_, pub := testDeviceKey(t)
	fp := Fingerprint(pub)

	tests := []struct {
		name          string
		pub           []byte
		fp            string
		wantErrSubstr string
	}{
		{
			name: "nil public key",
			pub:  nil,
			fp:   fp,
		},
		{
			name: "short public key",
			pub:  []byte{1, 2, 3},
			fp:   fp,
		},
		{
			name: "long public key",
			pub:  make([]byte, 33),
			fp:   fp,
		},
		{
			name:          "empty fingerprint",
			pub:           pub,
			fp:            "",
			wantErrSubstr: "некорректный fingerprint",
		},
		{
			name:          "short fingerprint",
			pub:           pub,
			fp:            "short",
			wantErrSubstr: "некорректный fingerprint",
		},
		{
			name:          "long fingerprint",
			pub:           pub,
			fp:            strings.Repeat("a", fingerprintLen+1),
			wantErrSubstr: "некорректный fingerprint",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := Seal([]byte("payload"), tt.pub, tt.fp)
			if err == nil {
				t.Fatal("expected Seal error")
			}
			if data != nil {
				t.Fatalf("Seal data = %x, want nil", data)
			}
			if tt.wantErrSubstr != "" && !strings.Contains(err.Error(), tt.wantErrSubstr) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
		})
	}
}

func TestOpenHeaderTampering(t *testing.T) {
	privRaw, pub := testDeviceKey(t)
	fp := Fingerprint(pub)
	sealed, err := Seal([]byte("secret"), pub, fp)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	tamperFingerprint := func(data []byte) []byte {
		data[6] ^= 0xff
		return data
	}
	tamperEncLen := func(delta int) func([]byte) []byte {
		return func(data []byte) []byte {
			length := binary.BigEndian.Uint16(data[4:6])
			//nolint:gosec // тест намеренно искажает поле длины
			binary.BigEndian.PutUint16(data[4:6], uint16(int(length)+delta))
			return data
		}
	}

	tests := []struct {
		name          string
		tamper        func([]byte) []byte
		localFP       func([]byte) string
		wantErrSubstr string
	}{
		{
			name:          "fingerprint with original local fingerprint",
			tamper:        tamperFingerprint,
			localFP:       func([]byte) string { return fp },
			wantErrSubstr: "другого устройства",
		},
		{
			name:          "fingerprint with tampered local fingerprint is caught by AAD",
			tamper:        tamperFingerprint,
			localFP:       func(data []byte) string { return string(data[6:22]) },
			wantErrSubstr: "повреждён",
		},
		{
			name:          "enc length incremented",
			tamper:        tamperEncLen(1),
			localFP:       func([]byte) string { return fp },
			wantErrSubstr: "повреждён",
		},
		{
			name:          "enc length decremented",
			tamper:        tamperEncLen(-1),
			localFP:       func([]byte) string { return fp },
			wantErrSubstr: "повреждён",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tampered := tt.tamper(append([]byte(nil), sealed...))
			_, err := Open(tampered, privRaw, tt.localFP(tampered))
			if err == nil || !strings.Contains(err.Error(), tt.wantErrSubstr) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
		})
	}
}

func TestOpenErrors(t *testing.T) {
	privRaw, pub := testDeviceKey(t)
	fp := Fingerprint(pub)
	sealed, err := Seal([]byte("secret"), pub, fp)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}

	shortHeader := append([]byte(nil), magic...)
	shortHeader = binary.BigEndian.AppendUint16(shortHeader, 32)

	zeroEncLen := append([]byte(nil), magic...)
	zeroEncLen = binary.BigEndian.AppendUint16(zeroEncLen, 0)
	zeroEncLen = append(zeroEncLen, make([]byte, fingerprintLen)...)

	tooLargeEncLen := append([]byte(nil), magic...)
	tooLargeEncLen = binary.BigEndian.AppendUint16(tooLargeEncLen, 100)
	tooLargeEncLen = append(tooLargeEncLen, make([]byte, fingerprintLen+5)...)

	tests := []struct {
		name          string
		rawFile       []byte
		privRaw       []byte
		localFP       string
		wantErrSubstr string
	}{
		{
			name:          "empty file",
			rawFile:       nil,
			privRaw:       privRaw,
			localFP:       fp,
			wantErrSubstr: "некорректный файл переноса",
		},
		{
			name:          "unknown magic",
			rawFile:       append([]byte("XXXX"), make([]byte, 40)...),
			privRaw:       privRaw,
			localFP:       fp,
			wantErrSubstr: "некорректный файл переноса",
		},
		{
			name:          "short header",
			rawFile:       shortHeader,
			privRaw:       privRaw,
			localFP:       fp,
			wantErrSubstr: "повреждён заголовок файла переноса",
		},
		{
			name:          "zero enc length",
			rawFile:       zeroEncLen,
			privRaw:       privRaw,
			localFP:       fp,
			wantErrSubstr: "повреждён заголовок файла переноса",
		},
		{
			name:          "enc length exceeds file",
			rawFile:       tooLargeEncLen,
			privRaw:       privRaw,
			localFP:       fp,
			wantErrSubstr: "повреждён заголовок файла переноса",
		},
		{
			name:    "nil private key",
			rawFile: sealed,
			privRaw: nil,
			localFP: fp,
		},
		{
			name:    "short private key",
			rawFile: sealed,
			privRaw: []byte{1, 2, 3},
			localFP: fp,
		},
		{
			name:    "long private key",
			rawFile: sealed,
			privRaw: make([]byte, 33),
			localFP: fp,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Open(tt.rawFile, tt.privRaw, tt.localFP)
			if err == nil {
				t.Fatal("expected Open error")
			}
			if got != nil {
				t.Fatalf("Open payload = %x, want nil", got)
			}
			if tt.wantErrSubstr != "" && !strings.Contains(err.Error(), tt.wantErrSubstr) {
				t.Fatalf("err = %v, want error containing %q", err, tt.wantErrSubstr)
			}
		})
	}
}
