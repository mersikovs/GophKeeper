package transfer

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestAppendEncLen(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		prefix := []byte("GKT1")
		enc := []byte{1, 2, 3}

		got, err := appendEncLen(append([]byte(nil), prefix...), enc)
		if err != nil {
			t.Fatalf("appendEncLen: %v", err)
		}
		if !bytes.HasPrefix(got, prefix) {
			t.Fatalf("appendEncLen lost prefix: %x", got)
		}
		//nolint:gosec // тест намеренно искажает
		if n := binary.BigEndian.Uint16(got[len(prefix):]); n != uint16(len(enc)) {
			t.Fatalf("encoded length = %d, want %d", n, len(enc))
		}
	})

	tests := []struct {
		name string
		enc  []byte
	}{
		{name: "empty", enc: nil},
		{name: "too large", enc: make([]byte, maxEncLen+1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := appendEncLen(nil, tt.enc)
			if err == nil {
				t.Fatal("expected appendEncLen error")
			}
			if got != nil {
				t.Fatalf("appendEncLen = %x, want nil", got)
			}
		})
	}
}
