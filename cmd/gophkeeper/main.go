// Command gophkeeper запускает терминальный клиент GophKeeper.
//
// Разбирает конфигурацию, берёт блокировку единственного экземпляра, открывает
// локальную SQLite-базу, очищает устаревшие временные файлы, создаёт gRPC-клиент
// и передаёт управление TUI.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"golang.design/x/clipboard"

	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/fs"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/grpcclient"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/adapter/protocodec"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/config"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/store"
	"github.com/mersikovs/GophKeeper/internal/gophkeeper/ui"
	"github.com/mersikovs/GophKeeper/internal/shared/buildinfo"
	"github.com/mersikovs/GophKeeper/internal/shared/fsutil"
	"github.com/mersikovs/GophKeeper/internal/shared/paths"

	"github.com/dvislobokov/shost/single"
)

var (
	buildVersion, buildDate, buildCommit string
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() (err error) {
	bi := buildinfo.NewBuildInfo(buildVersion, buildDate, buildCommit)

	configPath, err := paths.ConfigPath()
	if err != nil {
		return err
	}
	cfg, err := config.Parse(os.Args[1:], os.Getenv, configPath, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	lockPath, err := paths.LockPath()
	if err != nil {
		return err
	}

	lock, err := single.Acquire(lockPath)
	if errors.Is(err, single.ErrAlreadyRunning) {
		return errors.New("GophKeeper уже запущен")
	}
	if err != nil {
		return fmt.Errorf("ошибка блокировки: %w", err)
	}
	defer func() { err = errors.Join(err, lock.Release()) }()

	if err := clipboard.Init(); err != nil {
		fmt.Fprintf(os.Stderr, "буфер обмена недоступен, копирование и вставка отключены: %v\n", err)
	}

	dbPath, err := paths.DBPath()
	if err != nil {
		return err
	}
	st, err := store.Open(dbPath)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, st.Close()) }()

	if dir, err := paths.AppDir(); err == nil {
		if removed, err := fsutil.CleanupAtomicTempFiles(dir); err != nil {
			fmt.Fprintf(os.Stderr, "ошибка очистки временных файлов: %v\n", err)
		} else if removed > 0 {
			fmt.Fprintf(os.Stderr, "удалено устаревших временных файлов: %d\n", removed)
		}
	}

	client, err := grpcclient.New(cfg.ServerAddr, grpcclient.Options{
		TLS:    cfg.TLS,
		CAFile: cfg.CAFile,
	})
	if err != nil {
		return err
	}
	defer func() {
		if cerr := client.Close(); cerr != nil {
			fmt.Fprintf(os.Stderr, "не удалось закрыть gRPC-соединение: %v\n", cerr)
		}
	}()

	return ui.Run(bi.String(), st, client, fs.Devices{}, protocodec.Codec{})
}
