package grpcadapter

import (
	"context"
	"errors"
	"io"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/server/app"
	"github.com/mersikovs/GophKeeper/internal/server/auth"
)

// BlobService — gRPC-адаптер загрузки, скачивания и удаления файлов.
type BlobService struct {
	pb.UnimplementedBlobServiceServer
	blob *app.Blob
}

// NewBlobService создаёт gRPC-сервис файлов поверх app.Blob
func NewBlobService(st app.BlobMetaStore, blobs app.BlobStore) *BlobService {
	return &BlobService{blob: app.NewBlob(st, blobs)}
}

type uploadStreamReader struct {
	stream  pb.BlobService_UploadServer
	pending []byte
	n       int64
	eof     bool
}

func (r *uploadStreamReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.pending) == 0 {
		if r.eof {
			return 0, io.EOF
		}
		msg, err := r.stream.Recv()
		if errors.Is(err, io.EOF) {
			r.eof = true
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
		r.pending = msg.GetChunk()
	}
	n := copy(p, r.pending)
	r.pending = r.pending[n:]
	r.n += int64(n)
	return n, nil
}

// Upload принимает поток чанков, в первом сообщении ждёт blob_id и передаёт
// поток байтов в app.Blob.Upload через uploadStreamReader. Возвращает blob_id и
// размер сохранённого файла.
func (s *BlobService) Upload(stream pb.BlobService_UploadServer) error {
	userID, ok := auth.UserID(stream.Context())
	if !ok {
		return status.Error(codes.Unauthenticated, "unauthenticated")
	}

	first, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return status.Error(codes.InvalidArgument, "поток загрузки пуст")
		}
		return err
	}
	blobID, err := s.blob.ValidateID(first.GetBlobId())
	if err != nil {
		return appStatusError(stream.Context(), "/gophkeeper.v1.BlobService/Upload", err)
	}

	reader := &uploadStreamReader{stream: stream, pending: first.GetChunk()}
	if err := s.blob.Upload(stream.Context(), userID, blobID, reader); err != nil {
		return appStatusError(stream.Context(), "/gophkeeper.v1.BlobService/Upload", err)
	}
	return stream.SendAndClose(&pb.UploadBlobResponse{BlobId: blobID, Size: reader.n})
}

// Download открывает blob с запрошенного смещения и отправляет его клиенту
// чанками по 64 КиБ. Если offset равен размеру файла, поток остаётся пустым
func (s *BlobService) Download(req *pb.DownloadBlobRequest, stream pb.BlobService_DownloadServer) error {
	userID, ok := auth.UserID(stream.Context())
	if !ok {
		return status.Error(codes.Unauthenticated, "unauthenticated")
	}
	rc, err := s.blob.Open(stream.Context(), userID, req.GetBlobId(), req.GetOffset())
	if err != nil {
		return appStatusError(stream.Context(), "/gophkeeper.v1.BlobService/Download", err)
	}
	if rc == nil {
		return nil
	}
	defer func() { _ = rc.Close() }()

	buf := make([]byte, 64*1024)
	for {
		n, rerr := rc.Read(buf)
		if n > 0 {
			if err := stream.Send(&pb.DownloadBlobResponse{Chunk: buf[:n]}); err != nil {
				return err
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			logInternal(stream.Context(), "/gophkeeper.v1.BlobService/Download", rerr)
			return status.Error(codes.Internal, "не удалось прочитать файл")
		}
	}
}

// Delete удаляет blob и его метаданные для аутентифицированного пользователя.
func (s *BlobService) Delete(ctx context.Context, req *pb.DeleteBlobRequest) (*pb.DeleteBlobResponse, error) {
	userID, ok := auth.UserID(ctx)
	if !ok {
		return nil, status.Error(codes.Unauthenticated, "unauthenticated")
	}
	if err := s.blob.Delete(ctx, userID, req.GetBlobId()); err != nil {
		return nil, appStatusError(ctx, "/gophkeeper.v1.BlobService/Delete", err)
	}
	return &pb.DeleteBlobResponse{}, nil
}
