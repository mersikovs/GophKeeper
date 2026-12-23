package integration

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

func captureIntegrationLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := slog.Default()
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() {
		slog.SetDefault(old)
		if t.Failed() && buf.Len() > 0 {
			t.Logf("server logs:\n%s", formatIntegrationLogs(&buf))
		}
	})
	return &buf
}

func formatIntegrationLogs(buf *bytes.Buffer) string {
	if s := strings.TrimSpace(buf.String()); s != "" {
		return s
	}
	return "(empty)"
}

func registerTombstoneUser(t *testing.T, client *grpcclient.Client) (string, int64) {
	t.Helper()
	token, userID, err := client.Register(context.Background(), unique("tombstone"), "correct horse battery staple")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	return token, userID
}

func TestGRPCDeleteRecord(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token, _ := registerTombstoneUser(t, client)
	deviceID := unique("device")
	recordID := unique("record")

	created, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
		RecordID:    recordID,
		BaseVersion: 0,
		Ciphertext:  []byte("secret-v1"),
	}})
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if len(created.Results) != 1 || !created.Results[0].Accepted || created.Results[0].Version != 1 {
		t.Fatalf("Push=%+v, want accepted version 1", created.Results)
	}
	firstVersion := created.Results[0].Version
	firstSeq := created.Results[0].ChangeSeq

	if _, err := client.Pull(ctx, token, deviceID, 0); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if _, err := client.State(ctx, token, deviceID, 0); err != nil {
		t.Fatalf("State: %v", err)
	}

	deleted, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
		RecordID:    recordID,
		BaseVersion: firstVersion,
		Deleted:     true,
	}})
	if err != nil {
		t.Fatalf("Push tombstone: %v", err)
	}
	pageAfter, err := client.Pull(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	stateAfter, err := client.State(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("State: %v", err)
	}

	if len(deleted.Results) != 1 {
		t.Fatalf("Push results=%+v, want 1", deleted.Results)
	}
	result := deleted.Results[0]
	if result.RecordID != recordID || !result.Accepted || result.Version != firstVersion+1 ||
		result.ChangeSeq <= firstSeq || !result.Deleted || len(result.Ciphertext) != 0 || result.BlobID != "" {
		t.Fatalf("Push result=%+v", result)
	}
	if len(pageAfter.Records) != 1 {
		t.Fatalf("Pull records=%+v, want 1", pageAfter.Records)
	}
	got := pageAfter.Records[0]
	if got.RecordID != recordID || !got.Deleted || got.Version != result.Version ||
		got.ChangeSeq != result.ChangeSeq || len(got.Ciphertext) != 0 {
		t.Fatalf("Pull record=%+v", got)
	}
	if stateAfter.ServerActiveRecords != 0 || stateAfter.ServerTotalRecords != 1 ||
		stateAfter.LatestChangeSeq != result.ChangeSeq || stateAfter.ChangesSince != 1 {
		t.Fatalf("State=%+v", stateAfter)
	}
}

func TestGRPCPushTombstoneMissing(t *testing.T) {
	suite := requireSuite(t)
	client, _ := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()
	captureIntegrationLogs(t)

	token, _ := registerTombstoneUser(t, client)
	deviceID := unique("device")
	recordID := unique("record")

	resp, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
		RecordID:    recordID,
		BaseVersion: 0,
		Deleted:     true,
	}})
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	if len(resp.Results) != 1 || !resp.Results[0].Accepted || resp.Results[0].Version != 1 ||
		!resp.Results[0].Deleted || len(resp.Results[0].Ciphertext) != 0 {
		t.Fatalf("Push=%+v", resp.Results)
	}

	page, err := client.Pull(ctx, token, deviceID, 0)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(page.Records) != 1 || page.Records[0].RecordID != recordID ||
		!page.Records[0].Deleted || len(page.Records[0].Ciphertext) != 0 {
		t.Fatalf("Pull=%+v", page.Records)
	}
}

func TestGRPCPushMixedTombstone(t *testing.T) {
	suite := requireSuite(t)

	orders := []struct {
		name           string
		tombstoneFirst bool
	}{
		{name: "tombstone first", tombstoneFirst: true},
		{name: "live first", tombstoneFirst: false},
	}

	for _, tc := range orders {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := suite.newGRPCClient(t, time.Hour)
			ctx := context.Background()
			captureIntegrationLogs(t)

			token, _ := registerTombstoneUser(t, client)
			deviceID := unique("device")
			existingID := unique("existing")
			liveID := unique("live")

			created, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
				RecordID:    existingID,
				BaseVersion: 0,
				Ciphertext:  []byte("existing-secret"),
			}})
			if err != nil {
				t.Fatalf("Push: %v", err)
			}
			if len(created.Results) != 1 || !created.Results[0].Accepted {
				t.Fatalf("Push=%+v, want accepted", created.Results)
			}
			firstVersion := created.Results[0].Version

			tombstone := domain.RecordChange{
				RecordID:    existingID,
				BaseVersion: firstVersion,
				Deleted:     true,
			}
			live := domain.RecordChange{
				RecordID:    liveID,
				BaseVersion: 0,
				Ciphertext:  []byte("live-secret"),
			}
			batch := []domain.RecordChange{live, tombstone}
			if tc.tombstoneFirst {
				batch = []domain.RecordChange{tombstone, live}
			}
			resp, err := client.Push(ctx, token, deviceID, batch)
			if err != nil {
				t.Fatalf("Push: %v", err)
			}

			page, err := client.Pull(ctx, token, deviceID, 0)
			if err != nil {
				t.Fatalf("Pull: %v", err)
			}

			if len(resp.Results) != 2 {
				t.Fatalf("Push results=%+v, want 2", resp.Results)
			}
			byID := make(map[string]domain.RecordResult, len(resp.Results))
			for _, r := range resp.Results {
				byID[r.RecordID] = r
			}
			tombstoneResult, ok := byID[existingID]
			if !ok || !tombstoneResult.Accepted || tombstoneResult.Version != firstVersion+1 || !tombstoneResult.Deleted {
				t.Fatalf("tombstone result=%+v ok=%v", tombstoneResult, ok)
			}
			liveResult, ok := byID[liveID]
			if !ok || !liveResult.Accepted || liveResult.Version != 1 || liveResult.Deleted {
				t.Fatalf("live result=%+v ok=%v", liveResult, ok)
			}
			if len(page.Records) != 2 {
				t.Fatalf("Pull=%+v, want 2 records", page.Records)
			}
		})
	}
}

func TestPushTombstoneNilCiphertext(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	userID, err := store.CreateUser(ctx, unique("store-tombstone"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	t.Run("update existing", func(t *testing.T) {
		recordID := unique("existing")
		created, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID:    recordID,
			BaseVersion: 0,
			Ciphertext:  []byte("secret"),
		}})
		if err != nil {
			t.Fatalf("PushChanges: %v", err)
		}
		if len(created) != 1 || !created[0].Accepted {
			t.Fatalf("PushChanges=%+v, want accepted", created)
		}

		deleted, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID:    recordID,
			BaseVersion: created[0].Version,
			Deleted:     true,
		}})
		if err != nil {
			t.Fatalf("PushChanges: %v", err)
		}
		if len(deleted) != 1 || !deleted[0].Accepted || deleted[0].Version != 2 {
			t.Fatalf("PushChanges=%+v, want accepted version 2", deleted)
		}

		pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
		if err != nil {
			t.Fatalf("PullChanges: %v", err)
		}
		for _, r := range pulled.Records {
			if r.RecordID != recordID {
				continue
			}
			if !r.Deleted || r.Version != 2 || len(r.Ciphertext) != 0 {
				t.Fatalf("record=%+v", r)
			}
			return
		}
		t.Fatalf("record %s not found in %+v", recordID, pulled.Records)
	})

	t.Run("insert missing", func(t *testing.T) {
		recordID := unique("missing")
		deleted, err := store.PushChanges(ctx, userID, []postgresadapter.Change{{
			RecordID: recordID,
			Deleted:  true,
		}})
		if err != nil {
			t.Fatalf("PushChanges: %v", err)
		}
		if len(deleted) != 1 || !deleted[0].Accepted || deleted[0].Version != 1 {
			t.Fatalf("PushChanges=%+v, want accepted version 1", deleted)
		}

		pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
		if err != nil {
			t.Fatalf("PullChanges: %v", err)
		}
		for _, r := range pulled.Records {
			if r.RecordID != recordID {
				continue
			}
			if !r.Deleted || r.Version != 1 || len(r.Ciphertext) != 0 {
				t.Fatalf("record=%+v", r)
			}
			return
		}
		t.Fatalf("record %s not found in %+v", recordID, pulled.Records)
	})
}

func TestPushRejectsEmptyCiphertext(t *testing.T) {
	store := requireSuite(t).Store
	ctx := context.Background()

	userID, err := store.CreateUser(ctx, unique("store-empty-cipher"), nil)
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	_, err = store.PushChanges(ctx, userID, []postgresadapter.Change{{
		RecordID:    unique("active"),
		BaseVersion: 0,
		Ciphertext:  nil,
	}})
	if err == nil || !strings.Contains(err.Error(), "требуется шифротекст") {
		t.Fatalf("err=%v, want missing ciphertext", err)
	}

	pulled, err := store.PullChanges(ctx, userID, 0, 100, testPullBudgetSize)
	if err != nil {
		t.Fatalf("PullChanges: %v", err)
	}
	if len(pulled.Records) != 0 {
		t.Fatalf("Pull=%+v, want empty", pulled.Records)
	}
}
