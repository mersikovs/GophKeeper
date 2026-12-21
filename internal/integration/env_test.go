package integration

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	grpcadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/grpc"
	minioadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/minio"
	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
	"github.com/mersikovs/GophKeeper/internal/shared/opaqueconf"
	tc "github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const (
	testDBName     = "gophkeeper_test"
	testDBUser     = "gophkeeper"
	testDBPassword = "gophkeeper_test_password"
	testBlobUser   = "gophkeeper"
	testBlobSecret = "gophkeeper_test_password"
	testBucket     = "gophkeeper-test-blobs"
)

var (
	suiteOnce sync.Once
	suite     *testSuite
	suiteErr  error
	idSeq     atomic.Int64
)

type testSuite struct {
	pgContainer   *tcpostgres.PostgresContainer
	blobContainer tc.Container
	store         *postgresadapter.Store
	blobs         *minioadapter.Store
	blobEndpoint  string
}

func TestMain(m *testing.M) {
	code := m.Run()
	if suite != nil {
		suite.close()
	}
	os.Exit(code)
}

func startSuite(ctx context.Context) (*testSuite, error) {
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

	return &testSuite{
		pgContainer:   pgContainer,
		blobContainer: blobContainer,
		store:         store,
		blobs:         blobs,
		blobEndpoint:  endpoint,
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

func (s *testSuite) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if s.store != nil {
		s.store.Close()
	}
	if s.blobContainer != nil {
		_ = s.blobContainer.Terminate(ctx)
	}
	if s.pgContainer != nil {
		_ = s.pgContainer.Terminate(ctx)
	}
}

func requireSuite(t *testing.T) *testSuite {
	t.Helper()
	tc.SkipIfProviderIsNotHealthy(t)
	suiteOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		suite, suiteErr = startSuite(ctx)
	})
	if suiteErr != nil {
		t.Fatalf("start integration suite: %v", suiteErr)
	}
	return suite
}

func unique(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, idSeq.Add(1))
}

func (s *testSuite) newGRPCClient(t *testing.T, ttl time.Duration) (*grpcclient.Client, string) {
	t.Helper()
	keys, err := opaqueconf.LoadOrCreateServerKeyMaterial(filepath.Join(t.TempDir(), "opaque.key"))
	if err != nil {
		t.Fatalf("load opaque keys: %v", err)
	}
	authService, err := grpcadapter.NewAuthService(s.store, ttl, keys)
	if err != nil {
		t.Fatalf("new auth service: %v", err)
	}

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	srv := grpcadapter.NewServer(s.store)
	pb.RegisterAuthServiceServer(srv, authService)
	pb.RegisterPingServiceServer(srv, grpcadapter.NewPingService())
	pb.RegisterSyncServiceServer(srv, grpcadapter.NewSyncService(s.store, s.store, s.blobs))
	pb.RegisterBlobServiceServer(srv, grpcadapter.NewBlobService(s.store, s.blobs))
	go func() {
		_ = srv.Serve(lis)
	}()

	client, err := grpcclient.New(lis.Addr().String())
	if err != nil {
		srv.Stop()
		_ = lis.Close()
		t.Fatalf("new client: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		srv.Stop()
		_ = lis.Close()
	})
	return client, lis.Addr().String()
}

func newRawBlobClient(t *testing.T, addr, token string) (pb.BlobServiceClient, context.Context) {
	t.Helper()
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial raw grpc: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+token)
	return pb.NewBlobServiceClient(conn), ctx
}
