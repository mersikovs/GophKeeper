package grpcclient

import (
	"context"
	"time"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
)

const (
	serverMaxMsgSize       = 32 << 20
	serverKeepaliveTime    = 30 * time.Second
	serverKeepaliveTimeout = 10 * time.Second
)

type Client struct {
	conn *grpc.ClientConn
	auth pb.AuthServiceClient
	sync pb.SyncServiceClient
	blob pb.BlobServiceClient
	ping pb.PingServiceClient
}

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

func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) Ping(ctx context.Context) error {
	_, err := c.ping.Ping(ctx, &pb.PingRequest{})
	return err
}
