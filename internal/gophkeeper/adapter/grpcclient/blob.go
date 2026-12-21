package grpcclient

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
)

const blobChunkSize = 256 * 1024

// UploadBlob отправляет локальный файл path на сервер как blob с таймаутом 1 час.
// Файл читается и отправляется чанками по blobChunkSize
func (c *Client) UploadBlob(ctx context.Context, token, blobID, path string) error {
	f, err := fsutil.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	ctx, cancel := context.WithTimeout(ctx, time.Hour)
	defer cancel()
	ctx = authContext(ctx, token)
	stream, err := c.blob.Upload(ctx)
	if err != nil {
		return rpcError(err)
	}

	buf := make([]byte, blobChunkSize)
	first := true
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			req := &pb.UploadBlobRequest{Chunk: buf[:n]}
			if first {
				req.BlobId = blobID
				first = false
			}
			if err := stream.Send(req); err != nil {
				return rpcError(err)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	if first {
		if err := stream.Send(&pb.UploadBlobRequest{BlobId: blobID}); err != nil {
			return rpcError(err)
		}
	}
	if _, err := stream.CloseAndRecv(); err != nil {
		return rpcError(err)
	}
	return nil
}

// DownloadBlob скачивает зашифрованный blob и докачка
func (c *Client) DownloadBlob(ctx context.Context, token, blobID, finalPath string) error {
	if _, err := os.Stat(finalPath); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(finalPath), 0700); err != nil {
		return err
	}
	partPath := finalPath + ".part"

	for attempt := 0; attempt < 2; attempt++ {
		var offset int64
		if st, err := os.Stat(partPath); err == nil {
			offset = st.Size()
		}
		f, err := fsutil.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return err
		}
		downloadErr := func() (err error) {
			defer func() { err = errors.Join(err, f.Close()) }()
			attemptCtx, cancel := context.WithTimeout(ctx, time.Hour)
			defer cancel()
			attemptCtx = authContext(attemptCtx, token)
			stream, err := c.blob.Download(attemptCtx, &pb.DownloadBlobRequest{
				BlobId: blobID,
				Offset: offset,
			})
			if err != nil {
				if status.Code(err) == codes.InvalidArgument {
					return err
				}
				return rpcError(err)
			}
			for {
				resp, err := stream.Recv()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					if status.Code(err) == codes.InvalidArgument {
						return err
					}
					return rpcError(err)
				}
				if len(resp.GetChunk()) > 0 {
					if _, err := f.Write(resp.GetChunk()); err != nil {
						return err
					}
				}
			}
			return f.Sync()
		}()

		if downloadErr == nil {
			return os.Rename(partPath, finalPath)
		}
		if offset > 0 && status.Code(downloadErr) == codes.InvalidArgument {
			_ = os.Remove(partPath)
			continue
		}
		return downloadErr
	}
	return errors.New("не удалось скачать файл")
}
