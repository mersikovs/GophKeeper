package grpcadapter

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/server/auth"
)

type fakeUploadBlobStore struct {
	putErr error
}

func (f *fakeUploadBlobStore) Put(context.Context, int64, string, io.Reader, int64) error {
	return f.putErr
}

func (f *fakeUploadBlobStore) Get(context.Context, int64, string, int64, int64) (io.ReadCloser, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeUploadBlobStore) Delete(context.Context, int64, string) error { return nil }

func (f *fakeUploadBlobStore) SaveBlob(context.Context, int64, string, int64) error { return nil }

func (f *fakeUploadBlobStore) GetBlobSize(context.Context, int64, string) (int64, error) {
	return 0, nil
}

func (f *fakeUploadBlobStore) DeleteBlobMeta(context.Context, int64, string) error { return nil }

func (f *fakeUploadBlobStore) ListRetiredBlobs(context.Context, int64, int64) ([]string, error) {
	return nil, nil
}

type fakeUploadStream struct {
	grpc.ServerStream
	ctx       context.Context
	first     *pb.UploadBlobRequest
	sent      bool
	unblocked chan struct{}
}

func (s *fakeUploadStream) Context() context.Context { return s.ctx }

func (s *fakeUploadStream) Recv() (*pb.UploadBlobRequest, error) {
	if !s.sent {
		s.sent = true
		return s.first, nil
	}
	<-s.ctx.Done()
	close(s.unblocked)
	return nil, s.ctx.Err()
}

func (s *fakeUploadStream) SendAndClose(*pb.UploadBlobResponse) error { return nil }

func TestBlobServiceUploadPutErrorReturnsWithoutWaitingForRecv(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream := &fakeUploadStream{
		ctx:       auth.WithUserID(ctx, 7),
		first:     &pb.UploadBlobRequest{BlobId: " blob-1 "},
		unblocked: make(chan struct{}),
	}
	svc := NewBlobService(&fakeUploadBlobStore{putErr: errors.New("put failed")}, &fakeUploadBlobStore{putErr: errors.New("put failed")})

	errCh := make(chan error, 1)
	go func() {
		errCh <- svc.Upload(stream)
	}()

	select {
	case err := <-errCh:
		cancel()
		if status.Code(err) != codes.Internal || status.Convert(err).Message() != "не удалось сохранить файл" {
			t.Fatalf("Upload err = %v, want Internal не удалось сохранить файл", err)
		}
		select {
		case <-stream.unblocked:
		case <-time.After(2 * time.Second):
			t.Fatal("stream Recv was not unblocked by context cancellation")
		}
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("Upload blocked after Put error instead of returning to cancel the stream context")
	}
}
