package grpcadapter

import (
	"crypto/tls"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/keepalive"
)

const maxMsgSize = 32 << 20

// Options — параметры gRPC-сервера.
type Options struct {
	// TLSCertFile и TLSKeyFile включают TLS 1.3, если заданы оба пути.
	TLSCertFile string
	TLSKeyFile  string
}

// NewServer создаёт gRPC-сервер с интерцепторами аутентификации, лимитом
// сообщений 32 МиБ и параметрами keepalive. TLS включается, когда заданы
// TLSCertFile и TLSKeyFile.
func NewServer(sessions SessionChecker, opts Options) (*grpc.Server, error) {
	interceptor := NewAuthInterceptor(sessions)
	serverOpts := []grpc.ServerOption{
		grpc.UnaryInterceptor(interceptor.Unary),
		grpc.StreamInterceptor(interceptor.Stream),
		grpc.MaxRecvMsgSize(maxMsgSize),
		grpc.MaxSendMsgSize(maxMsgSize),
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             15 * time.Second,
			PermitWithoutStream: true,
		}),
		grpc.KeepaliveParams(keepalive.ServerParameters{
			Time:    30 * time.Second,
			Timeout: 10 * time.Second,
		}),
	}

	if (opts.TLSCertFile == "") != (opts.TLSKeyFile == "") {
		return nil, fmt.Errorf("TLS-сертификат и ключ должны быть заданы вместе")
	}
	if opts.TLSCertFile != "" {
		cert, err := tls.LoadX509KeyPair(opts.TLSCertFile, opts.TLSKeyFile)
		if err != nil {
			return nil, fmt.Errorf("загрузка TLS-сертификата сервера: %w", err)
		}
		serverOpts = append(serverOpts, grpc.Creds(credentials.NewTLS(&tls.Config{
			MinVersion:   tls.VersionTLS13,
			Certificates: []tls.Certificate{cert},
		})))
	}

	return grpc.NewServer(serverOpts...), nil
}
