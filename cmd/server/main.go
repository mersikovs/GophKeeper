// Command server запускает сервер GophKeeper: загружает конфигурацию, создаёт
// контекст с обработкой SIGINT/SIGTERM и передаёт управление bootstrap.Run.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/mersikovs/GophKeeper/internal/server/bootstrap"
	"github.com/mersikovs/GophKeeper/internal/server/config"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", "err", err)
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	return bootstrap.Run(ctx, cfg)
}
