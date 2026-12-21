package integration

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/domain"
	pb "github.com/mersikovs/GophKeeper/internal/gophkeeper/proto/gophkeeperv1"
	postgresadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/postgres"
)

func TestGRPCEndToEnd(t *testing.T) {
	suite := requireSuite(t)
	client, addr := suite.newGRPCClient(t, time.Hour)
	ctx := context.Background()

	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}

	login := unique("alice")
	password := "correct horse battery staple"

	var token string
	var userID int64
	var loginToken string

	t.Run("register", func(t *testing.T) {
		gotToken, gotUserID, err := client.Register(ctx, login, password)
		if err != nil {
			t.Fatalf("Register() error = %v", err)
		}
		if gotToken == "" || gotUserID <= 0 {
			t.Fatalf("Register() = (%q, %d), want token and positive user id", gotToken, gotUserID)
		}
		token = gotToken
		userID = gotUserID
	})

	t.Run("register errors", func(t *testing.T) {
		tests := []struct {
			name  string
			login string
		}{
			{name: "short login", login: "ab"},
			{name: "duplicate login", login: login},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if _, _, err := client.Register(ctx, tt.login, password); err == nil {
					t.Fatal("Register() error = nil, want error")
				}
			})
		}
	})

	t.Run("login errors", func(t *testing.T) {
		tests := []struct {
			name     string
			login    string
			password string
		}{
			{name: "unknown user", login: unique("missing"), password: password},
			{name: "wrong password", login: login, password: "wrong password"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if _, _, err := client.Login(ctx, tt.login, tt.password); !errors.Is(err, grpcclient.ErrServerAuthFailed) {
					t.Fatalf("Login() error = %v, want ErrServerAuthFailed", err)
				}
			})
		}
	})

	t.Run("login and logout", func(t *testing.T) {
		gotToken, gotUserID, err := client.Login(ctx, login, password)
		if err != nil {
			t.Fatalf("Login() error = %v", err)
		}
		if gotToken == "" || gotUserID != userID {
			t.Fatalf("Login() = (%q, %d), want user id %d", gotToken, gotUserID, userID)
		}
		loginToken = gotToken
		if err := client.Logout(ctx, loginToken); err != nil {
			t.Fatalf("Logout() error = %v", err)
		}
		if err := client.Ack(ctx, loginToken, "device-1", 1); err == nil {
			t.Fatal("Ack() with logged out token error = nil, want error")
		}
	})

	deviceID := unique("device")

	t.Run("sync flow", func(t *testing.T) {
		firstCipher := []byte("first secret")
		pushed, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
			RecordID:    "rec-1",
			BaseVersion: 0,
			Ciphertext:  firstCipher,
		}})
		if err != nil {
			t.Fatalf("Push() error = %v", err)
		}
		if len(pushed.Results) != 1 || !pushed.Results[0].Accepted || pushed.Results[0].Version != 1 || pushed.Results[0].ChangeSeq <= 0 {
			t.Fatalf("Push() = %+v, want accepted version 1", pushed)
		}
		firstSeq := pushed.Results[0].ChangeSeq

		page, err := client.Pull(ctx, token, deviceID, 0)
		if err != nil {
			t.Fatalf("Pull() error = %v", err)
		}
		if len(page.Records) != 1 || page.Records[0].RecordID != "rec-1" || !bytes.Equal(page.Records[0].Ciphertext, firstCipher) || page.NextSeq != firstSeq {
			t.Fatalf("Pull() = %+v, want rec-1 at seq %d", page, firstSeq)
		}

		state, err := client.State(ctx, token, deviceID, 0)
		if err != nil {
			t.Fatalf("State() error = %v", err)
		}
		if state.ServerActiveRecords != 1 || state.ServerTotalRecords != 1 || state.LatestChangeSeq != firstSeq || state.ChangesSince != 1 {
			t.Fatalf("State() = %+v, want one active record at seq %d", state, firstSeq)
		}

		conflict, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
			RecordID:    "rec-1",
			BaseVersion: 0,
			Ciphertext:  []byte("stale"),
		}})
		if err != nil {
			t.Fatalf("conflicting Push() error = %v", err)
		}
		if len(conflict.Results) != 1 || conflict.Results[0].Accepted || conflict.Results[0].Version != 1 || !bytes.Equal(conflict.Results[0].Ciphertext, firstCipher) {
			t.Fatalf("conflicting Push() = %+v, want rejected with current record", conflict)
		}

		updated, err := client.Push(ctx, token, deviceID, []domain.RecordChange{{
			RecordID:    "rec-1",
			BaseVersion: 1,
			Ciphertext:  []byte("second secret"),
		}})
		if err != nil {
			t.Fatalf("update Push() error = %v", err)
		}
		if len(updated.Results) != 1 || !updated.Results[0].Accepted || updated.Results[0].Version != 2 || updated.Results[0].ChangeSeq <= firstSeq {
			t.Fatalf("update Push() = %+v, want accepted version 2", updated)
		}

		if err := client.Ack(ctx, token, deviceID, updated.Results[0].ChangeSeq); err != nil {
			t.Fatalf("Ack() error = %v", err)
		}
	})

	t.Run("sync errors", func(t *testing.T) {
		tests := []struct {
			name string
			call func() error
		}{
			{
				name: "push without device",
				call: func() error {
					_, err := client.Push(ctx, token, "", []domain.RecordChange{{RecordID: "rec-1", Ciphertext: []byte("x")}})
					return err
				},
			},
			{
				name: "pull without device",
				call: func() error {
					_, err := client.Pull(ctx, token, "", 0)
					return err
				},
			},
			{
				name: "ack without device",
				call: func() error {
					return client.Ack(ctx, token, "", 1)
				},
			},
			{
				name: "state without device",
				call: func() error {
					_, err := client.State(ctx, token, "", 0)
					return err
				},
			},
			{
				name: "revoke unknown device",
				call: func() error {
					return client.RevokeDevice(ctx, token, unique("missing"))
				},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if err := tt.call(); err == nil {
					t.Fatal("call error = nil, want error")
				}
			})
		}
	})

	blobContent := bytes.Repeat([]byte("0123456789abcdef"), 40*1024)
	uploadPath := filepath.Join(t.TempDir(), "upload.bin")
	if err := os.WriteFile(uploadPath, blobContent, 0600); err != nil {
		t.Fatalf("write upload file: %v", err)
	}

	t.Run("blob flow", func(t *testing.T) {
		blobID := unique("blob")
		if err := client.UploadBlob(ctx, token, blobID, uploadPath); err != nil {
			t.Fatalf("UploadBlob() error = %v", err)
		}
		size, err := suite.Store.GetBlobSize(ctx, userID, blobID)
		if err != nil {
			t.Fatalf("GetBlobSize() error = %v", err)
		}
		if size != int64(len(blobContent)) {
			t.Fatalf("blob size = %d, want %d", size, len(blobContent))
		}

		downloadPath := filepath.Join(t.TempDir(), "download.bin")
		if err := client.DownloadBlob(ctx, token, blobID, downloadPath); err != nil {
			t.Fatalf("DownloadBlob() error = %v", err)
		}
		// #nosec G304 -- это не ввод пользователя, тестовая директория.
		got, err := os.ReadFile(downloadPath)
		if err != nil {
			t.Fatalf("read downloaded file: %v", err)
		}
		if !bytes.Equal(got, blobContent) {
			t.Fatal("downloaded blob content differs")
		}
		if err := client.DownloadBlob(ctx, token, blobID, downloadPath); err != nil {
			t.Fatalf("second DownloadBlob() error = %v", err)
		}

		resumePath := filepath.Join(t.TempDir(), "nested", "resume.bin")
		partPath := resumePath + ".part"
		if err := os.MkdirAll(filepath.Dir(partPath), 0700); err != nil {
			t.Fatalf("MkdirAll: %v", err)
		}
		if err := os.WriteFile(partPath, blobContent[:len(blobContent)/2], 0600); err != nil {
			t.Fatalf("write part file: %v", err)
		}
		if err := client.DownloadBlob(ctx, token, blobID, resumePath); err != nil {
			t.Fatalf("resume DownloadBlob() error = %v", err)
		}
		// #nosec G304 -- это не ввод пользователя, тестовая директория.
		resumed, err := os.ReadFile(resumePath)
		if err != nil {
			t.Fatalf("read resumed file: %v", err)
		}
		if !bytes.Equal(resumed, blobContent) {
			t.Fatal("resumed blob content differs")
		}

		rawClient, rawCtx := newRawBlobClient(t, addr, token)
		if _, err := rawClient.Delete(rawCtx, &pb.DeleteBlobRequest{BlobId: blobID}); err != nil {
			t.Fatalf("raw Delete() error = %v", err)
		}
		if _, err := suite.Store.GetBlobSize(ctx, userID, blobID); !errors.Is(err, postgresadapter.ErrBlobNotFound) {
			t.Fatalf("GetBlobSize() after delete error = %v, want ErrBlobNotFound", err)
		}
	})

	t.Run("blob errors", func(t *testing.T) {
		emptyPath := filepath.Join(t.TempDir(), "empty.bin")
		if err := os.WriteFile(emptyPath, nil, 0600); err != nil {
			t.Fatalf("write empty file: %v", err)
		}
		if err := client.UploadBlob(ctx, token, unique("empty-blob"), emptyPath); err != nil {
			t.Fatalf("UploadBlob(empty) error = %v", err)
		}

		tests := []struct {
			name string
			call func() error
		}{
			{
				name: "upload invalid blob id",
				call: func() error {
					return client.UploadBlob(ctx, token, "bad id!", uploadPath)
				},
			},
			{
				name: "download missing blob",
				call: func() error {
					return client.DownloadBlob(ctx, token, unique("missing-blob"), filepath.Join(t.TempDir(), "missing.bin"))
				},
			},
			{
				name: "download invalid blob id",
				call: func() error {
					return client.DownloadBlob(ctx, token, "bad id!", filepath.Join(t.TempDir(), "invalid.bin"))
				},
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if err := tt.call(); err == nil {
					t.Fatal("call error = nil, want error")
				}
			})
		}
	})

	t.Run("revoke device", func(t *testing.T) {
		if err := client.RevokeDevice(ctx, token, deviceID); err != nil {
			t.Fatalf("RevokeDevice() error = %v", err)
		}
		if _, err := client.Pull(ctx, token, deviceID, 0); err == nil {
			t.Fatal("Pull() with revoked device error = nil, want error")
		}
	})

	t.Run("unauthenticated calls", func(t *testing.T) {
		tests := []struct {
			name  string
			token string
		}{
			{name: "empty token", token: ""},
			{name: "invalid token", token: "invalid-token"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				if _, err := client.Pull(ctx, tt.token, unique("device"), 0); err == nil {
					t.Fatal("Pull() error = nil, want error")
				}
				if err := client.Logout(ctx, tt.token); err == nil {
					t.Fatal("Logout() error = nil, want error")
				}
			})
		}
	})

	t.Run("logout all", func(t *testing.T) {
		if err := client.LogoutAll(ctx, token); err != nil {
			t.Fatalf("LogoutAll() error = %v", err)
		}
		if _, err := client.State(ctx, token, unique("device"), 0); err == nil {
			t.Fatal("State() after LogoutAll error = nil, want error")
		}
	})
}
