package app

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

// Blob — прикладной сервис файлов: проверка blob_id, загрузка, чтение с
// указанного смещения и удаление blob вместе с метаданными.
type Blob struct {
	meta  BlobMetaStore
	blobs BlobStore
}

// NewBlob создаёт сервис файлов
func NewBlob(meta BlobMetaStore, blobs BlobStore) *Blob {
	return &Blob{meta: meta, blobs: blobs}
}

// ValidateID обрезает пробелы по краям и проверяет blob_id через domain.ValidID.
func (b *Blob) ValidateID(raw string) (string, error) {
	blobID := strings.TrimSpace(raw)
	if !domain.ValidID(blobID) {
		return "", invalidArgument("некорректный идентификатор файла (blob_id)")
	}
	return blobID, nil
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// Upload сохраняет blob в хранилище и записывает его размер в метаданные.
//
// Идентификатор проверяется и обрезается через ValidateID.
// countingReader - для подсчета размера
// Ошибка сохранения файла или метаданных
// возвращается как Internal.
//
// Используеться при загрузке файла на сервер.
func (b *Blob) Upload(ctx context.Context, userID int64, rawBlobID string, r io.Reader) error {
	blobID, err := b.ValidateID(rawBlobID)
	if err != nil {
		return err
	}
	cr := &countingReader{r: r}
	err = b.meta.WithBlobLock(ctx, userID, blobID, func(lockCtx context.Context) error {
		if err := b.blobs.Put(lockCtx, userID, blobID, cr, -1); err != nil {
			return internal("не удалось сохранить файл", err)
		}
		if err := b.meta.SaveBlob(lockCtx, userID, blobID, cr.n); err != nil {
			return internal("не удалось сохранить метаданные файла", err)
		}
		return nil
	})
	if err != nil {
		if _, ok := errors.AsType[*Error](err); ok {
			return err
		}
		return internal("не удалось заблокировать файл", err)
	}
	return nil
}

// Open проверяет blob и возвращает поток его байтов с указанного смещения.
//
// Идентификатор нормализуется через ValidateID, затем по метаданным проверяется
// существование blob и допустимость offset: отрицательный offset или больше
// размера — ошибка InvalidArgument. Если offset равен размеру, возвращается
// (nil, nil) — данных для передачи нет. Иначе открывается поток от offset до
// конца через BlobStore.Get; любая ошибка Get превращается в NotFound.
//
// Используется для потоковой отдачи файла.
func (b *Blob) Open(ctx context.Context, userID int64, rawBlobID string, offset int64) (io.ReadCloser, error) {
	blobID, err := b.ValidateID(rawBlobID)
	if err != nil {
		return nil, err
	}
	size, err := b.meta.GetBlobSize(ctx, userID, blobID)
	if err != nil {
		if errors.Is(err, domain.ErrBlobNotFound) {
			return nil, notFound("файл не найден", err)
		}
		return nil, internal("не удалось загрузить метаданные файла", err)
	}
	if offset < 0 || offset > size {
		return nil, invalidArgument("некорректное смещение")
	}
	if offset == size {
		return nil, nil
	}
	rc, err := b.blobs.Get(ctx, userID, blobID, offset, size)
	if err != nil {
		return nil, notFound("файл не найден", err)
	}
	return rc, nil
}

// Delete удаляет blob из хранилища и его метаданные.
//
// Идентификатор проверяется через ValidateID. Сначала файл удаляется через
// BlobStore.Delete, затем метаданные через BlobMetaStore.DeleteBlobMeta.
func (b *Blob) Delete(ctx context.Context, userID int64, rawBlobID string) error {
	blobID, err := b.ValidateID(rawBlobID)
	if err != nil {
		return err
	}
	err = b.meta.WithBlobLock(ctx, userID, blobID, func(lockCtx context.Context) error {
		if err := b.blobs.Delete(lockCtx, userID, blobID); err != nil {
			return internal("failed to delete blob", err)
		}
		if err := b.meta.DeleteBlobMeta(lockCtx, userID, blobID); err != nil {
			if errors.Is(err, domain.ErrBlobNotFound) {
				return notFound("blob not found", err)
			}
			return internal("failed to delete blob metadata", err)
		}
		return nil
	})
	if err != nil {
		var appErr *Error
		if errors.As(err, &appErr) {
			return err
		}
		return internal("не удалось заблокировать файл", err)
	}
	return nil
}
