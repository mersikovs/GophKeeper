package grpcclient

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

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

func startTestPingServer(t *testing.T, opts ...grpc.ServerOption) (*countingListener, string) {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	cl := &countingListener{Listener: lis}
	srv := grpc.NewServer(opts...)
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

func newTestServerCert(t *testing.T, dnsNames []string, ips []net.IP) (string, tls.Certificate) {
	t.Helper()
	now := time.Now()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate CA key: %v", err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "gophkeeper-test-ca"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create CA cert: %v", err)
	}

	srvKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate server key: %v", err)
	}
	srvTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "gophkeeper-test-server"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
	}
	srvDER, err := x509.CreateCertificate(rand.Reader, srvTmpl, caTmpl, &srvKey.PublicKey, caKey)
	if err != nil {
		t.Fatalf("create server cert: %v", err)
	}
	srvKeyDER, err := x509.MarshalPKCS8PrivateKey(srvKey)
	if err != nil {
		t.Fatalf("marshal server key: %v", err)
	}

	srvCertPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srvDER})
	srvKeyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: srvKeyDER})
	pair, err := tls.X509KeyPair(srvCertPEM, srvKeyPEM)
	if err != nil {
		t.Fatalf("key pair: %v", err)
	}

	caPath := filepath.Join(t.TempDir(), "ca.crt")
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	if err := os.WriteFile(caPath, caPEM, 0600); err != nil {
		t.Fatalf("write CA: %v", err)
	}
	return caPath, pair
}

func testServerCreds(cert tls.Certificate) grpc.ServerOption {
	return grpc.Creds(credentials.NewTLS(&tls.Config{
		MinVersion:   tls.VersionTLS13,
		Certificates: []tls.Certificate{cert},
	}))
}

func pingWithTimeout(t *testing.T, c *Client) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return c.Ping(ctx)
}

func TestServerClientReusesConnection(t *testing.T) {
	lis, addr := startTestPingServer(t)

	client, err := New(addr, Options{})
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

	client, err := New(addr, Options{})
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

func TestTLSClientConnectsWithTrustedCA(t *testing.T) {
	caFile, cert := newTestServerCert(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	_, addr := startTestPingServer(t, testServerCreds(cert))

	client, err := New(addr, Options{TLS: true, CAFile: caFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := pingWithTimeout(t, client); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestTLSClientRejectsUntrustedCA(t *testing.T) {
	_, cert := newTestServerCert(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	_, addr := startTestPingServer(t, testServerCreds(cert))

	client, err := New(addr, Options{TLS: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := pingWithTimeout(t, client); err == nil {
		t.Fatal("ping succeeded against untrusted CA")
	}
}

func TestTLSClientRejectsWrongServerName(t *testing.T) {
	caFile, cert := newTestServerCert(t, []string{"other.local"}, nil)
	_, addr := startTestPingServer(t, testServerCreds(cert))

	client, err := New(addr, Options{TLS: true, CAFile: caFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := pingWithTimeout(t, client); err == nil {
		t.Fatal("ping succeeded with mismatched server name")
	}
}

func TestPlaintextClientRejectsTLSServer(t *testing.T) {
	_, cert := newTestServerCert(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	_, addr := startTestPingServer(t, testServerCreds(cert))

	client, err := New(addr, Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := pingWithTimeout(t, client); err == nil {
		t.Fatal("plaintext ping succeeded against TLS server")
	}
}

func TestTLSClientRejectsPlaintextServer(t *testing.T) {
	caFile, _ := newTestServerCert(t, []string{"localhost"}, []net.IP{net.ParseIP("127.0.0.1")})
	_, addr := startTestPingServer(t)

	client, err := New(addr, Options{TLS: true, CAFile: caFile})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })

	if err := pingWithTimeout(t, client); err == nil {
		t.Fatal("TLS ping succeeded against plaintext server")
	}
}

func TestNewRejectsInvalidTLSOptions(t *testing.T) {
	caFile, _ := newTestServerCert(t, []string{"localhost"}, nil)
	garbage := filepath.Join(t.TempDir(), "garbage.crt")
	if err := os.WriteFile(garbage, []byte("not a pem"), 0600); err != nil {
		t.Fatalf("write garbage CA: %v", err)
	}

	tests := []struct {
		name string
		opts Options
	}{
		{
			name: "ca file with tls disabled",
			opts: Options{CAFile: caFile},
		},
		{
			name: "missing ca file",
			opts: Options{TLS: true, CAFile: filepath.Join(t.TempDir(), "missing.crt")},
		},
		{
			name: "garbage ca file",
			opts: Options{TLS: true, CAFile: garbage},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, err := New("127.0.0.1:50051", tt.opts)
			if err == nil {
				_ = client.Close()
				t.Fatal("New() error = nil, want error")
			}
		})
	}
}
