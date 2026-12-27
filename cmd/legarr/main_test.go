package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/config"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

var static = fstest.MapFS{"index.html": {Data: []byte("<html>legarr</html>")}}

// noTracks is a prober for videos without embedded subtitles.
type noTracks struct{}

func (noTracks) Tracks(context.Context, string) ([]translation.Track, error) { return nil, nil }
func (noTracks) Extract(context.Context, string, translation.Track) ([]byte, error) {
	return nil, nil
}

func serve(t *testing.T, h http.Handler, method, target, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// CA25: an empty config dir gets a 0600 config.yaml; health works and
// translations answer 503 listing what is missing.
func TestUnconfiguredStartup(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(dir, static, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, config.FileName))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("config.yaml: %v, %v", info, err)
	}
	if a.service != nil {
		t.Error("service started while unconfigured")
	}
	if code, _ := serve(t, a.handler, http.MethodGet, "/api/health", ""); code != http.StatusOK {
		t.Errorf("health = %d", code)
	}
	code, body := serve(t, a.handler, http.MethodPost, "/api/translations", `{"path": "/m/a.mkv"}`)
	var resp struct{ Missing []string }
	_ = json.Unmarshal([]byte(body), &resp)
	if code != http.StatusServiceUnavailable || !slices.Equal(resp.Missing, []string{"translator.base_url", "translator.model", "media_roots"}) {
		t.Errorf("POST = %d %s", code, body)
	}
}

// CA27: invalid config stops startup with file and line.
func TestInvalidConfigFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, config.FileName)
	if err := os.WriteFile(path, []byte("translator:\n  model: m\n  batch_size: \"abc\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := newApp(dir, static, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "[3:") {
		t.Errorf("err = %v", err)
	}
}

// CA28: a provider that rejects the key and echoes it back must not leak it
// into logs, job reasons or API responses.
func TestSecretNeverLeaks(t *testing.T) {
	const key = "sk-segredo"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error": {"message": "Incorrect API key provided: `+key+`"}}`)
	}))
	defer provider.Close()

	media, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"a.mkv":    "v",
		"a.en.srt": "1\n00:00:01,000 --> 00:00:02,000\nHello\n",
	} {
		if err := os.WriteFile(filepath.Join(media, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	cfg := "media_roots: [" + media + "]\ntranslator:\n  base_url: " + provider.URL + "/v1\n  api_key: " + key + "\n  model: m\n"
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	defer swap(&newProber, func() translation.Prober { return noTracks{} })()
	defer swap(&retryDelay, 0)()
	var logs bytes.Buffer
	a, err := newApp(dir, static, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.service.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	var responses []string
	code, body := serve(t, a.handler, http.MethodPost, "/api/translations", `{"path": "`+filepath.Join(media, "a.mkv")+`"}`)
	responses = append(responses, body)
	var job struct{ ID, Status, Reason string }
	if err := json.Unmarshal([]byte(body), &job); err != nil || code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", code, body)
	}
	for deadline := time.Now().Add(5 * time.Second); job.Status != "failed" && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		_, body = serve(t, a.handler, http.MethodGet, "/api/translations/"+job.ID, "")
		responses = append(responses, body)
		_ = json.Unmarshal([]byte(body), &job)
	}
	if job.Status != "failed" || !strings.Contains(job.Reason, "401") {
		t.Fatalf("job = %+v", job)
	}
	for _, out := range append(responses, logs.String()) {
		if strings.Contains(out, key) {
			t.Errorf("key leaked: %s", out)
		}
	}
}

func swap[T any](p *T, v T) (restore func()) {
	old := *p
	*p = v
	return func() { *p = old }
}
