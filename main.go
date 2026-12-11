// Command shin serves a small web dashboard for browsing and organizing
// the files in one folder.
//
//	go run . -root ~/Downloads
//
// then open http://127.0.0.1:8080
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"shin/internal/safepath"
	"shin/internal/server"
	"shin/web"
)

func main() {
	// main stays tiny: all real work lives in run, which returns an error.
	// That keeps os.Exit in exactly one place and lets deferred cleanup run.
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	rootDir := flag.String("root", ".", "folder to share with the dashboard")
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on")
	readOnly := flag.Bool("readonly", false, "browse and preview only: refuse every change")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))

	root, err := safepath.NewRoot(*rootDir)
	if err != nil {
		return fmt.Errorf("open shared folder: %w", err)
	}
	static, err := web.Static()
	if err != nil {
		return fmt.Errorf("load dashboard files: %w", err)
	}

	app := server.New(root, logger, static, server.Options{ReadOnly: *readOnly, YouTubeKey: os.Getenv("SHIN_YOUTUBE_KEY"), GitHubToken: os.Getenv("SHIN_GITHUB_TOKEN")})

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           app.Handler(),
		ReadHeaderTimeout: 5 * time.Second, // protects against slow-loris clients
	}

	// This context is cancelled when the user presses Ctrl+C.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app.StartBackground(ctx) // load caches and build the search index without delaying start-up

	// ListenAndServe blocks, so run it in a goroutine and report its result
	// through a channel.
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.ListenAndServe() }()

	logger.Info("dashboard running", "url", "http://"+*addr, "sharing", root.Dir())

	select {
	case err := <-serveErr:
		return err // the server failed to start or crashed
	case <-ctx.Done():
		logger.Info("shutting down")
	}

	// Give in-flight requests a few seconds to finish.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
