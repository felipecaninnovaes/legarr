// Command legarr runs the legarr server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/arr"
	"github.com/felipecaninnovaes/legarr/internal/auth"
	"github.com/felipecaninnovaes/legarr/internal/config"
	"github.com/felipecaninnovaes/legarr/internal/ffmpeg"
	"github.com/felipecaninnovaes/legarr/internal/httpapi"
	"github.com/felipecaninnovaes/legarr/internal/openai"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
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
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "healthcheck":
			os.Exit(healthcheck(context.Background(), os.Getenv("LEGARR_ADDR"), os.Stderr))
		case "reset-auth":
			os.Exit(resetAuth(config.Dir(), os.Stdout, os.Stderr))
		}
	}
	if err := run(); err != nil {
		slog.Error("legarr stopped", "err", err)
		os.Exit(1)
	}
	slog.Info("legarr stopped")
}

func run() error {
	addr := os.Getenv("LEGARR_ADDR")
	if addr == "" {
		addr = defaultAddr
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serve(ctx, addr, config.Dir(), web.Dist(), slog.Default())
}

// serve runs legarr until ctx is done or the server fails. Either way the
// worker stops before the database closes, so a job cut short is saved.
func serve(ctx context.Context, addr, configDir string, static fs.FS, log *slog.Logger) (err error) {
	// The port comes first: if it is taken, no job starts only to be
	// interrupted.
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	a, err := newApp(context.WithoutCancel(ctx), configDir, static, log)
	if err != nil {
		_ = ln.Close()
		return err
	}
	defer func() { err = errors.Join(err, a.close()) }()

	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		if a.service != nil {
			a.service.Run(workerCtx)
		}
	}()
	defer func() { stopWorker(); <-workerDone }()

	srv := &http.Server{Handler: a.handler, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		log.Info("legarr listening", "addr", addr, "version", version)
		errCh <- srv.Serve(ln)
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

// app is the wired server. service is nil while legarr is unconfigured.
type app struct {
	handler http.Handler
	service *translation.Service
	store   *sqlite.Store
}

// close releases the database; the service must have stopped.
func (a *app) close() error { return a.store.Close() }

// newApp loads the configuration from configDir, opens the database there
// and wires the adapters. The database opens even while legarr is
// unconfigured, so a problem with it shows on the first start.
func newApp(ctx context.Context, configDir string, static fs.FS, log *slog.Logger) (*app, error) {
	// First, so that a mistake here changes nothing on disk.
	proxies, err := httpapi.ParseTrustedProxies(os.Getenv("LEGARR_TRUSTED_PROXIES"))
	if err != nil {
		return nil, fmt.Errorf("LEGARR_TRUSTED_PROXIES: %w", err)
	}
	cfg, created, err := config.Load(configDir)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(configDir, config.FileName)
	if created {
		log.Info("created default configuration", "path", path)
	}
	store, err := sqlite.Open(ctx, filepath.Join(configDir, sqlite.FileName))
	if err != nil {
		return nil, err
	}
	account, err := openAuth(ctx, configDir, store, log)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	hosts := strings.FieldsFunc(os.Getenv("LEGARR_ALLOWED_HOSTS"), func(r rune) bool { return r == ',' || r == ' ' })
	instances, rescanners := arrInstances(cfg.Instances)
	options := httpapi.Options{Static: static, AllowedHosts: hosts, TrustedProxies: proxies, Auth: account, Instances: instances}
	if missing := cfg.Missing(); len(missing) > 0 {
		log.Warn("legarr is not configured; translations are disabled", "missing", missing, "path", path)
		options.Missing = missing
		return &app{
			handler: httpapi.NewHandler(options),
			store:   store,
		}, nil
	}

	tr := cfg.Translator
	runner := &translation.Runner{
		Prober:     newProber(),
		Translator: openai.New(tr.BaseURL, tr.APIKey.Reveal(), tr.Model, tr.Timeout),
		Languages:  cfg.SourceLanguages,
		Batch:      translation.BatchOptions{Size: tr.BatchSize, RetryDelay: retryDelay},
	}
	svc, err := translation.NewService(ctx, store, runner, rescanners, cfg.MediaRoots, log)
	if err != nil {
		_ = store.Close()
		return nil, err
	}
	names := make([]string, len(instances))
	for i, in := range instances {
		names[i] = in.Name
	}
	log.Info("translations enabled",
		"media_roots", cfg.MediaRoots, "source_languages", cfg.SourceLanguages,
		"base_url", tr.BaseURL, "model", tr.Model, "batch_size", tr.BatchSize, "instances", names)
	options.Translations = svc
	return &app{
		handler: httpapi.NewHandler(options),
		service: svc,
		store:   store,
	}, nil
}

// openAuth applies a pending `legarr reset-auth` and returns the account
// service.
func openAuth(ctx context.Context, configDir string, store *sqlite.Store, log *slog.Logger) (*auth.Service, error) {
	reset, err := auth.ApplyReset(ctx, configDir, store)
	if err != nil {
		return nil, fmt.Errorf("reset-auth: %w", err)
	}
	if reset {
		log.Info("the account and its sessions were deleted by reset-auth")
	}
	svc := auth.New(store, log)
	if _, found, err := svc.Username(ctx); err != nil {
		return nil, err
	} else if !found {
		log.Warn("legarr has no account yet: open it in a browser on the local network and create one")
	}
	return svc, nil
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
