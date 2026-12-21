package grpcclient

import (
	"context"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

const (
	serverMaxMsgSize       = 32 << 20
	serverKeepaliveTime    = 30 * time.Second
	serverKeepaliveTimeout = 10 * time.Second
)

// Client — gRPC-клиент сервера: объединяет сгенерированных клиентов
// AuthService, SyncService, BlobService и PingService поверх одного соединения.
type Client struct {
	conn *grpc.ClientConn
	auth pb.AuthServiceClient
	sync pb.SyncServiceClient
	blob pb.BlobServiceClient
	ping pb.PingServiceClient
}

// New создаёт gRPC-клиент для addr с небезопасным транспортом (без TLS, обдумать смогу ли заставить локально работать или трафиек) ,
// лимитом сообщений 32 МиБ и keepalive-параметрами
func New(addr string) (*Client, error) {
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallSendMsgSize(serverMaxMsgSize),
			grpc.MaxCallRecvMsgSize(serverMaxMsgSize),
		),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                serverKeepaliveTime,
			Timeout:             serverKeepaliveTimeout,
			PermitWithoutStream: true,
		}),
	)
	if err != nil {
		return nil, err
	}
	return &Client{
		conn: conn,
		auth: pb.NewAuthServiceClient(conn),
		sync: pb.NewSyncServiceClient(conn),
		blob: pb.NewBlobServiceClient(conn),
		ping: pb.NewPingServiceClient(conn),
	}, nil
}

// Close закрывает нижележащее gRPC-соединение.
func (c *Client) Close() error {
	return c.conn.Close()
}

// Ping проверяет доступность сервера вызовом PingService.Ping.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.ping.Ping(ctx, &pb.PingRequest{})
	return err
}
