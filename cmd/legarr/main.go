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

	"github.com/felipecaninnovaes/legarr/internal/arr"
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

const defaultAddr = ":6868"

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(context.Background(), os.Getenv("LEGARR_ADDR"), os.Stderr))
	}
	if err := run(); err != nil {
		slog.Error("legarr stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	addr := os.Getenv("LEGARR_ADDR")
	if addr == "" {
		addr = defaultAddr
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
		slog.Info("legarr listening", "addr", addr, "version", version)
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
	slog.Info("legarr stopped")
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
	instances, rescanners := arrInstances(cfg.Instances)
	if missing := cfg.Missing(); len(missing) > 0 {
		log.Warn("legarr is not configured; translations are disabled", "missing", missing, "path", path)
		return &app{handler: httpapi.NewHandler(httpapi.Options{Static: static, Missing: missing, Instances: instances})}, nil
	}

	tr := cfg.Translator
	runner := &translation.Runner{
		Prober:     newProber(),
		Translator: openai.New(tr.BaseURL, tr.APIKey.Reveal(), tr.Model, tr.Timeout),
		Languages:  cfg.SourceLanguages,
		Batch:      translation.BatchOptions{Size: tr.BatchSize, RetryDelay: retryDelay},
	}
	svc := translation.NewService(runner, rescanners, cfg.MediaRoots, log)
	names := make([]string, len(instances))
	for i, in := range instances {
		names[i] = in.Name
	}
	log.Info("translations enabled",
		"media_roots", cfg.MediaRoots, "source_languages", cfg.SourceLanguages,
		"base_url", tr.BaseURL, "model", tr.Model, "batch_size", tr.BatchSize, "instances", names)
	return &app{
		handler: httpapi.NewHandler(httpapi.Options{Static: static, Translations: svc, Instances: instances}),
		service: svc,
	}, nil
}

// arrInstances splits each configured instance into what the webhook route
// checks and the client that asks it to rescan.
func arrInstances(cfg []config.Instance) ([]httpapi.Instance, arr.Rescanners) {
	instances := make([]httpapi.Instance, 0, len(cfg))
	rescanners := arr.Rescanners{}
	for _, in := range cfg {
		mappings := make([]arr.PathMapping, len(in.PathMappings))
		for i, m := range in.PathMappings {
			mappings[i] = arr.PathMapping{From: m.From, To: m.To}
		}
		instances = append(instances, httpapi.Instance{
			Name: in.Name, Type: in.Type, Token: in.WebhookToken.Reveal(), PathMappings: mappings,
		})
		rescanners[in.Name] = arr.New(in.Type, in.URL, in.APIKey.Reveal(), arr.RescanTimeout)
	}
	return instances, rescanners
}
