package grpcadapter

import (
	"context"
	"time"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

// PingService — gRPC-сервис проверки доступност и сервера.
type PingService struct {
	pb.UnimplementedPingServiceServer
}

// NewPingService создаёт PingService.
func NewPingService() *PingService {
	return &PingService{}
}

// Ping возвращает статус "ok" и текущее серверное время в Unix-секундах.
func (s *PingService) Ping(context.Context, *pb.PingRequest) (*pb.PingResponse, error) {
	return &pb.PingResponse{
		Status:         "ok",
		ServerTimeUnix: time.Now().Unix(),
	}, nil
}
