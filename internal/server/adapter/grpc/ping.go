package grpcadapter

import (
	"context"
	"time"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

type PingService struct {
	pb.UnimplementedPingServiceServer
}

func NewPingService() *PingService {
	return &PingService{}
}

func (s *PingService) Ping(context.Context, *pb.PingRequest) (*pb.PingResponse, error) {
	return &pb.PingResponse{
		Status:         "ok",
		ServerTimeUnix: time.Now().Unix(),
	}, nil
}
