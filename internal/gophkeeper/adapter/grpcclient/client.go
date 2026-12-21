package grpcclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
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

// Options — параметры транспорта gRPC-клиента.
type Options struct {
	// TLS включает TLS 1.3 с проверкой сертификата сервера.
	TLS bool
	// CAFile — путь к PEM-сертификату CA для доверия. Пусто — системные корни.
	CAFile string
}

// New создаёт gRPC-клиент для addr с заданным транспортом (TLS или явный
// plaintext), лимитом сообщений 32 МиБ и keepalive-параметрами.
func New(addr string, opts Options) (*Client, error) {
	creds, err := transportCredentials(addr, opts)
	if err != nil {
		return nil, err
	}

	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(creds),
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

func transportCredentials(addr string, opts Options) (credentials.TransportCredentials, error) {
	if !opts.TLS {
		if opts.CAFile != "" {
			return nil, errors.New("CA-сертификат задан, но TLS отключён")
		}
		return insecure.NewCredentials(), nil
	}

	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("разбор адреса сервера %q: %w", addr, err)
	}

	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		ServerName: host,
	}
	if opts.CAFile != "" {
		pem, err := os.ReadFile(opts.CAFile)
		if err != nil {
			return nil, fmt.Errorf("не удалось прочитать CA-сертификат %q: %w", opts.CAFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("в файле %q нет PEM-сертификатов", opts.CAFile)
		}
		tlsCfg.RootCAs = pool
	}
	return credentials.NewTLS(tlsCfg), nil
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
