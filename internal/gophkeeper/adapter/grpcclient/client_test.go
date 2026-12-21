package grpcclient

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
)

type countingListener struct {
	net.Listener
	accepts atomic.Int32
}

func (l *countingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err == nil {
		l.accepts.Add(1)
	}
	return conn, err
}

type testPingServer struct {
	pb.UnimplementedPingServiceServer
}

func (testPingServer) Ping(context.Context, *pb.PingRequest) (*pb.PingResponse, error) {
	return &pb.PingResponse{Status: "ok"}, nil
}

func startTestPingServer(t *testing.T) (*countingListener, string) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	cl := &countingListener{Listener: lis}
	srv := grpc.NewServer()
	pb.RegisterPingServiceServer(srv, testPingServer{})
	go func() {
		_ = srv.Serve(cl)
	}()
	t.Cleanup(func() {
		srv.Stop()
		_ = lis.Close()
	})
	return cl, lis.Addr().String()
}

func TestServerClientReusesConnection(t *testing.T) {
	lis, addr := startTestPingServer(t)

	client, err := New(addr)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := client.Ping(ctx)
		cancel()
		if err != nil {
			t.Fatalf("ping %d: %v", i, err)
		}
	}

	if got := lis.accepts.Load(); got != 1 {
		t.Fatalf("accepted connections = %d, want 1", got)
	}
}

func TestServerClientCloseRejectsCalls(t *testing.T) {
	_, addr := startTestPingServer(t)

	client, err := New(addr)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	if err := client.Ping(ctx); err != nil {
		cancel()
		t.Fatalf("ping before close: %v", err)
	}
	cancel()

	if err := client.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(ctx); err == nil {
		t.Fatal("ping after close: expected error")
	}
}
