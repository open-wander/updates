// Command updates serves the product files and release redirects over plain
// HTTP. It is meant to sit behind a TLS-terminating proxy.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/open-wander/updates/internal/counts"
	"github.com/open-wander/updates/internal/service"
)

const (
	defaultListen   = ":8080"
	defaultSource   = "https://raw.githubusercontent.com/open-wander/updates/main"
	defaultInterval = 10 * time.Minute
	defaultDB       = "/data/updates.db"
	rollupInterval  = time.Hour

	startupAttempts = 5
	startupWindow   = 60 * time.Second
	shutdownTimeout = 10 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, nil)
	stop()
	os.Exit(code)
}

// startupBackoff waits 1s, 2s, 4s ... between startup attempts. Tests replace
// it so they never sleep.
var startupBackoff = func(ctx context.Context, n int) error {
	t := time.NewTimer(time.Second << (n - 1))
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func envOr(getenv func(string) string, key, def string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return def
}

// run returns 0 after a clean shutdown, 1 when the service cannot start or
// serve, and 2 on a usage error. ready, when not nil, receives the listening
// address once the server accepts connections.
func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer, ready chan<- net.Addr) int {
	logger := slog.New(slog.NewJSONHandler(stdout, nil))

	interval, err := time.ParseDuration(envOr(getenv, "UPDATES_RELOAD_INTERVAL", defaultInterval.String()))
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid UPDATES_RELOAD_INTERVAL")
		return 2
	}
	fs := flag.NewFlagSet("updates", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	listen := fs.String("listen", envOr(getenv, "UPDATES_LISTEN", defaultListen), "listen address (UPDATES_LISTEN)")
	source := fs.String("source", envOr(getenv, "UPDATES_SOURCE", defaultSource),
		"https base URL or file:// directory holding v1/<product>/latest.json (UPDATES_SOURCE); "+
			"the service refuses to start until every product file is available there")
	dbPath := fs.String("db", envOr(getenv, "UPDATES_DB", defaultDB), "SQLite database for the check counts (UPDATES_DB); its directory must exist")
	sourceDir := fs.String("source-dir", "", "local directory holding v1/<product>/latest.json; overrides -source")
	fs.DurationVar(&interval, "reload-interval", interval, "how often to reload the product files (UPDATES_RELOAD_INTERVAL)")
	if err := fs.Parse(args); err != nil || interval <= 0 {
		return 2
	}

	src, err := service.NewSource(*source, *sourceDir, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	store := service.NewStore(src, logger)

	db, err := counts.Open(ctx, *dbPath)
	if err != nil {
		// Open's error text is fixed and never carries the path or values.
		logger.Error("database open failed")
		return 1
	}
	// Deferred first so it runs last, after the rollup goroutine has stopped.
	defer func() {
		if err := db.Close(); err != nil {
			logger.Error("database close failed")
		}
	}()

	startCtx, cancel := context.WithTimeout(ctx, startupWindow)
	err = store.Startup(startCtx, startupAttempts, startupBackoff)
	cancel()
	if err != nil {
		// The error names the product and the failure class only.
		logger.Error("startup failed", "error", err.Error())
		return 1
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		logger.Error("listen failed")
		return 1
	}
	srv := service.NewHTTPServer(*listen, service.NewServer(store, db, logger).Handler())
	logger.Info("listening", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr()
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	go store.Run(ctx, ticker.C)

	rollCtx, stopRollup := context.WithCancel(ctx)
	rollTicker := time.NewTicker(rollupInterval)
	defer rollTicker.Stop()
	rollDone := make(chan struct{})
	go func() {
		defer close(rollDone)
		db.Run(rollCtx, rollTicker.C, time.Now, logger)
	}()
	defer func() {
		stopRollup()
		<-rollDone
	}()

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve failed")
			return 1
		}
	case <-ctx.Done():
	}
	shutCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutCtx); err != nil {
		logger.Error("shutdown failed")
		return 1
	}
	return 0
}
