package bootstrap

import (
	"context"
	"log/slog"
	"time"

	grpcadapter "github.com/mersikovs/GophKeeper/internal/server/adapter/grpc"
)

func startPendingLoginGC(ctx context.Context, authService *grpcadapter.AuthService) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		cleanup := func() {
			n, err := authService.CleanupExpiredPending(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("failed to clean up expired login attempts", "err", err)
				}
				return
			}
			if n > 0 {
				slog.Info("removed expired login attempts", "count", n)
			}
		}
		cleanup()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	}()
	return done
}
