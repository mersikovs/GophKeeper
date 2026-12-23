package grpcadapter

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/mersikovs/GophKeeper/internal/server/app"
	"github.com/mersikovs/GophKeeper/internal/server/auth"
)

// appStatusError преобразует ошибку приложения в gRPC-статус.
func appStatusError(ctx context.Context, method string, err error) error {
	if appErr, ok := errors.AsType[*app.Error](err); ok {
		switch appErr.Code {
		case app.CodeInvalidArgument:
			return status.Error(codes.InvalidArgument, appErr.Message)
		case app.CodeAlreadyExists:
			return status.Error(codes.AlreadyExists, appErr.Message)
		case app.CodeUnauthenticated:
			return status.Error(codes.Unauthenticated, appErr.Message)
		case app.CodePermissionDenied:
			return status.Error(codes.PermissionDenied, appErr.Message)
		case app.CodeNotFound:
			return status.Error(codes.NotFound, appErr.Message)
		case app.CodeResourceExhausted:
			return status.Error(codes.ResourceExhausted, appErr.Message)
		case app.CodeInternal:
			logInternal(ctx, method, appErr.Err)
			return status.Error(codes.Internal, appErr.Message)
		}
	}
	logInternal(ctx, method, err)
	return status.Error(codes.Internal, "внутренняя ошибка")
}

// logInternal пишет внутреннюю ошибку RPC в slog
func logInternal(ctx context.Context, method string, cause error) {
	userID, _ := auth.UserID(ctx)
	slog.Error("rpc internal error", "method", method, "user_id", userID, "err", cause)
}
