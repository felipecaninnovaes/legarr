// Command legarr runs the legarr server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/httpapi"
	"github.com/felipecaninnovaes/legarr/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("legarr stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := os.Getenv("LEGARR_ADDR")
	if addr == "" {
		addr = ":6868"
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.NewHandler(httpapi.Options{Static: web.Dist()}),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		slog.Info("legarr listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errCh; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
