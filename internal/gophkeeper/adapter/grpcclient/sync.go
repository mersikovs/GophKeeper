package grpcclient

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

const pullLimit = 100

func authContext(ctx context.Context, token string) context.Context {
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)
}

func rpcError(err error) error {
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return errors.New("сервер недоступен")
	case codes.Unauthenticated:
		return errors.New("сервер отклонил токен")
	default:
		return err
	}
}

func pushError(err error) error {
	if status.Code(err) == codes.NotFound {
		return fmt.Errorf("%w: %w", domain.ErrRemoteBlobNotFound, err)
	}
	return rpcError(err)
}

// Push отправляет изменения на сервер с таймаутом 30 секунд и преобразует
// ответ в domain.PushResult
func (c *Client) Push(ctx context.Context, token, deviceID string, changes []domain.RecordChange) (domain.PushResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	req := &pb.PushRequest{
		Changes:  make([]*pb.RecordChange, len(changes)),
		DeviceId: deviceID,
	}
	for i, ch := range changes {
		req.Changes[i] = &pb.RecordChange{
			RecordId:    ch.RecordID,
			BaseVersion: ch.BaseVersion,
			Ciphertext:  ch.Ciphertext,
			Deleted:     ch.Deleted,
			BlobId:      ch.BlobID,
			OpId:        ch.OpID,
		}
	}
	resp, err := c.sync.Push(ctx, req)
	if err != nil {
		return domain.PushResult{}, pushError(err)
	}
	out := domain.PushResult{Results: make([]domain.RecordResult, len(resp.GetResults()))}
	for i, r := range resp.GetResults() {
		out.Results[i] = domain.RecordResult{
			RecordID:   r.GetRecordId(),
			Accepted:   r.GetAccepted(),
			Version:    r.GetVersion(),
			ChangeSeq:  r.GetChangeSeq(),
			Deleted:    r.GetDeleted(),
			Ciphertext: r.GetCiphertext(),
			BlobID:     r.GetBlobId(),
		}
	}
	return out, nil
}

// Pull запрашивает страницу записей после sinceSeq с лимитом pullLimit и
// таймаутом 30 секунд.
func (c *Client) Pull(ctx context.Context, token, deviceID string, sinceSeq int64) (domain.PullPage, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	resp, err := c.sync.Pull(ctx, &pb.PullRequest{
		SinceSeq: sinceSeq,
		Limit:    pullLimit,
		DeviceId: deviceID,
	})
	if err != nil {
		return domain.PullPage{}, rpcError(err)
	}
	out := domain.PullPage{
		Records: make([]domain.SyncRecord, len(resp.GetRecords())),
		NextSeq: resp.GetNextSeq(),
		HasMore: resp.GetHasMore(),
	}
	for i, r := range resp.GetRecords() {
		out.Records[i] = domain.SyncRecord{
			RecordID:   r.GetRecordId(),
			Version:    r.GetVersion(),
			ChangeSeq:  r.GetChangeSeq(),
			Ciphertext: r.GetCiphertext(),
			Deleted:    r.GetDeleted(),
			BlobID:     r.GetBlobId(),
		}
	}
	return out, nil
}

// Ack подтверждает применённую последовательность для устройства с таймаутом
// 15 секунд.
func (c *Client) Ack(ctx context.Context, token, deviceID string, appliedSeq int64) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	if _, err := c.sync.Ack(ctx, &pb.AckRequest{
		DeviceId:   deviceID,
		AppliedSeq: appliedSeq,
	}); err != nil {
		return rpcError(err)
	}
	return nil
}

// RevokeDevice отзывает устройство пользователя с таймаутом 10 секунд.
func (c *Client) RevokeDevice(ctx context.Context, token, deviceID string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	if _, err := c.sync.RevokeDevice(ctx, &pb.RevokeDeviceRequest{DeviceId: deviceID}); err != nil {
		return rpcError(err)
	}
	return nil
}

// ListDevices возвращает активные устройства пользователя с таймаутом 10 секунд.
func (c *Client) ListDevices(ctx context.Context, token string) ([]domain.Device, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	resp, err := c.sync.ListDevices(ctx, &pb.ListDevicesRequest{})
	if err != nil {
		return nil, rpcError(err)
	}
	out := make([]domain.Device, len(resp.GetDevices()))
	for i, d := range resp.GetDevices() {
		out[i] = domain.Device{
			DeviceID:       d.GetDeviceId(),
			LastAppliedSeq: d.GetLastAppliedSeq(),
			LastSeenAtUnix: d.GetLastSeenAtUnix(),
		}
	}
	return out, nil
}

// State возвращает статистику синхронизации устройства
func (c *Client) State(ctx context.Context, token, deviceID string, sinceSeq int64) (domain.SyncStateResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ctx = authContext(ctx, token)

	resp, err := c.sync.State(ctx, &pb.SyncStateRequest{
		SinceSeq: sinceSeq,
		DeviceId: deviceID,
	})
	if err != nil {
		return domain.SyncStateResponse{}, rpcError(err)
	}
	return domain.SyncStateResponse{
		ServerActiveRecords: resp.GetServerActiveRecords(),
		ServerTotalRecords:  resp.GetServerTotalRecords(),
		LatestChangeSeq:     resp.GetLatestChangeSeq(),
		ChangesSince:        resp.GetChangesSince(),
	}, nil
}
