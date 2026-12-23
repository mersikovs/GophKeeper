package integration

import (
	"context"
	"io"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
	serverapp "github.com/mersikovs/GophKeeper/internal/server/app"
)

type blockingReader struct {
	data      []byte
	entered   chan struct{}
	release   <-chan struct{}
	enterOnce sync.Once

	mu     sync.Mutex
	offset int
}

func (r *blockingReader) Read(p []byte) (int, error) {
	r.enterOnce.Do(func() { close(r.entered) })
	<-r.release

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.offset:])
	r.offset += n
	return n, nil
}

func dsnWithApplicationName(dsn, appName string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("application_name", appName)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func waitIdleInTransaction(ctx context.Context, conn *pgx.Conn, appName string, limit time.Duration) (bool, error) {
	waitCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	for {
		var found bool
		if err := conn.QueryRow(waitCtx,
			`SELECT EXISTS (
			     SELECT 1 FROM pg_stat_activity
			     WHERE application_name = $1
			       AND state LIKE 'idle in transaction%'
			 )`,
			appName,
		).Scan(&found); err != nil {
			return false, err
		}
		if found {
			return true, nil
		}

		select {
		case <-waitCtx.Done():
			return false, nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// TestPushChangesBlobLockNoPoolConn воспроизводит истощение пула соединений.
func TestPushChangesBlobLockNoPoolConn(t *testing.T) {
	suite := requireSuite(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	baseDSN, err := suite.pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("ConnectionString: %v", err)
	}

	appName := "push-lock-" + unique("test")
	dsn, err := dsnWithApplicationName(baseDSN, appName)
	if err != nil {
		t.Fatalf("dsnWithApplicationName: %v", err)
	}

	store, err := postgresadapter.Open(ctx, dsn, postgresadapter.PoolConfig{
		MaxConns:        1,
		MinConns:        0,
		MaxConnLifetime: time.Minute,
		MaxConnIdleTime: time.Minute,
	})
	if err != nil {
		t.Fatalf("Open(store with MaxConns=1): %v", err)
	}
	t.Cleanup(store.Close)

	userID, err := store.CreateUser(ctx, unique("push-lock"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	blobID := unique("blob")
	content := []byte("content uploaded while push waits for blob lock")

	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseUpload := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseUpload()
	t.Cleanup(releaseUpload)

	reader := &blockingReader{
		data:    content,
		entered: make(chan struct{}),
		release: release,
	}

	blobSvc := serverapp.NewBlob(store, suite.Blobs)
	uploadDone := make(chan error, 1)
	go func() {
		uploadDone <- blobSvc.Upload(ctx, userID, blobID, reader)
	}()

	select {
	case <-reader.entered:
	case <-ctx.Done():
		t.Fatalf("Upload did not start reading blob: %v", ctx.Err())
	}

	type pushOutcome struct {
		results []postgresadapter.PushResult
		err     error
	}
	pushDone := make(chan pushOutcome, 1)
	go func() {
		results, pushErr := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID:    unique("record"),
			BaseVersion: 0,
			Ciphertext:  []byte("ciphertext"),
			BlobID:      blobID,
		}})
		pushDone <- pushOutcome{results: results, err: pushErr}
	}()

	observer, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("pgx.Connect(observer): %v", err)
	}
	t.Cleanup(func() { _ = observer.Close(context.Background()) })

	found, err := waitIdleInTransaction(ctx, observer, appName, time.Second)
	if err != nil {
		t.Fatalf("waitIdleInTransaction: %v", err)
	}
	if found {
		t.Fatal("PushChanges holds a pool connection/transaction while waiting for blob lock")
	}

	releaseUpload()

	var (
		uploadErr error
		pushOut   pushOutcome
		gotUpload bool
		gotPush   bool
	)
	deadline := time.After(5 * time.Second)
	for !gotUpload || !gotPush {
		select {
		case uploadErr = <-uploadDone:
			gotUpload = true
			uploadDone = nil
		case pushOut = <-pushDone:
			gotPush = true
			pushDone = nil
		case <-deadline:
			cancel()
			if !gotUpload {
				t.Fatal("Upload did not finish: deadlock/pool exhaustion reproduced")
			}
			t.Fatal("PushChanges did not finish: deadlock/pool exhaustion reproduced")
		}
	}

	if uploadErr != nil {
		t.Fatalf("Upload: %v", uploadErr)
	}
	if pushOut.err != nil {
		t.Fatalf("PushChanges: %v", pushOut.err)
	}
	if len(pushOut.results) != 1 || !pushOut.results[0].Accepted {
		t.Fatalf("PushChanges results=%+v, want one accepted", pushOut.results)
	}

	size, err := store.GetBlobSize(ctx, userID, blobID)
	if err != nil {
		t.Fatalf("GetBlobSize: %v", err)
	}
	if size != int64(len(content)) {
		t.Fatalf("blob size=%d, want %d", size, len(content))
	}
}
