// Command server запускает сервер GophKeeper: загружает конфигурацию, создаёт
// контекст с обработкой SIGINT/SIGTERM и передаёт управление bootstrap.Run.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/mersikovs/GophKeeper/internal/server/bootstrap"
	"github.com/mersikovs/GophKeeper/internal/server/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		stop()
	}()

	if err := bootstrap.Run(ctx, cfg); err != nil {
		os.Exit(1)
	}
}
