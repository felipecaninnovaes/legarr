package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/config"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// runApp starts the worker of a. stop shuts it down and closes the database.
func runApp(t *testing.T, a *app) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.service.Run(ctx); close(done) }()
	stop = sync.OnceFunc(func() {
		cancel()
		<-done
		if err := a.close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(stop)
	return stop
}

func readDatabase(t *testing.T, configDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(configDir, sqlite.FileName))
	if err != nil || len(data) == 0 {
		t.Fatalf("read database: %d bytes, %v", len(data), err)
	}
	return string(data)
}

// configured returns a config directory for a translator at baseURL and its
// media root, holding each video with an English subtitle next to it.
func configured(t *testing.T, baseURL string, videos ...string) (dir, media string) {
	t.Helper()
	media, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	files := map[string]string{
		filepath.Join(dir, config.FileName): "media_roots: [" + media + "]\ntranslator:\n  base_url: " + baseURL + "/v1\n  model: m\n" +
			"instances:\n  - name: tv\n    type: sonarr\n    url: http://sonarr.invalid\n    api_key: k\n",
	}
	for _, v := range videos {
		files[filepath.Join(media, v+".mkv")] = "v"
		files[filepath.Join(media, v+".en.srt")] = "1\n00:00:01,000 --> 00:00:02,000\nHello\n"
	}
	for path, data := range files {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(swap(&newProber, func() translation.Prober { return noTracks{} }))
	t.Cleanup(swap(&retryDelay, 0))
	return dir, media
}

// seed adds jobs to the database in dir, as a previous run left them.
func seed(t *testing.T, dir string, jobs ...translation.Job) {
	t.Helper()
	withStore(t, dir, func(st *sqlite.Store) {
		for _, j := range jobs {
			if err := st.Insert(context.Background(), j); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func withStore(t *testing.T, dir string, f func(*sqlite.Store)) {
	t.Helper()
	st, err := sqlite.Open(context.Background(), filepath.Join(dir, sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	f(st)
}

func storedJob(t *testing.T, dir, id string) (j translation.Job) {
	t.Helper()
	withStore(t, dir, func(st *sqlite.Store) {
		var found bool
		var err error
		if j, found, err = st.Get(context.Background(), id); err != nil || !found {
			t.Fatalf("job %s: %v, %v", id, found, err)
		}
	})
	return j
}

func startApp(t *testing.T, dir string) *app {
	t.Helper()
	a, err := newApp(context.Background(), dir, static, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// CA2: after a restart the API answers the same body.
func TestRestartKeepsJobs(t *testing.T) {
	dir, media := configured(t, "http://translator.invalid")
	at := time.Date(2026, 12, 28, 10, 0, 0, 123456789, time.UTC)
	seed(t, dir, translation.Job{
		ID: "webhook", Path: filepath.Join(media, "a.mkv"), Status: translation.StatusDone, Output: filepath.Join(media, "a.pt-BR.srt"),
		Source:         &translation.Candidate{Language: "eng", Kind: translation.KindEmbedded, Track: 2},
		TranslatedCues: 120, TotalCues: 120, CreatedAt: at, FinishedAt: at.Add(time.Minute),
		Trigger: &translation.Trigger{Instance: "tv", Event: "Download", Kind: translation.TriggerSeries, ItemID: 42},
		Rescan:  &translation.Rescan{Status: translation.RescanOK},
	})
	var bodies []string
	for i := range 2 {
		a := startApp(t, dir)
		if i == 0 {
			createAccount(t, a)
		}
		stop := runApp(t, a)
		code, body := request(t, a.handler, http.MethodGet, "/api/translations/webhook", "")
		if code != http.StatusOK {
			t.Fatalf("GET = %d %s", code, body)
		}
		bodies = append(bodies, body)
		stop()
	}
	if bodies[0] != bodies[1] {
		t.Errorf("before %s\nafter  %s", bodies[0], bodies[1])
	}
	for _, want := range []string{
		`"trigger":{"instance":"tv","event":"Download","series_id":42}`, `"rescan":{"status":"ok"}`,
		`"source":{"language":"eng","kind":"embedded","track":2}`, `"total_cues":120`, `"created_at":"2026-12-28T10:00:00.123456789Z"`,
	} {
		if !strings.Contains(bodies[0], want) {
			t.Errorf("body lacks %s:\n%s", want, bodies[0])
		}
	}
}

// CA9: a damaged database stops startup, naming the file and leaving it as
// it is, even while legarr is unconfigured.
func TestInvalidDatabaseStops(t *testing.T) {
	configuredDir, _ := configured(t, "http://translator.invalid")
	for _, dir := range []string{t.TempDir(), configuredDir} {
		path := filepath.Join(dir, sqlite.FileName)
		content := []byte(strings.Repeat("garbage ", 1000))
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		err := serve(context.Background(), "127.0.0.1:0", dir, static, slog.New(slog.DiscardHandler))
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("err = %v, want it to name %s", err, path)
		}
		if got, _ := os.ReadFile(path); !bytes.Equal(got, content) {
			t.Error("the file changed")
		}
	}
}

// blockingProvider holds every call until the client goes away, reporting
// when the first one arrives.
func blockingProvider(t *testing.T) (url string, called <-chan struct{}) {
	t.Helper()
	ch := make(chan struct{})
	once := sync.OnceFunc(func() { close(ch) })
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		once()
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	return srv.URL, ch
}

func queuedJob(id, path string) translation.Job {
	return translation.Job{ID: id, Path: path, Status: translation.StatusQueued, CreatedAt: time.Now().UTC()}
}

// CA5: SIGTERM (a done context) during a translation leaves the job queued
// and no temporary file, and the server stops without an error.
func TestShutdownRequeues(t *testing.T) {
	url, called := blockingProvider(t)
	dir, media := configured(t, url, "a", "b")
	seed(t, dir, queuedJob("a", filepath.Join(media, "a.mkv")), queuedJob("b", filepath.Join(media, "b.mkv")))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stopped := make(chan error, 1)
	go func() {
		stopped <- serve(ctx, "127.0.0.1:0", dir, static, slog.New(slog.DiscardHandler))
	}()
	select {
	case <-called:
	case err := <-stopped:
		t.Fatalf("serve stopped early: %v", err)
	}
	cancel()
	if err := <-stopped; err != nil {
		t.Errorf("serve = %v", err)
	}
	for _, id := range []string{"a", "b"} {
		if j := storedJob(t, dir, id); j.Status != translation.StatusQueued || j.Interruptions != 0 {
			t.Errorf("job %s = %+v, want queued without interruptions", id, j)
		}
	}
	entries, err := os.ReadDir(media)
	if err != nil || len(entries) != 4 {
		t.Errorf("media dir = %v, %v; want only the 4 original files", entries, err)
	}
}

// A port in use stops legarr before it touches the queue.
func TestPortInUseStartsNoJob(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	dir, media := configured(t, "http://translator.invalid", "a")
	running := queuedJob("a", filepath.Join(media, "a.mkv"))
	running.Status = translation.StatusRunning
	seed(t, dir, running)
	if err := serve(context.Background(), ln.Addr().String(), dir, static, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("serve succeeded on a port in use")
	}
	if j := storedJob(t, dir, "a"); j.Status != translation.StatusRunning || j.Interruptions != 0 {
		t.Errorf("job = %+v, want it untouched", j)
	}
}
