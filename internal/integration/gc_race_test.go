package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
	serverapp "github.com/mersikovs/GophKeeper/internal/server/app"
	"github.com/mersikovs/GophKeeper/internal/server/domain"
)

type gcRaceStore struct {
	*postgresadapter.Store
	orphanListed  chan []string
	releaseOrphan <-chan struct{}
	gcFinished    chan struct{}
}

func (s *gcRaceStore) ListOrphanBlobs(ctx context.Context, userID int64, olderThan time.Time) ([]string, error) {
	ids, err := s.Store.ListOrphanBlobs(ctx, userID, olderThan)
	if err != nil {
		return nil, err
	}
	s.orphanListed <- ids
	select {
	case <-s.releaseOrphan:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return ids, nil
}

func (s *gcRaceStore) DeleteRetiredTombstones(ctx context.Context, userID, minSeq int64) error {
	err := s.Store.DeleteRetiredTombstones(ctx, userID, minSeq)
	close(s.gcFinished)
	return err
}

func TestGCOrphanRaceReupload(t *testing.T) {
	suite := requireSuite(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := suite.Store
	userID, err := store.CreateUser(ctx, unique("gc-race"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	blobID := unique("blob")
	oldContent := []byte("old orphan content")
	if err := suite.Blobs.Put(ctx, userID, blobID, bytes.NewReader(oldContent), int64(len(oldContent))); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.SaveBlob(ctx, userID, blobID, int64(len(oldContent))); err != nil {
		t.Fatalf("SaveBlob: %v", err)
	}

	dsn, err := suite.pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("ConnectionString: %v", err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx,
		`UPDATE file_blobs SET updated_at = now() - interval '25 hours'
		 WHERE user_id = $1 AND blob_id = $2`,
		userID, blobID,
	); err != nil {
		t.Fatalf("age file_blobs: %v", err)
	}

	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseGC := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(releaseGC)

	raceStore := &gcRaceStore{
		Store:         store,
		orphanListed:  make(chan []string, 1),
		releaseOrphan: release,
		gcFinished:    make(chan struct{}),
	}
	syncSvc := serverapp.NewSync(raceStore, raceStore, suite.Blobs)
	blobSvc := serverapp.NewBlob(store, suite.Blobs)

	if err := syncSvc.Ack(ctx, userID, "device-1", 0); err != nil {
		t.Fatalf("Ack: %v", err)
	}

	var listed []string
	select {
	case listed = <-raceStore.orphanListed:
	case <-time.After(10 * time.Second):
		t.Fatal("GC did not reach ListOrphanBlobs")
	}
	found := false
	for _, id := range listed {
		if id == blobID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("orphans=%v, want %q", listed, blobID)
	}

	newContent := []byte("new content uploaded during GC")
	if err := blobSvc.Upload(ctx, userID, blobID, bytes.NewReader(newContent)); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	results, err := syncSvc.Push(ctx, userID, "device-1", []domain.Change{{
		RecordID:    "rec-1",
		BaseVersion: 0,
		Ciphertext:  []byte("ciphertext"),
		BlobID:      blobID,
	}})
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if len(results) != 1 || !results[0].Accepted {
		t.Fatalf("Push=%+v, want accepted", results)
	}

	releaseGC()
	select {
	case <-raceStore.gcFinished:
	case <-time.After(10 * time.Second):
		t.Fatal("GC did not finish")
	}

	size, err := store.GetBlobSize(ctx, userID, blobID)
	if err != nil {
		t.Fatalf("GetBlobSize: %v", err)
	}
	if size != int64(len(newContent)) {
		t.Fatalf("size=%d, want %d", size, len(newContent))
	}
	rc, err := suite.Blobs.Get(ctx, userID, blobID, 0, int64(len(newContent)))
	if err != nil {
		t.Fatalf("Get blob: %v", err)
	}
	got, readErr := io.ReadAll(rc)
	_ = rc.Close()
	if readErr != nil {
		t.Fatalf("ReadAll: %v", readErr)
	}
	if !bytes.Equal(got, newContent) {
		t.Fatalf("content=%q, want %q", got, newContent)
	}

	pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 1 || pulled.Records[0].RecordID != "rec-1" || pulled.Records[0].BlobID != blobID {
		t.Fatalf("Pull=%+v", pulled.Records)
	}
}

func TestPushRejectsDeletedBlob(t *testing.T) {
	suite := requireSuite(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	store := suite.Store
	userID, err := store.CreateUser(ctx, unique("gc-push-race"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	blobID := unique("blob")
	content := []byte("orphan to delete")
	if err := suite.Blobs.Put(ctx, userID, blobID, bytes.NewReader(content), int64(len(content))); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.SaveBlob(ctx, userID, blobID, int64(len(content))); err != nil {
		t.Fatalf("SaveBlob: %v", err)
	}

	dsn, err := suite.pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("ConnectionString: %v", err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	if _, err := conn.Exec(ctx,
		`UPDATE file_blobs SET updated_at = now() - interval '25 hours'
		 WHERE user_id = $1 AND blob_id = $2`,
		userID, blobID,
	); err != nil {
		t.Fatalf("age file_blobs: %v", err)
	}

	release := make(chan struct{})
	close(release)
	raceStore := &gcRaceStore{
		Store:         store,
		orphanListed:  make(chan []string, 1),
		releaseOrphan: release,
		gcFinished:    make(chan struct{}),
	}
	syncSvc := serverapp.NewSync(raceStore, raceStore, suite.Blobs)
	if err := syncSvc.Ack(ctx, userID, "device-1", 0); err != nil {
		t.Fatalf("Ack: %v", err)
	}
	select {
	case <-raceStore.gcFinished:
	case <-time.After(10 * time.Second):
		t.Fatal("GC did not finish")
	}
	if _, err := store.GetBlobSize(ctx, userID, blobID); !errors.Is(err, postgresadapter.ErrBlobNotFound) {
		t.Fatalf("GetBlobSize err=%v, want ErrBlobNotFound", err)
	}

	_, err = syncSvc.Push(ctx, userID, "device-1", []domain.Change{{
		RecordID:    "rec-late",
		BaseVersion: 0,
		Ciphertext:  []byte("ciphertext"),
		BlobID:      blobID,
	}})
	var appErr *serverapp.Error
	if !errors.As(err, &appErr) || appErr.Code != serverapp.CodeNotFound {
		t.Fatalf("Push err=%v, want NotFound", err)
	}

	pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 0 {
		t.Fatalf("Pull=%+v, want empty", pulled.Records)
	}
}
