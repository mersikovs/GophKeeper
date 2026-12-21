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

type uploadResult struct {
	size int64
	err  error
}

// Upload принимает поток чанков, в первом сообщении ждёт blob_id и передаёт
// поток байтов в app.Blob.Upload. Возвращает blob_id и размер сохранённого файла.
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

	pr, pw := io.Pipe()
	resultCh := make(chan uploadResult, 1)

	go func() {
		var total int64
		msg := first
		for {
			if chunk := msg.GetChunk(); len(chunk) > 0 {
				n, werr := pw.Write(chunk)
				total += int64(n)
				if werr != nil {
					_ = pw.CloseWithError(werr)
					resultCh <- uploadResult{err: werr}
					return
				}
			}
			next, rerr := stream.Recv()
			if errors.Is(rerr, io.EOF) {
				_ = pw.Close()
				resultCh <- uploadResult{size: total}
				return
			}
			if rerr != nil {
				_ = pw.CloseWithError(rerr)
				resultCh <- uploadResult{err: rerr}
				return
			}
			msg = next
		}
	}()

	if err := s.blob.Upload(stream.Context(), userID, blobID, pr); err != nil {
		_ = pr.CloseWithError(err)
		return appStatusError(stream.Context(), "/gophkeeper.v1.BlobService/Upload", err)
	}
	res := <-resultCh
	if res.err != nil {
		if _, ok := status.FromError(res.err); ok {
			return res.err
		}
		logInternal(stream.Context(), "/gophkeeper.v1.BlobService/Upload", res.err)
		return status.Error(codes.Internal, "не удалось загрузить файл")
	}
	return stream.SendAndClose(&pb.UploadBlobResponse{BlobId: blobID, Size: res.size})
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
