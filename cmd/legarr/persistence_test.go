package main

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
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
	for range 2 {
		a := startApp(t, dir)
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
