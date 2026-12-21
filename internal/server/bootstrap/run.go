package bootstrap

import (
	"context"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	grpcadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/grpc"
	minio "github.com/mersikovs/GophKeeper/internal/server/adapter/minio"
	"github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
	"github.com/mersikovs/GophKeeper/internal/server/config"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
)

// Run запускает gRPC-сервер GophKeeper со всеми зависимостями и блокируется до
// отмены ctx или ошибки сервера.
func Run(ctx context.Context, cfg config.Config) error {
	slog.Info("starting GophKeeper server", "grpc_addr", cfg.GRPCAddr)

	st, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.PoolConfig{
		MaxConns:        cfg.DBMaxConns,
		MinConns:        cfg.DBMinConns,
		MaxConnLifetime: cfg.DBMaxConnLifetime,
		MaxConnIdleTime: cfg.DBMaxConnIdleTime,
	})
	if err != nil {
		slog.Error("failed to open database", "err", err)
		return err
	}
	defer st.Close()

	blobStore, err := minio.New(ctx, cfg.MinioEndpoint, cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioBucket, cfg.MinioUseSSL)
	if err != nil {
		slog.Error("failed to initialize blob storage", "err", err)
		return err
	}

	lis, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		slog.Error("failed to listen", "addr", cfg.GRPCAddr, "err", err)
		return err
	}
	defer func() {
		if err := lis.Close(); err != nil {
			slog.Warn("failed to close listener", "err", err)
		}
	}()

	grpcServer, err := grpcadapter.NewServer(st, grpcadapter.Options{
		TLSCertFile: cfg.TLSCert,
		TLSKeyFile:  cfg.TLSKey,
	})
	if err != nil {
		slog.Error("failed to create grpc server", "err", err)
		return err
	}

	opaqueKeys, err := opaqueconf.LoadOrCreateServerKeyMaterial(cfg.OpaqueKeyPath)
	if err != nil {
		slog.Error("failed to load OPAQUE server keys", "err", err)
		return err
	}
	authService, err := grpcadapter.NewAuthService(st, cfg.SessionTTL, opaqueKeys)
	if err != nil {
		slog.Error("failed to initialize OPAQUE auth", "err", err)
		return err
	}
	gcCtx, cancelGC := context.WithCancel(ctx)
	gcDone := startPendingLoginGC(gcCtx, authService)
	defer func() {
		cancelGC()
		<-gcDone
	}()
	pb.RegisterAuthServiceServer(grpcServer, authService)
	pb.RegisterPingServiceServer(grpcServer, grpcadapter.NewPingService())
	pb.RegisterSyncServiceServer(grpcServer, grpcadapter.NewSyncService(st, st, blobStore))
	pb.RegisterBlobServiceServer(grpcServer, grpcadapter.NewBlobService(st, blobStore))

	healthServer := health.NewServer()
	healthServer.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, healthServer)

	errCh := make(chan error, 1)
	go func() {
		errCh <- grpcServer.Serve(lis)
	}()

	select {
	case <-ctx.Done():
		slog.Info("shutting down server")
		healthServer.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		done := make(chan struct{})
		go func() {
			grpcServer.GracefulStop()
			close(done)
		}()
		timer := time.NewTimer(10 * time.Second)
		defer timer.Stop()
		select {
		case <-done:
		case <-timer.C:
			grpcServer.Stop()
			<-done
		}
		return nil
	case err := <-errCh:
		healthServer.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		grpcServer.Stop()
		if err != nil {
			slog.Error("grpc server failed", "err", err)
			return err
		}
		return nil
	}
}
