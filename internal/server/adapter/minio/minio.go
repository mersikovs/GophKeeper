// Package minio реализует объектное хранилище blob сервера поверх MinIO:
// создание bucket при старте, загрузку, чтение диапазона и удаление объектов.
package minio

import (
	"bytes"
	"context"
	"fmt"
	"io"

	miniogo "github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Store — реализация объектного хранилища blob поверх MinIO.
type Store struct {
	client *miniogo.Client
	bucket string
}

// New создаёт клиент MinIO со статическими credentials.
func New(ctx context.Context, endpoint, accessKey, secretKey, bucket string, useSSL bool) (*Store, error) {
	client, err := miniogo.New(endpoint, &miniogo.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, err
	}

	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("check bucket: %w", err)
	}
	if !exists {
		if err := client.MakeBucket(ctx, bucket, miniogo.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("create bucket: %w", err)
		}
	}
	return &Store{client: client, bucket: bucket}, nil
}

func objectKey(userID int64, blobID string) string {
	return fmt.Sprintf("%d/%s", userID, blobID)
}

// Put загружает объект в bucket с Content-Type application/octet-stream.
func (s *Store) Put(ctx context.Context, userID int64, blobID string, r io.Reader, size int64) error {
	_, err := s.client.PutObject(ctx, s.bucket, objectKey(userID, blobID), r, size, miniogo.PutObjectOptions{
		ContentType: "application/octet-stream",
	})
	return err
}

// Get открывает объект для чтения.
func (s *Store) Get(ctx context.Context, userID int64, blobID string, offset, size int64) (io.ReadCloser, error) {
	opts := miniogo.GetObjectOptions{}
	if offset > 0 {
		if offset >= size {
			return io.NopCloser(bytes.NewReader(nil)), nil
		}
		if err := opts.SetRange(offset, size-1); err != nil {
			return nil, err
		}
	}
	obj, err := s.client.GetObject(ctx, s.bucket, objectKey(userID, blobID), opts)
	if err != nil {
		return nil, err
	}
	if _, err := obj.Stat(); err != nil {
		_ = obj.Close()
		return nil, err
	}
	return obj, nil
}

// Delete удаляет объект из bucket.
func (s *Store) Delete(ctx context.Context, userID int64, blobID string) error {
	return s.client.RemoveObject(ctx, s.bucket, objectKey(userID, blobID), miniogo.RemoveObjectOptions{})
}
