package protocodec

import (
	"reflect"
	"testing"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
)

func TestCodecEntryPayloadRoundTrip(t *testing.T) {
	cases := []domain.EntryPayload{
		{Text: &domain.TextPayload{Value: "text"}},
		{Credentials: &domain.CredentialsPayload{Login: "alice", Password: "secret"}},
		{Card: &domain.CardPayload{Number: "1234", Expiry: "12/30", Cvv: "123", Holder: "Alice"}},
		{File: &domain.FilePayload{StoredPath: "path", OrigName: "doc.txt", Size: 5, MimeType: "text/plain"}},
	}
	codec := Codec{}
	for _, want := range cases {
		raw, err := codec.MarshalEntryPayload(want)
		if err != nil {
			t.Fatalf("MarshalEntryPayload: %v", err)
		}
		got, err := codec.UnmarshalEntryPayload(raw)
		if err != nil {
			t.Fatalf("UnmarshalEntryPayload: %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	}
}

func TestCodecSyncEnvelopeRoundTrip(t *testing.T) {
	want := domain.SyncEnvelope{
		Version:  1,
		Kind:     domain.KindText,
		Title:    "title",
		Metadata: map[string]string{"env": "prod"},
		Payload:  []byte("payload"),
	}
	codec := Codec{}
	raw, err := codec.MarshalSyncEnvelope(want)
	if err != nil {
		t.Fatalf("MarshalSyncEnvelope: %v", err)
	}
	got, err := codec.UnmarshalSyncEnvelope(raw)
	if err != nil {
		t.Fatalf("UnmarshalSyncEnvelope: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCodecTransferPayloadRoundTrip(t *testing.T) {
	want := domain.TransferPayload{
		Version:         2,
		Login:           "alice",
		KDFSalt:         "salt",
		ProtectedSymKey: "protected",
		ServerUserID:    55,
	}
	codec := Codec{}
	raw, err := codec.MarshalTransferPayload(want)
	if err != nil {
		t.Fatalf("MarshalTransferPayload: %v", err)
	}
	got, err := codec.UnmarshalTransferPayload(raw)
	if err != nil {
		t.Fatalf("UnmarshalTransferPayload: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
