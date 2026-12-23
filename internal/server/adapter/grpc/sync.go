package grpcadapter

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/server/app"
	"github.com/mersikovs/GophKeeper/internal/server/auth"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// SyncService — gRPC-адаптер синхронизации: принимает изменения и отдаёт
// серверные записи, состояние и подтверждения.
type SyncService struct {
	pb.UnimplementedSyncServiceServer
	sync *app.Sync
}

// NewSyncService создаёт gRPC-сервис синхронизации поверх app.Sync.
func NewSyncService(st app.SyncStore, meta app.BlobMetaStore, blobs app.BlobDeleter) *SyncService {
	return &SyncService{sync: app.NewSync(st, meta, blobs)}
}

// Push преобразует protobuf-изменения в domain.Change, передаёт их в
// app.Sync.Push и возвращает результат по каждой записи.
func (s *SyncService) Push(ctx context.Context, req *pb.PushRequest) (*pb.PushResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	changes := make([]domain.Change, 0, len(req.GetChanges()))
	for _, ch := range req.GetChanges() {
		changes = append(changes, domain.Change{
			RecordID:    ch.GetRecordId(),
			BaseVersion: ch.GetBaseVersion(),
			Ciphertext:  ch.GetCiphertext(),
			Deleted:     ch.GetDeleted(),
			BlobID:      ch.GetBlobId(),
			OpID:        ch.GetOpId(),
		})
	}
	results, err := s.sync.Push(ctx, userID, req.GetDeviceId(), changes)
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/Push", err)
	}
	out := make([]*pb.RecordResult, 0, len(results))
	for _, r := range results {
		out = append(out, &pb.RecordResult{
			RecordId:   r.RecordID,
			Accepted:   r.Accepted,
			Version:    r.Version,
			ChangeSeq:  r.ChangeSeq,
			Deleted:    r.Deleted,
			Ciphertext: r.Ciphertext,
			BlobId:     r.BlobID,
		})
	}
	return &pb.PushResponse{Results: out}, nil
}

// Pull запрашивает у app.Sync.Pull порцию записей после since_seq и возвращает
// их вместе со следующим курсором next_seq.
func (s *SyncService) Pull(ctx context.Context, req *pb.PullRequest) (*pb.PullResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	page, err := s.sync.Pull(ctx, userID, req.GetDeviceId(), req.GetSinceSeq(), int(req.GetLimit()))
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/Pull", err)
	}
	out := make([]*pb.SyncRecord, 0, len(page.Records))
	for _, r := range page.Records {
		out = append(out, &pb.SyncRecord{
			RecordId:   r.RecordID,
			Version:    r.Version,
			ChangeSeq:  r.ChangeSeq,
			Ciphertext: r.Ciphertext,
			Deleted:    r.Deleted,
			BlobId:     r.BlobID,
		})
	}
	return &pb.PullResponse{Records: out, NextSeq: page.NextSeq, HasMore: page.HasMore}, nil
}

// Ack подтверждает применённую последовательность изменений для устройства.
func (s *SyncService) Ack(ctx context.Context, req *pb.AckRequest) (*pb.AckResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	if err := s.sync.Ack(ctx, userID, req.GetDeviceId(), req.GetAppliedSeq()); err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/Ack", err)
	}
	return &pb.AckResponse{}, nil
}

// RevokeDevice отзывает устройство пользователя.
func (s *SyncService) RevokeDevice(ctx context.Context, req *pb.RevokeDeviceRequest) (*pb.RevokeDeviceResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	if err := s.sync.RevokeDevice(ctx, userID, req.GetDeviceId()); err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/RevokeDevice", err)
	}
	return &pb.RevokeDeviceResponse{}, nil
}

// ListDevices возвращает активные устройства пользователя.
func (s *SyncService) ListDevices(ctx context.Context, _ *pb.ListDevicesRequest) (*pb.ListDevicesResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	devices, err := s.sync.ListDevices(ctx, userID)
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/ListDevices", err)
	}
	out := make([]*pb.Device, 0, len(devices))
	for _, d := range devices {
		out = append(out, &pb.Device{
			DeviceId:       d.DeviceID,
			LastAppliedSeq: d.LastAppliedSeq,
			LastSeenAtUnix: d.LastSeenAt.Unix(),
		})
	}
	return &pb.ListDevicesResponse{Devices: out}, nil
}

// State возвращает статистику синхронизации пользователя для устройства.
func (s *SyncService) State(ctx context.Context, req *pb.SyncStateRequest) (*pb.SyncStateResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	active, total, latestSeq, changesSince, err := s.sync.State(ctx, userID, req.GetDeviceId(), req.GetSinceSeq())
	if err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.SyncService/State", err)
	}
	return &pb.SyncStateResponse{
		ServerActiveRecords: active,
		ServerTotalRecords:  total,
		LatestChangeSeq:     latestSeq,
		ChangesSince:        changesSince,
	}, nil
}
