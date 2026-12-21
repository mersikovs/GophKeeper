package integration

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tc "github.com/testcontainers/testcontainers-go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

var (
	suiteOnce sync.Once
	suite     *Stack
	suiteErr  error
	idSeq     atomic.Int64
)

func TestMain(m *testing.M) {
	code := m.Run()
	if suite != nil {
		suite.Close()
	}
	os.Exit(code)
}

func requireSuite(t *testing.T) *Stack {
	t.Helper()
	tc.SkipIfProviderIsNotHealthy(t)
	suiteOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		suite, suiteErr = StartStack(ctx)
	})
	if suiteErr != nil {
		t.Fatalf("start integration suite: %v", suiteErr)
	}
	return suite
}

func unique(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, idSeq.Add(1))
}

func (s *Stack) newGRPCClient(t *testing.T, ttl time.Duration) (*grpcclient.Client, string) {
	t.Helper()
	srv, err := s.StartGRPCServer(ttl)
	if err != nil {
		t.Fatalf("start grpc server: %v", err)
	}
	client, err := grpcclient.New(srv.Addr, grpcclient.Options{})
	if err != nil {
		srv.Close()
		t.Fatalf("new client: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		srv.Close()
	})
	return client, srv.Addr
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
