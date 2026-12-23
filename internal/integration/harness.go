package integration

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/grpc"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	grpcadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/grpc"
	minioadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/minio"
	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
)

const (
	testDBName     = "gophkeeper_test"
	testDBUser     = "gophkeeper"
	testDBPassword = "gophkeeper_test_password"
	testBlobUser   = "gophkeeper"
	testBlobSecret = "gophkeeper_test_password"
	testBucket     = "gophkeeper-test-blobs"
)

// Stack — инфраструктура интеграционного теста: контейнеры PostgreSQL и
// RustFS (S3-совместимое blob-хранилище) и адаптеры Store и Blobs поверх них.
// Создаётся один раз через StartStack и закрывается в TestMain.
type Stack struct {
	pgContainer   *tcpostgres.PostgresContainer
	blobContainer tc.Container
	Store         *postgresadapter.Store
	Blobs         *minioadapter.Store
	BlobEndpoint  string
}

// GRPCServer — тестовый gRPC-сервер на 127.0.0.1 со случайным портом и
// временным каталогом ключей OPAQUE.
type GRPCServer struct {
	Addr   string
	server *grpc.Server
	lis    net.Listener
	keyDir string
}

// StartStack запускает контейнеры PostgreSQL и RustFS, открывает подключение к
// БД и создаёт адаптер объектного хранилища с тестовым bucket. Контекст
// ограничивает время запуска. При ошибке уже запущенные ресурсы закрываются,
// поэтому возвращённый Stack не требует закрытия.
// Используется в requireSuite для однократной подготовки общей тестовой среды.
func StartStack(ctx context.Context) (*Stack, error) {
	pgContainer, err := tcpostgres.Run(ctx, "postgres:18-alpine",
		tcpostgres.WithDatabase(testDBName),
		tcpostgres.WithUsername(testDBUser),
		tcpostgres.WithPassword(testDBPassword),
		tc.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(90*time.Second)),
	)
	if err != nil {
		return nil, fmt.Errorf("start postgres: %w", err)
	}

	dsn, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("postgres connection string: %w", err)
	}

	store, err := postgresadapter.Open(ctx, dsn, postgresadapter.PoolConfig{
		MaxConns:        10,
		MinConns:        1,
		MaxConnLifetime: time.Minute,
		MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("open postgres: %w", err)
	}

	blobContainer, err := tc.GenericContainer(ctx, tc.GenericContainerRequest{
		ContainerRequest: tc.ContainerRequest{
			Image:        "rustfs/rustfs:latest",
			ExposedPorts: []string{"9000/tcp"},
			Env: map[string]string{
				"RUSTFS_ACCESS_KEY":       testBlobUser,
				"RUSTFS_SECRET_KEY":       testBlobSecret,
				"RUSTFS_ADDRESS":          ":9000",
				"RUSTFS_CONSOLE_ENABLE":   "false",
				"RUSTFS_OBS_LOGGER_LEVEL": "error",
			},
			Cmd:        []string{"/data"},
			WaitingFor: wait.ForHTTP("/health").WithPort("9000/tcp").WithStartupTimeout(90 * time.Second),
		},
		Started: true,
	})
	if err != nil {
		store.Close()
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("start blob storage: %w", err)
	}

	host, err := blobContainer.Host(ctx)
	if err != nil {
		store.Close()
		_ = blobContainer.Terminate(context.Background())
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("blob host: %w", err)
	}
	port, err := blobContainer.MappedPort(ctx, "9000/tcp")
	if err != nil {
		store.Close()
		_ = blobContainer.Terminate(context.Background())
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("blob port: %w", err)
	}
	endpoint := net.JoinHostPort(host, port.Port())

	blobs, err := initBlobStore(ctx, endpoint)
	if err != nil {
		store.Close()
		_ = blobContainer.Terminate(context.Background())
		_ = pgContainer.Terminate(context.Background())
		return nil, fmt.Errorf("init blob store: %w", err)
	}

	return &Stack{
		pgContainer:   pgContainer,
		blobContainer: blobContainer,
		Store:         store,
		Blobs:         blobs,
		BlobEndpoint:  endpoint,
	}, nil
}

func initBlobStore(ctx context.Context, endpoint string) (*minioadapter.Store, error) {
	deadline := time.Now().Add(45 * time.Second)
	var lastErr error
	for {
		blobs, err := minioadapter.New(ctx, endpoint, testBlobUser, testBlobSecret, testBucket, false)
		if err == nil {
			return blobs, nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return nil, lastErr
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// Close закрывает подключение к БД и останавливает контейнеры RustFS и
// PostgreSQL с общим таймаутом 30 секунд. Вызывается после завершения всех
// тестов.
func (s *Stack) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if s.Store != nil {
		s.Store.Close()
	}
	if s.blobContainer != nil {
		_ = s.blobContainer.Terminate(ctx)
	}
	if s.pgContainer != nil {
		_ = s.pgContainer.Terminate(ctx)
	}
}

// StartGRPCServer поднимает тестовый gRPC-сервер на 127.0.0.1 со случайным
// портом: создаёт временный каталог и ключи OPAQUE, регистрирует сервисы Auth,
// Ping, Sync и Blob с тем же Store и Blobs, что и у Stack. ttl задаёт срок
// жизни сессий.
func (s *Stack) StartGRPCServer(ttl time.Duration) (*GRPCServer, error) {
	keyDir, err := os.MkdirTemp("", "gophkeeper-opaque-")
	if err != nil {
		return nil, fmt.Errorf("create key dir: %w", err)
	}
	keys, err := opaqueconf.LoadOrCreateServerKeyMaterial(filepath.Join(keyDir, "opaque.key"))
	if err != nil {
		_ = os.RemoveAll(keyDir)
		return nil, fmt.Errorf("load opaque keys: %w", err)
	}
	authService, err := grpcadapter.NewAuthService(s.Store, ttl, keys)
	if err != nil {
		_ = os.RemoveAll(keyDir)
		return nil, fmt.Errorf("new auth service: %w", err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = os.RemoveAll(keyDir)
		return nil, fmt.Errorf("listen: %w", err)
	}
	srv, err := grpcadapter.NewServer(s.Store, grpcadapter.Options{})
	if err != nil {
		_ = lis.Close()
		_ = os.RemoveAll(keyDir)
		return nil, fmt.Errorf("new grpc server: %w", err)
	}
	pb.RegisterAuthServiceServer(srv, authService)
	pb.RegisterPingServiceServer(srv, grpcadapter.NewPingService())
	pb.RegisterSyncServiceServer(srv, grpcadapter.NewSyncService(s.Store, s.Store, s.Blobs))
	pb.RegisterBlobServiceServer(srv, grpcadapter.NewBlobService(s.Store, s.Blobs))
	go func() {
		_ = srv.Serve(lis)
	}()

	return &GRPCServer{
		Addr:   lis.Addr().String(),
		server: srv,
		lis:    lis,
		keyDir: keyDir,
	}, nil
}

// Close останавливает gRPC-сервер, закрывает listener и удаляет временный
// каталог с ключами OPAQUE.
func (s *GRPCServer) Close() {
	if s.server != nil {
		s.server.Stop()
	}
	if s.lis != nil {
		_ = s.lis.Close()
	}
	if s.keyDir != "" {
		_ = os.RemoveAll(s.keyDir)
	}
}
