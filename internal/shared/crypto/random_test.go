package crypto

import (
	"encoding/hex"
	"testing"
)

func TestRandomHex(t *testing.T) {
	got, err := RandomHex(16)
	if err != nil {
		t.Fatalf("RandomHex: %v", err)
	}
	if len(got) != 32 {
		t.Fatalf("len = %d, want 32", len(got))
	}
	if _, err := hex.DecodeString(got); err != nil {
		t.Fatalf("not hex: %v", err)
	}

	other, err := RandomHex(16)
	if err != nil {
		t.Fatalf("RandomHex: %v", err)
	}
	if got == other {
		t.Fatal("two calls returned the same value")
	}
}
