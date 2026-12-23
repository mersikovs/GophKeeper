package grpcadapter

import (
	"bytes"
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
	putErr  error
	data    map[string][]byte
	meta    map[string]int64
	saveErr error
}

func (f *fakeUploadBlobStore) Put(_ context.Context, _ int64, blobID string, r io.Reader, _ int64) error {
	if f.putErr != nil {
		return f.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	if f.data == nil {
		f.data = map[string][]byte{}
	}
	f.data[blobID] = data
	return nil
}

func (f *fakeUploadBlobStore) Get(context.Context, int64, string, int64, int64) (io.ReadCloser, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeUploadBlobStore) Delete(context.Context, int64, string) error { return nil }

func (f *fakeUploadBlobStore) SaveBlob(_ context.Context, _ int64, blobID string, size int64) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	if f.meta == nil {
		f.meta = map[string]int64{}
	}
	f.meta[blobID] = size
	return nil
}

func (f *fakeUploadBlobStore) GetBlobSize(context.Context, int64, string) (int64, error) {
	return 0, nil
}

func (f *fakeUploadBlobStore) DeleteBlobMeta(context.Context, int64, string) error { return nil }

func (f *fakeUploadBlobStore) ListRetiredBlobs(context.Context, int64, int64) ([]string, error) {
	return nil, nil
}

func (f *fakeUploadBlobStore) ListOrphanBlobs(context.Context, int64, time.Time) ([]string, error) {
	return nil, nil
}

func (f *fakeUploadBlobStore) IsRetiredBlob(context.Context, int64, string, int64) (bool, error) {
	return true, nil
}

func (f *fakeUploadBlobStore) IsOrphanBlob(context.Context, int64, string, time.Time) (bool, error) {
	return true, nil
}

func (f *fakeUploadBlobStore) WithBlobLock(ctx context.Context, _ int64, _ string, fn func(context.Context) error) error {
	return fn(ctx)
}

type fakeUploadStream struct {
	grpc.ServerStream
	ctx       context.Context
	msgs      []*pb.UploadBlobRequest
	afterMsgs func() error
	recvCalls int
	response  *pb.UploadBlobResponse
	sendErr   error
}

func (s *fakeUploadStream) Context() context.Context { return s.ctx }

func (s *fakeUploadStream) Recv() (*pb.UploadBlobRequest, error) {
	s.recvCalls++
	if len(s.msgs) > 0 {
		msg := s.msgs[0]
		s.msgs = s.msgs[1:]
		return msg, nil
	}
	if s.afterMsgs != nil {
		return nil, s.afterMsgs()
	}
	return nil, io.EOF
}

func (s *fakeUploadStream) SendAndClose(resp *pb.UploadBlobResponse) error {
	if s.sendErr != nil {
		return s.sendErr
	}
	s.response = resp
	return nil
}

func newUploadTestStream(ctx context.Context, msgs ...*pb.UploadBlobRequest) *fakeUploadStream {
	return &fakeUploadStream{ctx: auth.WithUserID(ctx, 7), msgs: msgs}
}

func TestBlobServiceUploadStreamsChunks(t *testing.T) {
	ctx := context.Background()
	store := &fakeUploadBlobStore{}
	stream := newUploadTestStream(ctx,
		&pb.UploadBlobRequest{BlobId: " blob-1 ", Chunk: []byte("hel")},
		&pb.UploadBlobRequest{Chunk: []byte("lo")},
		&pb.UploadBlobRequest{Chunk: nil},
	)

	if err := NewBlobService(store, store).Upload(stream); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	if string(store.data["blob-1"]) != "hello" {
		t.Fatalf("stored data = %q, want hello", store.data["blob-1"])
	}
	if got := store.meta["blob-1"]; got != 5 {
		t.Fatalf("saved meta size = %d, want 5", got)
	}
	if stream.response == nil || stream.response.GetBlobId() != "blob-1" || stream.response.GetSize() != 5 {
		t.Fatalf("response = %+v, want blob-1 size 5", stream.response)
	}
	if stream.recvCalls != 4 {
		t.Fatalf("Recv calls = %d, want 4 (3 messages + EOF)", stream.recvCalls)
	}
}

func TestBlobServiceUploadEmptyFile(t *testing.T) {
	ctx := context.Background()
	store := &fakeUploadBlobStore{}
	stream := newUploadTestStream(ctx, &pb.UploadBlobRequest{BlobId: "blob-empty"})

	if err := NewBlobService(store, store).Upload(stream); err != nil {
		t.Fatalf("Upload() error = %v", err)
	}
	data, ok := store.data["blob-empty"]
	if !ok || len(data) != 0 {
		t.Fatalf("stored data = %q (present %t), want empty", data, ok)
	}
	size, ok := store.meta["blob-empty"]
	if !ok || size != 0 {
		t.Fatalf("saved meta size = %d (present %t), want 0", size, ok)
	}
	if stream.response == nil || stream.response.GetBlobId() != "blob-empty" || stream.response.GetSize() != 0 {
		t.Fatalf("response = %+v, want blob-empty size 0", stream.response)
	}
}

func TestBlobServiceUploadMidStreamRecvError(t *testing.T) {
	ctx := context.Background()
	recvErr := errors.New("connection reset")
	store := &fakeUploadBlobStore{}
	stream := newUploadTestStream(ctx, &pb.UploadBlobRequest{BlobId: "blob-1", Chunk: []byte("abc")})
	stream.afterMsgs = func() error { return recvErr }

	err := NewBlobService(store, store).Upload(stream)
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "не удалось сохранить файл" {
		t.Fatalf("Upload() error = %v, want Internal не удалось сохранить файл", err)
	}
	if stream.response != nil {
		t.Fatalf("response = %+v, want nil on mid-stream error", stream.response)
	}
	if _, ok := store.meta["blob-1"]; ok {
		t.Fatal("metadata must not be saved after mid-stream Recv error")
	}
}

func TestBlobServiceUploadCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blocked := make(chan struct{})
	stream := newUploadTestStream(ctx, &pb.UploadBlobRequest{BlobId: "blob-1", Chunk: []byte("abc")})
	stream.afterMsgs = func() error {
		close(blocked)
		<-ctx.Done()
		return ctx.Err()
	}
	store := &fakeUploadBlobStore{}

	errCh := make(chan error, 1)
	go func() {
		errCh <- NewBlobService(store, store).Upload(stream)
	}()

	select {
	case <-blocked:
	case <-time.After(2 * time.Second):
		t.Fatal("Upload did not reach stream Recv")
	}
	cancel()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("Upload() error = nil, want error after context cancellation")
		}
		if stream.response != nil {
			t.Fatalf("response = %+v, want nil after cancellation", stream.response)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Upload blocked after context cancellation")
	}
}

func TestBlobServiceUploadPutErrorDoesNotReadStream(t *testing.T) {
	ctx := context.Background()
	store := &fakeUploadBlobStore{putErr: errors.New("put failed")}
	stream := newUploadTestStream(ctx, &pb.UploadBlobRequest{BlobId: "blob-1", Chunk: []byte("abc")})

	err := NewBlobService(store, store).Upload(stream)
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "не удалось сохранить файл" {
		t.Fatalf("Upload() error = %v, want Internal не удалось сохранить файл", err)
	}
	if stream.recvCalls != 1 {
		t.Fatalf("Recv calls = %d, want 1 (no extra Recv after Put error)", stream.recvCalls)
	}
	if stream.response != nil {
		t.Fatalf("response = %+v, want nil", stream.response)
	}
}

func TestBlobServiceUploadEmptyStreamAndInvalidID(t *testing.T) {
	ctx := context.Background()
	store := &fakeUploadBlobStore{}

	t.Run("empty stream", func(t *testing.T) {
		err := NewBlobService(store, store).Upload(newUploadTestStream(ctx))
		if status.Code(err) != codes.InvalidArgument || status.Convert(err).Message() != "поток загрузки пуст" {
			t.Fatalf("Upload() error = %v, want InvalidArgument поток загрузки пуст", err)
		}
	})

	t.Run("invalid blob id", func(t *testing.T) {
		stream := newUploadTestStream(ctx, &pb.UploadBlobRequest{BlobId: "bad/id"})
		err := NewBlobService(store, store).Upload(stream)
		if status.Code(err) != codes.InvalidArgument {
			t.Fatalf("Upload() error = %v, want InvalidArgument", err)
		}
		if len(store.meta) != 0 {
			t.Fatalf("metadata saved for invalid id: %v", store.meta)
		}
	})
}

func TestUploadStreamReaderPartialReads(t *testing.T) {
	ctx := context.Background()
	stream := newUploadTestStream(ctx,
		&pb.UploadBlobRequest{Chunk: []byte("abc")},
		&pb.UploadBlobRequest{Chunk: nil},
		&pb.UploadBlobRequest{Chunk: []byte("defg")},
	)
	reader := &uploadStreamReader{stream: stream, pending: []byte("01")}

	var got bytes.Buffer
	buf := make([]byte, 2)
	for {
		n, err := reader.Read(buf)
		got.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Read() error = %v", err)
		}
	}
	if got.String() != "01abcdefg" {
		t.Fatalf("read data = %q, want 01abcdefg", got.String())
	}
	if reader.n != 9 {
		t.Fatalf("reader.n = %d, want 9", reader.n)
	}
}
