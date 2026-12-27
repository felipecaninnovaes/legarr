// Command legarr runs the legarr server.
package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/config"
	"github.com/felipecaninnovaes/legarr/internal/ffmpeg"
	"github.com/felipecaninnovaes/legarr/internal/httpapi"
	"github.com/felipecaninnovaes/legarr/internal/openai"
	"github.com/felipecaninnovaes/legarr/internal/translation"
	"github.com/felipecaninnovaes/legarr/web"
)

// Overridden in tests.
var (
	newProber  = func() translation.Prober { return ffmpeg.New() }
	retryDelay = 2 * time.Second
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

	a, err := newApp(config.Dir(), web.Dist(), slog.Default())
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           a.handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		if a.service != nil {
			a.service.Run(ctx)
		}
	}()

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
	<-workerDone // the running job sees ctx canceled; its temp file is removed
	return nil
}

// app is the wired server. service is nil while legarr is unconfigured.
type app struct {
	handler http.Handler
	service *translation.Service
}

// newApp loads the configuration from configDir and wires the adapters.
func newApp(configDir string, static fs.FS, log *slog.Logger) (*app, error) {
	cfg, created, err := config.Load(configDir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(configDir, config.FileName)
	if created {
		log.Info("created default configuration", "path", path)
	}
	if missing := cfg.Missing(); len(missing) > 0 {
		log.Warn("legarr is not configured; translations are disabled", "missing", missing, "path", path)
		return &app{handler: httpapi.NewHandler(httpapi.Options{Static: static, Missing: missing})}, nil
	}

	tr := cfg.Translator
	runner := &translation.Runner{
		Prober:     newProber(),
		Translator: openai.New(tr.BaseURL, tr.APIKey.Reveal(), tr.Model, tr.Timeout),
		Languages:  cfg.SourceLanguages,
		Batch:      translation.BatchOptions{Size: tr.BatchSize, RetryDelay: retryDelay},
	}
	svc := translation.NewService(runner, nil, cfg.MediaRoots, log)
	log.Info("translations enabled",
		"media_roots", cfg.MediaRoots, "source_languages", cfg.SourceLanguages,
		"base_url", tr.BaseURL, "model", tr.Model, "batch_size", tr.BatchSize)
	return &app{
		handler: httpapi.NewHandler(httpapi.Options{Static: static, Translations: svc}),
		service: svc,
	}, nil
}
