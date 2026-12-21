package integration

import (
	"bytes"
	"context"
	"io"
	"testing"

	minioadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/minio"
)

func TestBlobStore(t *testing.T) {
	suite := requireSuite(t)
	ctx := context.Background()

	if _, err := minioadapter.New(ctx, suite.blobEndpoint, testBlobUser, testBlobSecret, testBucket, false); err != nil {
		t.Fatalf("New(existing bucket) error = %v", err)
	}

	userID := int64(1_000_000) + idSeq.Add(1)
	blobID := unique("blob")
	data := []byte("hello blob storage")

	if err := suite.blobs.Put(ctx, userID, blobID, bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	tests := []struct {
		name   string
		offset int64
		size   int64
		want   []byte
	}{
		{name: "full", offset: 0, size: int64(len(data)), want: data},
		{name: "offset", offset: 6, size: int64(len(data)), want: data[6:]},
		{name: "offset at end", offset: int64(len(data)), size: int64(len(data)), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rc, err := suite.blobs.Get(ctx, userID, blobID, tt.offset, tt.size)
			if err != nil {
				t.Fatalf("Get() error = %v", err)
			}
			defer func() { _ = rc.Close() }()
			got, err := io.ReadAll(rc)
			if err != nil {
				t.Fatalf("ReadAll() error = %v", err)
			}
			if !bytes.Equal(got, tt.want) {
				t.Fatalf("Get() content = %q, want %q", got, tt.want)
			}
		})
	}

	if _, err := suite.blobs.Get(ctx, userID, unique("missing"), 0, 10); err == nil {
		t.Fatal("Get(missing) error = nil, want error")
	}
	if err := suite.blobs.Delete(ctx, userID, blobID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, err := suite.blobs.Get(ctx, userID, blobID, 0, int64(len(data))); err == nil {
		t.Fatal("Get(deleted) error = nil, want error")
	}
}
