// Command daily-digest serves the news published by ai-digest as web pages.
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

	"github.com/d0u9/daily-digest/internal/config"
	"github.com/d0u9/daily-digest/internal/news"
	"github.com/d0u9/daily-digest/internal/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "daily-digest:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stderr io.Writer) error {
	c, err := config.Load(args, stderr)
	if err != nil {
		return err
	}
	log := newLogger(c.Log, stderr)
	source, err := news.Open(c.DataDir, log)
	if err != nil {
		return err
	}
	handler, err := web.New(source, os.DirFS(c.AssetsDir), c.Language, c.Remember.Duration, log)
	if err == nil {
		err = serve(ctx, c.Listen, c.Timeouts, handler, log)
	}
	return errors.Join(err, source.Close())
}

func newLogger(c config.Log, w io.Writer) *slog.Logger {
	options := &slog.HandlerOptions{Level: c.Level}
	if c.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, options))
	}
	return slog.New(slog.NewTextHandler(w, options))
}

// serve answers requests until ctx ends, then lets open ones finish.
func serve(ctx context.Context, address string, timeouts config.Timeouts, handler http.Handler, log *slog.Logger) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: timeouts.ReadHeader.Duration,
		WriteTimeout:      timeouts.Write.Duration,
		IdleTimeout:       timeouts.Idle.Duration,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	log.Info("listening", "address", listener.Addr().String())
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	deadline, cancel := context.WithTimeout(context.Background(), timeouts.Shutdown.Duration)
	defer cancel()
	return server.Shutdown(deadline)
}
