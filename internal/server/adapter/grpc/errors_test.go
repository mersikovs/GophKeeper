package grpcadapter

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/server/app"
	"github.com/mersikovs/GophKeeper/internal/server/auth"
)

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	old := slog.Default()
	var buf bytes.Buffer
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	return &buf
}

func TestAppStatusErrorLogsInternalCause(t *testing.T) {
	buf := captureLogs(t)
	ctx := auth.WithUserID(context.Background(), 7)
	err := appStatusError(ctx, "/gophkeeper.v1.SyncService/Push", &app.Error{
		Code:    app.CodeInternal,
		Message: "failed to push changes",
		Err:     errors.New("secret database detail"),
	})
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "failed to push changes" {
		t.Fatalf("err = %v, want Internal failed to push changes", err)
	}
	if strings.Contains(status.Convert(err).Message(), "secret database detail") {
		t.Fatal("safe client message must not contain internal cause")
	}
	log := buf.String()
	for _, want := range []string{"/gophkeeper.v1.SyncService/Push", "user_id=7", "secret database detail"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log %q does not contain %q", log, want)
		}
	}
}

func TestAppStatusErrorFallbackLogsAndHidesCause(t *testing.T) {
	buf := captureLogs(t)
	ctx := auth.WithUserID(context.Background(), 9)
	err := appStatusError(ctx, "/gophkeeper.v1.BlobService/Delete", errors.New("raw cause"))
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "внутренняя ошибка" {
		t.Fatalf("err = %v, want Internal внутренняя ошибка", err)
	}
	log := buf.String()
	for _, want := range []string{"/gophkeeper.v1.BlobService/Delete", "user_id=9", "raw cause"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log %q does not contain %q", log, want)
		}
	}
}

func TestAppStatusErrorNonInternalNotLogged(t *testing.T) {
	buf := captureLogs(t)
	err := appStatusError(context.Background(), "/gophkeeper.v1.BlobService/Delete", &app.Error{
		Code:    app.CodeNotFound,
		Message: "blob not found",
	})
	if status.Code(err) != codes.NotFound || status.Convert(err).Message() != "blob not found" {
		t.Fatalf("err = %v, want NotFound blob not found", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("unexpected logs: %q", buf.String())
	}
}
