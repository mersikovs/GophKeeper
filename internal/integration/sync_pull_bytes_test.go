package integration

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

const (
	testGRPCMaxMessageSize = 32 << 20
	testPullBudgetSize     = 16 << 20
	testMaxCiphertextSize  = 8 << 20
)

func registerPullBytesUser(t *testing.T, client interface {
	Register(context.Context, string, string) (string, int64, error)
}) (string, int64) {
	t.Helper()
	token, userID, err := client.Register(context.Background(), unique("pull-bytes"), "correct horse battery staple")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return token, userID
}

func TestGRPCPullLargeRecords(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()

	const (
		recordCount = 5
		recordSize  = 7 << 20
	)

	token, userID := registerPullBytesUser(t, client)
	deviceID := unique("device")

	payload := bytes.Repeat([]byte("x"), recordSize)
	changes := make([]postgresadapter.Change, recordCount)
	expectedIDs := make([]string, recordCount)
	for i := range changes {
		recordID := fmt.Sprintf("big-pull-%d", i+1)
		expectedIDs[i] = recordID
		changes[i] = postgresadapter.Change{
			RecordID:    recordID,
			BaseVersion: 0,
			Ciphertext:  payload,
		}
	}
	results, err := suite.Store.PushChanges(ctx, userID, changes)
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(results) != recordCount {
		t.Fatalf("PushChanges results=%d, want %d", len(results), recordCount)
	}
	for i, r := range results {
		if !r.Accepted {
			t.Fatalf("record %d not accepted: %+v", i, r)
		}
	}

	const maxPages = 10
	var since int64
	pages := 0
	seen := make(map[string]bool, recordCount)

	for {
		pages++
		if pages > maxPages {
			t.Fatalf("Pull did not finish in %d pages", maxPages)
		}
		page, err := client.Pull(ctx, token, deviceID, since)
		if err != nil {
			t.Fatalf("Pull page %d: %v", pages, err)
		}

		pageBytes := 0
		for _, rec := range page.Records {
			pageBytes += len(rec.Ciphertext)
			seen[rec.RecordID] = true
		}
		if pageBytes >= testGRPCMaxMessageSize {
			t.Fatalf("page %d size=%d, want < %d", pages, pageBytes, testGRPCMaxMessageSize)
		}
		if pageBytes > testPullBudgetSize {
			t.Fatalf("page %d size=%d, want <= %d", pages, pageBytes, testPullBudgetSize)
		}
		if page.NextSeq <= since && len(page.Records) > 0 {
			t.Fatalf("cursor did not advance: since=%d next=%d", since, page.NextSeq)
		}
		if page.NextSeq > since {
			since = page.NextSeq
		}

		if len(seen) == recordCount {
			if page.HasMore {
				t.Fatal("has_more=true on last page")
			}
			break
		}
		if len(page.Records) == 0 {
			t.Fatalf("empty page at since=%d", since)
		}
		if !page.HasMore {
			break
		}
	}

	for _, id := range expectedIDs {
		if !seen[id] {
			t.Fatalf("missing record %s", id)
		}
	}
	if pages < 2 {
		t.Fatalf("pages=%d, want >= 2", pages)
	}
}

func TestGRPCPullMaxRecord(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()

	if testMaxCiphertextSize >= testGRPCMaxMessageSize {
		t.Fatalf("maxCiphertext=%d >= maxMessage=%d", testMaxCiphertextSize, testGRPCMaxMessageSize)
	}

	token, userID := registerPullBytesUser(t, client)
	deviceID := unique("device")
	recordID := unique("max-record")
	ciphertext := bytes.Repeat([]byte("m"), testMaxCiphertextSize)
	results, err := suite.Store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  ciphertext,
	}})
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(results) != 1 || !results[0].Accepted {
		t.Fatalf("PushChanges=%+v, want accepted", results)
	}

	page, err := client.Pull(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	pageBytes := 0
	for _, rec := range page.Records {
		pageBytes += len(rec.Ciphertext)
	}
	if len(page.Records) != 1 || page.Records[0].RecordID != recordID ||
		len(page.Records[0].Ciphertext) != testMaxCiphertextSize {
		t.Fatalf("records=%d, want %s size %d", len(page.Records), recordID, testMaxCiphertextSize)
	}
	if page.HasMore {
		t.Fatal("has_more=true for single record")
	}
	if pageBytes > testPullBudgetSize {
		t.Fatalf("page size=%d > budget=%d", pageBytes, testPullBudgetSize)
	}
}

func TestPullChangesByteBudget(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	userID, err := store.CreateUser(ctx, unique("pull-budget"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	const (
		recordCount = 5
		recordSize  = 100
		maxBytes    = 400
	)
	changes := make([]postgresadapter.Change, recordCount)
	for i := range changes {
		changes[i] = postgresadapter.Change{
			RecordID:    fmt.Sprintf("budget-%d", i+1),
			BaseVersion: 0,
			Ciphertext:  bytes.Repeat([]byte{byte('a' + i)}, recordSize),
		}
	}
	results, err := store.PushChanges(ctx, userID, changes)
	if err != nil {
		t.Fatalf("PushChanges: %v", err)
	}
	if len(results) != recordCount {
		t.Fatalf("PushChanges results=%d, want %d", len(results), recordCount)
	}

	type pageInfo struct {
		records int
		hasMore bool
	}
	var since int64
	var gotIDs []string
	var pages []pageInfo
	for {
		page, err := store.PullChanges(ctx, userID, since, 100, maxBytes)
		if err != nil {
			t.Fatalf("PullChanges: %v", err)
		}
		pages = append(pages, pageInfo{len(page.Records), page.HasMore})
		for _, rec := range page.Records {
			gotIDs = append(gotIDs, rec.RecordID)
		}
		if len(page.Records) == 0 {
			t.Fatalf("empty page at since=%d", since)
		}
		if len(page.Records) > 2 {
			t.Fatalf("page records=%d, want <= 2", len(page.Records))
		}
		if page.NextSeq <= since {
			t.Fatalf("next_seq=%d <= since=%d", page.NextSeq, since)
		}
		since = page.NextSeq
		if !page.HasMore {
			break
		}
	}

	if len(gotIDs) != recordCount {
		t.Fatalf("got %d/%d records: %v", len(gotIDs), recordCount, gotIDs)
	}
	wantIDs := []string{"budget-1", "budget-2", "budget-3", "budget-4", "budget-5"}
	if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("got=%v want=%v", gotIDs, wantIDs)
	}
	wantPages := []pageInfo{{2, true}, {2, true}, {1, false}}
	if len(pages) != len(wantPages) {
		t.Fatalf("pages=%v, want %v", pages, wantPages)
	}
	for i := range pages {
		if pages[i] != wantPages[i] {
			t.Fatalf("pages=%v, want %v", pages, wantPages)
		}
	}

	tooSmall := 10
	_, err = store.PullChanges(ctx, userID, 0, 100, tooSmall)
	if err == nil || !strings.Contains(err.Error(), "превышает бюджет") {
		t.Fatalf("err=%v, want budget error", err)
	}
}
