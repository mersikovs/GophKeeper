package integration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

type pushOutcome struct {
	results []postgresadapter.PushResult
	err     error
}

func findSessionBlockedBy(ctx context.Context, t *testing.T, conn *pgx.Conn, blockerPID int32) int32 {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var blockedPID int32
		err := conn.QueryRow(ctx, `
			SELECT a.pid
			FROM pg_stat_activity a
			WHERE a.datname = current_database()
			  AND a.pid <> pg_backend_pid()
			  AND $1::int = ANY(pg_blocking_pids(a.pid))
			LIMIT 1`, blockerPID).Scan(&blockedPID)
		if err == nil {
			return blockedPID
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("find blocked session: %v", err)
		}
		if time.Now().After(deadline) {
			t.Fatalf("no session blocked by pid=%d", blockerPID)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitPush(t *testing.T, ch <-chan pushOutcome, label string) pushOutcome {
	t.Helper()
	select {
	case out := <-ch:
		return out
	case <-time.After(10 * time.Second):
		t.Fatalf("push %s timed out", label)
		return pushOutcome{}
	}
}

func TestStorePushConcurrentNoLostChange(t *testing.T) {
	suite := requireSuite(t)
	store := suite.Store
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	const (
		recordA = "rec-a"
		recordB = "rec-b"
		blobA   = "blob-a"
		blobB   = "blob-b"
	)

	userID, err := store.CreateUser(ctx, unique("seq-race"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	for _, blobID := range []string{blobA, blobB} {
		if err := store.SaveBlob(ctx, userID, blobID, 100); err != nil {
			t.Fatalf("SaveBlob: %v", err)
		}
	}
	created, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordA,
		BaseVersion: 0,
		Ciphertext:  []byte("a-v1"),
		BlobID:      blobA,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(created) != 1 || !created[0].Accepted || created[0].Version != 1 {
		t.Fatalf("PushChanges=%+v, want accepted version 1", created)
	}
	seq0 := created[0].ChangeSeq

	dsn, err := suite.pgContainer.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("ConnectionString: %v", err)
	}
	gateConn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	t.Cleanup(func() { _ = gateConn.Close(context.Background()) })
	observerConn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	t.Cleanup(func() { _ = observerConn.Close(context.Background()) })

	gateTx, err := gateConn.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	defer func() { _ = gateTx.Rollback(context.Background()) }()

	var locked int
	if err := gateTx.QueryRow(ctx,
		`SELECT 1 FROM file_blobs WHERE user_id = $1 AND blob_id = $2 FOR UPDATE`,
		userID, blobA,
	).Scan(&locked); err != nil {
		t.Fatalf("lock file_blobs: %v", err)
	}
	var gatePID int32
	if err := gateTx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&gatePID); err != nil {
		t.Fatalf("pg_backend_pid: %v", err)
	}

	aCh := make(chan pushOutcome, 1)
	go func() {
		results, callErr := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID:    recordA,
			BaseVersion: 1,
			Ciphertext:  []byte("a-v2"),
			BlobID:      blobB,
		}})
		aCh <- pushOutcome{results: results, err: callErr}
	}()

	aPID := findSessionBlockedBy(ctx, t, observerConn, gatePID)

	bCh := make(chan pushOutcome, 1)
	go func() {
		results, callErr := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID:    recordB,
			BaseVersion: 0,
			Ciphertext:  []byte("b-v1"),
		}})
		bCh <- pushOutcome{results: results, err: callErr}
	}()

	bPID := findSessionBlockedBy(ctx, t, observerConn, aPID)
	var advisoryWaiters int
	if err := observerConn.QueryRow(ctx, `
		SELECT count(*)
		FROM pg_locks
		WHERE pid = $1 AND locktype = 'advisory' AND NOT granted`,
		bPID,
	).Scan(&advisoryWaiters); err != nil {
		t.Fatalf("pg_locks: %v", err)
	}
	if advisoryWaiters != 1 {
		t.Fatalf("advisory waiters=%d, want 1", advisoryWaiters)
	}
	select {
	case out := <-bCh:
		t.Fatalf("Push B finished before A: %+v, %v", out.results, out.err)
	default:
	}

	during, err := store.PullChanges(ctx, userID, seq0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(during.Records) != 0 || during.NextSeq != seq0 {
		t.Fatalf("Pull=%+v nextSeq=%d, want empty at %d", during.Records, during.NextSeq, seq0)
	}

	if err := gateTx.Rollback(ctx); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	aOutcome := waitPush(t, aCh, "A")
	if aOutcome.err != nil {
		t.Fatalf("Push A: %v", aOutcome.err)
	}
	if len(aOutcome.results) != 1 || !aOutcome.results[0].Accepted || aOutcome.results[0].Version != 2 {
		t.Fatalf("Push A=%+v, want accepted version 2", aOutcome.results)
	}
	seqA := aOutcome.results[0].ChangeSeq

	bOutcome := waitPush(t, bCh, "B")
	if bOutcome.err != nil {
		t.Fatalf("Push B: %v", bOutcome.err)
	}
	if len(bOutcome.results) != 1 || !bOutcome.results[0].Accepted || bOutcome.results[0].Version != 1 {
		t.Fatalf("Push B=%+v, want accepted version 1", bOutcome.results)
	}
	seqB := bOutcome.results[0].ChangeSeq
	if seqA >= seqB {
		t.Fatalf("seqA=%d seqB=%d, want seqA < seqB", seqA, seqB)
	}

	pulled, err := store.PullChanges(ctx, userID, seq0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 2 || pulled.NextSeq != seqB {
		t.Fatalf("Pull=%+v nextSeq=%d, want 2 records at %d", pulled.Records, pulled.NextSeq, seqB)
	}
	if pulled.Records[0].RecordID != recordA || pulled.Records[0].Version != 2 || pulled.Records[0].ChangeSeq != seqA {
		t.Fatalf("first record=%+v", pulled.Records[0])
	}
	if pulled.Records[1].RecordID != recordB || pulled.Records[1].Version != 1 || pulled.Records[1].ChangeSeq != seqB {
		t.Fatalf("second record=%+v", pulled.Records[1])
	}

	after, err := store.PullChanges(ctx, userID, pulled.NextSeq, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(after.Records) != 0 || after.NextSeq != pulled.NextSeq {
		t.Fatalf("Pull=%+v nextSeq=%d, want empty", after.Records, after.NextSeq)
	}
}
