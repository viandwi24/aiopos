// Command seed fills a local or staging database with the demo data of docs/qa/seed-spec.md: an
// owner with two shops, staff with PINs, a paired demo tablet and the café's menu.
//
//	seed          create what is missing (safe to run again)
//	seed reset    delete the seed businesses and accounts, then create them again
//	seed wipe     delete them only
//
// Passwords and PINs come from the environment (env.go), never from this repository. The command
// refuses to run when APP_ENV=production.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"pos/api/internal/core/catalog"
	"pos/api/internal/core/platform"
	"pos/api/internal/platform/auth"
	"pos/api/internal/platform/db"
	"pos/api/internal/platform/storage"
	"pos/api/internal/platform/tenant"
)

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string, out io.Writer) error {
	cmd := "apply"
	if len(args) > 0 {
		cmd = args[0]
	}
	if len(args) > 1 || (cmd != "apply" && cmd != "reset" && cmd != "wipe") {
		return errors.New("usage: seed [apply|reset|wipe]")
	}
	if err := CheckEnvironment(getenv("APP_ENV")); err != nil {
		return err
	}
	url := strings.TrimSpace(getenv("DATABASE_URL"))
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}

	var sec Secrets
	if cmd != "wipe" {
		var err error
		if sec, err = LoadSecrets(getenv); err != nil {
			return fmt.Errorf("environment:\n%w", err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	if cmd == "reset" || cmd == "wipe" {
		conn, err := pgx.Connect(ctx, url)
		if err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		err = Wipe(ctx, conn, out)
		conn.Close(context.WithoutCancel(ctx))
		if err != nil {
			return fmt.Errorf("wipe: %w", err)
		}
	}
	if cmd == "wipe" {
		return nil
	}

	pool, err := db.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	runner := tenant.New(pool)
	s := &Seeder{Runner: runner, Catalog: catalog.New(runner), Secrets: sec, Argon: auth.DefaultArgon, Out: out}
	// Pictures and logos need a file store. STORAGE_DRIVER and STORAGE_LOCAL_DIR are the API's own settings
	// (no secrets); with the driver unset the parity demo simply has no pictures.
	s.AccountingSecret = []byte(strings.TrimSpace(getenv("ACCOUNTING_SYNC_SECRET")))
	s.AccountingKeyID = strings.TrimSpace(getenv("ACCOUNTING_SYNC_SECRET_KEY_ID"))
	if driver := strings.TrimSpace(getenv("STORAGE_DRIVER")); driver == storage.DriverLocal {
		store, err := storage.Open(storage.Config{Driver: driver, LocalDir: strings.TrimSpace(getenv("STORAGE_LOCAL_DIR"))})
		if err != nil {
			return fmt.Errorf("file storage: %w", err)
		}
		s.Files = platform.NewFiles(runner, store, 0)
		s.Blobs = store
	}
	if err := s.Apply(ctx); err != nil {
		return err
	}
	fmt.Fprintln(out, "selesai")
	return nil
}
