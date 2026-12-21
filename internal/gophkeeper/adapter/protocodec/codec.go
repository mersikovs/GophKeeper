// Package protocodec реализует Codec через protobuf-сообщения gophkeeper.v1
package protocodec

import (
	"google.golang.org/protobuf/proto"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

// Codec сериализует доменные структуры клиента в protobuf и обратно.
type Codec struct{}

// MarshalEntryPayload кодирует EntryPayload в protobuf. Поддерживаются варианты
// Text, Credentials, Card и File
func (Codec) MarshalEntryPayload(payload domain.EntryPayload) ([]byte, error) {
	return proto.Marshal(entryPayloadToPB(payload))
}

// UnmarshalEntryPayload разбирает protobuf в EntryPayload.
func (Codec) UnmarshalEntryPayload(raw []byte) (domain.EntryPayload, error) {
	var payload pb.EntryPayload
	if err := proto.Unmarshal(raw, &payload); err != nil {
		return domain.EntryPayload{}, err
	}
	return entryPayloadFromPB(&payload), nil
}

// MarshalSyncEnvelope кодирует SyncEnvelope в protobuf-сообщение
func (Codec) MarshalSyncEnvelope(envelope domain.SyncEnvelope) ([]byte, error) {
	return proto.Marshal(&pb.SyncEnvelope{
		Version:  envelope.Version,
		Kind:     envelope.Kind,
		Title:    envelope.Title,
		Metadata: envelope.Metadata,
		Payload:  envelope.Payload,
	})
}

// UnmarshalSyncEnvelope разбирает protobuf-сообщение в domain.SyncEnvelope
func (Codec) UnmarshalSyncEnvelope(raw []byte) (domain.SyncEnvelope, error) {
	var envelope pb.SyncEnvelope
	if err := proto.Unmarshal(raw, &envelope); err != nil {
		return domain.SyncEnvelope{}, err
	}
	return domain.SyncEnvelope{
		Version:  envelope.GetVersion(),
		Kind:     envelope.GetKind(),
		Title:    envelope.GetTitle(),
		Metadata: envelope.GetMetadata(),
		Payload:  envelope.GetPayload(),
	}, nil
}

// MarshalTransferPayload кодирует TransferPayload в protobuf для файла переноса.
func (Codec) MarshalTransferPayload(payload domain.TransferPayload) ([]byte, error) {
	return proto.Marshal(&pb.TransferPayload{
		Version:         payload.Version,
		Login:           payload.Login,
		KdfSalt:         payload.KDFSalt,
		ProtectedSymKey: payload.ProtectedSymKey,
		ServerUserId:    payload.ServerUserID,
	})
}

// UnmarshalTransferPayload разбирает protobuf в TransferPayload.
func (Codec) UnmarshalTransferPayload(raw []byte) (domain.TransferPayload, error) {
	var payload pb.TransferPayload
	if err := proto.Unmarshal(raw, &payload); err != nil {
		return domain.TransferPayload{}, err
	}
	return domain.TransferPayload{
		Version:         payload.GetVersion(),
		Login:           payload.GetLogin(),
		KDFSalt:         payload.GetKdfSalt(),
		ProtectedSymKey: payload.GetProtectedSymKey(),
		ServerUserID:    payload.GetServerUserId(),
	}, nil
}

func entryPayloadToPB(p domain.EntryPayload) *pb.EntryPayload {
	out := &pb.EntryPayload{}
	switch {
	case p.Text != nil:
		out.Payload = &pb.EntryPayload_Text{Text: &pb.TextPayload{Value: p.Text.Value}}
	case p.Credentials != nil:
		out.Payload = &pb.EntryPayload_Credentials{Credentials: &pb.CredentialsPayload{
			Login: p.Credentials.Login, Password: p.Credentials.Password,
		}}
	case p.Card != nil:
		out.Payload = &pb.EntryPayload_Card{Card: &pb.CardPayload{
			Number: p.Card.Number, Expiry: p.Card.Expiry, Cvv: p.Card.Cvv, Holder: p.Card.Holder,
		}}
	case p.File != nil:
		out.Payload = &pb.EntryPayload_File{File: &pb.FilePayload{
			StoredPath: p.File.StoredPath, OrigName: p.File.OrigName, Size: p.File.Size, MimeType: p.File.MimeType,
		}}
	}
	return out
}

func entryPayloadFromPB(p *pb.EntryPayload) domain.EntryPayload {
	switch v := p.GetPayload().(type) {
	case *pb.EntryPayload_Text:
		return domain.EntryPayload{Text: &domain.TextPayload{Value: v.Text.GetValue()}}
	case *pb.EntryPayload_Credentials:
		return domain.EntryPayload{Credentials: &domain.CredentialsPayload{
			Login: v.Credentials.GetLogin(), Password: v.Credentials.GetPassword(),
		}}
	case *pb.EntryPayload_Card:
		return domain.EntryPayload{Card: &domain.CardPayload{
			Number: v.Card.GetNumber(), Expiry: v.Card.GetExpiry(), Cvv: v.Card.GetCvv(), Holder: v.Card.GetHolder(),
		}}
	case *pb.EntryPayload_File:
		return domain.EntryPayload{File: &domain.FilePayload{
			StoredPath: v.File.GetStoredPath(), OrigName: v.File.GetOrigName(), Size: v.File.GetSize(), MimeType: v.File.GetMimeType(),
		}}
	default:
		return domain.EntryPayload{}
	}
}
