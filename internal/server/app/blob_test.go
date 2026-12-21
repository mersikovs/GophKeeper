package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

type fakeBlobBackend struct {
	meta      map[string]int64
	content   map[string][]byte
	saveErr   error
	sizeErr   error
	putErr    error
	getErr    error
	deleteErr error

	metaDeleteErr error

	putSize   int64
	putCalls  int
	getOffset int64
	getSize   int64
	getCalls  int
	blobsGone []string
	metaGone  []string
}

func newFakeBlobBackend() *fakeBlobBackend {
	return &fakeBlobBackend{
		meta:    map[string]int64{},
		content: map[string][]byte{},
	}
}

func (f *fakeBlobBackend) Put(_ context.Context, _ int64, blobID string, r io.Reader, size int64) error {
	f.putCalls++
	f.putSize = size
	if f.putErr != nil {
		return f.putErr
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	f.content[blobID] = data
	return nil
}

func (f *fakeBlobBackend) Get(_ context.Context, _ int64, blobID string, offset, size int64) (io.ReadCloser, error) {
	f.getCalls++
	f.getOffset = offset
	f.getSize = size
	if f.getErr != nil {
		return nil, f.getErr
	}
	data := f.content[blobID]
	if offset > int64(len(data)) {
		offset = int64(len(data))
	}
	return io.NopCloser(bytes.NewReader(data[offset:])), nil
}

func (f *fakeBlobBackend) Delete(_ context.Context, _ int64, blobID string) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.blobsGone = append(f.blobsGone, blobID)
	delete(f.content, blobID)
	return nil
}

func (f *fakeBlobBackend) SaveBlob(_ context.Context, _ int64, blobID string, size int64) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.meta[blobID] = size
	return nil
}

func (f *fakeBlobBackend) GetBlobSize(_ context.Context, _ int64, blobID string) (int64, error) {
	if f.sizeErr != nil {
		return 0, f.sizeErr
	}
	size, ok := f.meta[blobID]
	if !ok {
		return 0, domain.ErrBlobNotFound
	}
	return size, nil
}

func (f *fakeBlobBackend) DeleteBlobMeta(_ context.Context, _ int64, blobID string) error {
	if f.metaDeleteErr != nil {
		return f.metaDeleteErr
	}
	f.metaGone = append(f.metaGone, blobID)
	if _, ok := f.meta[blobID]; !ok {
		return domain.ErrBlobNotFound
	}
	delete(f.meta, blobID)
	return nil
}

func (f *fakeBlobBackend) ListRetiredBlobs(context.Context, int64, int64) ([]string, error) {
	return nil, nil
}

func (f *fakeBlobBackend) ListOrphanBlobs(context.Context, int64, time.Time) ([]string, error) {
	return nil, nil
}

func TestBlobValidateID(t *testing.T) {
	b := NewBlob(newFakeBlobBackend(), newFakeBlobBackend())
	got, err := b.ValidateID(" blob-1 ")
	if err != nil {
		t.Fatalf("ValidateID: %v", err)
	}
	if got != "blob-1" {
		t.Fatalf("ValidateID = %q, want blob-1", got)
	}
	if _, err := b.ValidateID("bad id"); err == nil {
		t.Fatal("expected invalid blob_id error")
	} else {
		requireAppError(t, err, CodeInvalidArgument, "некорректный идентификатор файла (blob_id)")
	}
}

type failingBlobReader struct {
	err error
}

func (r failingBlobReader) Read([]byte) (int, error) {
	return 0, r.err
}

func TestBlobUpload(t *testing.T) {
	ctx := context.Background()
	readErr := errors.New("read failed")

	tests := []struct {
		name         string
		rawBlobID    string
		reader       io.Reader
		setup        func(backend *fakeBlobBackend)
		wantErrCode  ErrorCode
		wantErrMsg   string
		wantCause    error
		wantPutCalls int
		wantPutSize  int64
		wantMeta     bool
		wantMetaSize int64
	}{
		{
			name:         "success with trimmed id",
			rawBlobID:    " blob-1 ",
			reader:       bytes.NewReader([]byte("hello")),
			wantPutCalls: 1,
			wantPutSize:  -1,
			wantMeta:     true,
			wantMetaSize: 5,
		},
		{
			name:        "invalid blob id",
			rawBlobID:   "bad id",
			reader:      bytes.NewReader(nil),
			wantErrCode: CodeInvalidArgument,
			wantErrMsg:  "некорректный идентификатор файла (blob_id)",
		},
		{
			name:         "put error",
			rawBlobID:    "blob-1",
			reader:       bytes.NewReader([]byte("hello")),
			setup:        func(backend *fakeBlobBackend) { backend.putErr = errBoom },
			wantErrCode:  CodeInternal,
			wantErrMsg:   "не удалось сохранить файл",
			wantCause:    errBoom,
			wantPutCalls: 1,
			wantPutSize:  -1,
		},
		{
			name:         "read stream error",
			rawBlobID:    "blob-1",
			reader:       failingBlobReader{err: readErr},
			wantErrCode:  CodeInternal,
			wantErrMsg:   "не удалось сохранить файл",
			wantCause:    readErr,
			wantPutCalls: 1,
			wantPutSize:  -1,
		},
		{
			name:         "save metadata error",
			rawBlobID:    "blob-1",
			reader:       bytes.NewReader([]byte("hello")),
			setup:        func(backend *fakeBlobBackend) { backend.saveErr = errBoom },
			wantErrCode:  CodeInternal,
			wantErrMsg:   "не удалось сохранить метаданные файла",
			wantCause:    errBoom,
			wantPutCalls: 1,
			wantPutSize:  -1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := newFakeBlobBackend()
			if tt.setup != nil {
				tt.setup(backend)
			}
			b := NewBlob(backend, backend)

			err := b.Upload(ctx, 5, tt.rawBlobID, tt.reader)
			if tt.wantErrCode != 0 {
				requireAppError(t, err, tt.wantErrCode, tt.wantErrMsg)
				if tt.wantCause != nil && !errors.Is(err, tt.wantCause) {
					t.Fatalf("err = %v, want wrapped cause %v", err, tt.wantCause)
				}
			} else if err != nil {
				t.Fatalf("Upload: %v", err)
			}
			if backend.putCalls != tt.wantPutCalls {
				t.Fatalf("Put calls = %d, want %d", backend.putCalls, tt.wantPutCalls)
			}
			if backend.putCalls > 0 && backend.putSize != tt.wantPutSize {
				t.Fatalf("Put size = %d, want %d", backend.putSize, tt.wantPutSize)
			}
			size, ok := backend.meta["blob-1"]
			if tt.wantMeta {
				if !ok || size != tt.wantMetaSize {
					t.Fatalf("meta = %v, want blob-1=%d", backend.meta, tt.wantMetaSize)
				}
			} else if len(backend.meta) != 0 {
				t.Fatalf("meta = %v, want empty", backend.meta)
			}
		})
	}
}

func TestBlobOpen(t *testing.T) {
	ctx := context.Background()
	backend := newFakeBlobBackend()
	backend.meta["blob-1"] = 5
	backend.content["blob-1"] = []byte("hello")
	b := NewBlob(backend, backend)

	rc, err := b.Open(ctx, 5, " blob-1 ", 2)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if rc == nil {
		t.Fatal("Open returned nil reader for non-empty range")
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || string(data) != "llo" {
		t.Fatalf("unexpected content %q err %v", data, err)
	}
	if backend.getOffset != 2 || backend.getSize != 5 {
		t.Fatalf("Get offset = %d, size = %d", backend.getOffset, backend.getSize)
	}

	beforeGets := backend.getCalls
	rc, err = b.Open(ctx, 5, "blob-1", 5)
	if err != nil || rc != nil {
		t.Fatalf("Open at end = %v, %v; want nil, nil", rc, err)
	}
	if backend.getCalls != beforeGets {
		t.Fatal("Get must not be called when offset is at the end")
	}

	_, err = b.Open(ctx, 5, "blob-1", -1)
	requireAppError(t, err, CodeInvalidArgument, "некорректное смещение")
	_, err = b.Open(ctx, 5, "blob-1", 6)
	requireAppError(t, err, CodeInvalidArgument, "некорректное смещение")

	_, err = b.Open(ctx, 5, "missing", 0)
	requireAppError(t, err, CodeNotFound, "файл не найден")

	backend.sizeErr = errBoom
	_, err = b.Open(ctx, 5, "blob-1", 0)
	requireAppError(t, err, CodeInternal, "не удалось загрузить метаданные файла")
	backend.sizeErr = nil

	backend.getErr = errBoom
	_, err = b.Open(ctx, 5, "blob-1", 0)
	requireAppError(t, err, CodeNotFound, "файл не найден")
}

func TestBlobDelete(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name          string
		rawBlobID     string
		setup         func(backend *fakeBlobBackend)
		wantErrCode   ErrorCode
		wantErrMsg    string
		wantCause     error
		wantBlobsGone []string
		wantMetaGone  []string
	}{
		{
			name:          "success with trimmed id",
			rawBlobID:     " blob-1 ",
			wantBlobsGone: []string{"blob-1"},
			wantMetaGone:  []string{"blob-1"},
		},
		{
			name:        "invalid blob id",
			rawBlobID:   "bad id",
			wantErrCode: CodeInvalidArgument,
			wantErrMsg:  "некорректный идентификатор файла (blob_id)",
		},
		{
			name:        "blob delete error",
			rawBlobID:   "blob-1",
			setup:       func(backend *fakeBlobBackend) { backend.deleteErr = errBoom },
			wantErrCode: CodeInternal,
			wantErrMsg:  "failed to delete blob",
			wantCause:   errBoom,
		},
		{
			name:          "metadata not found",
			rawBlobID:     "blob-1",
			setup:         func(backend *fakeBlobBackend) { backend.metaDeleteErr = domain.ErrBlobNotFound },
			wantErrCode:   CodeNotFound,
			wantErrMsg:    "blob not found",
			wantCause:     domain.ErrBlobNotFound,
			wantBlobsGone: []string{"blob-1"},
		},
		{
			name:          "metadata delete error",
			rawBlobID:     "blob-1",
			setup:         func(backend *fakeBlobBackend) { backend.metaDeleteErr = errBoom },
			wantErrCode:   CodeInternal,
			wantErrMsg:    "failed to delete blob metadata",
			wantCause:     errBoom,
			wantBlobsGone: []string{"blob-1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend := newFakeBlobBackend()
			backend.meta["blob-1"] = 5
			backend.content["blob-1"] = []byte("hello")
			if tt.setup != nil {
				tt.setup(backend)
			}
			b := NewBlob(backend, backend)

			err := b.Delete(ctx, 5, tt.rawBlobID)
			if tt.wantErrCode != 0 {
				requireAppError(t, err, tt.wantErrCode, tt.wantErrMsg)
				if tt.wantCause != nil && !errors.Is(err, tt.wantCause) {
					t.Fatalf("err = %v, want wrapped cause %v", err, tt.wantCause)
				}
			} else {
				if err != nil {
					t.Fatalf("Delete: %v", err)
				}
				if _, ok := backend.meta["blob-1"]; ok {
					t.Fatal("blob metadata should be deleted")
				}
				if _, ok := backend.content["blob-1"]; ok {
					t.Fatal("blob content should be deleted")
				}
			}
			if !slices.Equal(backend.blobsGone, tt.wantBlobsGone) {
				t.Fatalf("deleted blobs = %v, want %v", backend.blobsGone, tt.wantBlobsGone)
			}
			if !slices.Equal(backend.metaGone, tt.wantMetaGone) {
				t.Fatalf("deleted metadata = %v, want %v", backend.metaGone, tt.wantMetaGone)
			}
		})
	}
}
