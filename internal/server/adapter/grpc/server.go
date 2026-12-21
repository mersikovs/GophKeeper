package grpcadapter

import (
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

const maxMsgSize = 32 << 20

// NewServer создаёт gRPC-сервер с интерцепторами аутентификации, лимитом
// сообщений 32 МиБ и параметрами keepalive.
func NewServer(sessions SessionChecker) *grpc.Server {
	interceptor := NewAuthInterceptor(sessions)
	return grpc.NewServer(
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
	)
}
