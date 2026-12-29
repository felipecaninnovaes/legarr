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

	"github.com/felipecaninnovaes/legarr/internal/auth"
	"github.com/felipecaninnovaes/legarr/internal/config"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

var static = fstest.MapFS{"index.html": {Data: []byte("<html>legarr</html>")}}

// noTracks is a prober for videos without embedded subtitles.
type noTracks struct{}

func (noTracks) Tracks(context.Context, string) ([]translation.Track, error) { return nil, nil }
func (noTracks) Extract(context.Context, string, translation.Track) ([]byte, error) {
	return nil, nil
}

const testKey = "test-api-key"

// createAccount gives a an account with testKey, which request sends.
func createAccount(t *testing.T, a *app) {
	t.Helper()
	if err := a.store.CreateAccount(context.Background(), auth.Account{Username: "ana"}, auth.Session{}, testKey); err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, h http.Handler, method, target, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Api-Key", testKey)
	req.Host = "localhost"
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// CA25: an empty config dir gets a 0600 config.yaml; health works and
// translations answer 503 listing what is missing.
func TestUnconfiguredStartup(t *testing.T) {
	dir := t.TempDir()
	a, err := newApp(context.Background(), dir, static, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.close() }()
	// CA1 of spec 0004: so does the database.
	for _, name := range []string{config.FileName, sqlite.FileName} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v, %v", name, info, err)
		}
	}
	if a.service != nil {
		t.Error("service started while unconfigured")
	}
	if code, _ := request(t, a.handler, http.MethodGet, "/api/health", ""); code != http.StatusOK {
		t.Errorf("health = %d", code)
	}
	createAccount(t, a)
	code, body := request(t, a.handler, http.MethodPost, "/api/translations", `{"path": "/m/a.mkv"}`)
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
	_, err := newApp(context.Background(), dir, static, slog.New(slog.DiscardHandler))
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
	a, err := newApp(context.Background(), dir, static, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	createAccount(t, a)
	stop := runApp(t, a)

	var responses []string
	code, body := request(t, a.handler, http.MethodPost, "/api/translations", `{"path": "`+filepath.Join(media, "a.mkv")+`"}`)
	responses = append(responses, body)
	var job struct{ ID, Status, Reason string }
	if err := json.Unmarshal([]byte(body), &job); err != nil || code != http.StatusAccepted {
		t.Fatalf("POST = %d %s", code, body)
	}
	for deadline := time.Now().Add(5 * time.Second); job.Status != "failed" && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		_, body = request(t, a.handler, http.MethodGet, "/api/translations/"+job.ID, "")
		responses = append(responses, body)
		_ = json.Unmarshal([]byte(body), &job)
	}
	if job.Status != "failed" || !strings.Contains(job.Reason, "401") {
		t.Fatalf("job = %+v", job)
	}
	stop()
	for _, out := range append(responses, logs.String(), readDatabase(t, dir)) {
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

// CA2: an invalid instance stops startup with file and line.
func TestInvalidInstanceStops(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, config.FileName)
	content := "instances:\n  - name: music\n    type: lidarr\n    url: http://lidarr:8686\n    api_key: k\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := newApp(context.Background(), dir, static, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "[3:") {
		t.Errorf("err = %v", err)
	}
}

// CA16 and CA21 through the wired app: a Sonarr webhook is translated, the
// rescan reaches the *arr with its API key, and neither the key the *arr
// echoes back nor the webhook token shows up in logs or responses.
func TestWebhookWiredSecretsNeverLeak(t *testing.T) {
	const apiKey, token = "arr-key-segredo", "hook-token-segredo-0123456789abcdef"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"{\"1\": \"Olá\"}"}}]}`)
	}))
	defer provider.Close()
	calls := make(chan string, 10)
	sonarr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls <- r.Header.Get("X-Api-Key") + " " + string(body)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"message": "invalid key `+apiKey+`"}`)
	}))
	defer sonarr.Close()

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
	cfg := "media_roots: [" + media + "]\ntranslator:\n  base_url: " + provider.URL + "/v1\n  model: m\n" +
		"instances:\n  - name: tv\n    type: sonarr\n    url: " + sonarr.URL + "\n    api_key: " + apiKey +
		"\n    webhook_token: " + token + "\n    path_mappings:\n      - {from: /data/tv, to: " + media + "}\n"
	if err := os.WriteFile(filepath.Join(dir, config.FileName), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	defer swap(&newProber, func() translation.Prober { return noTracks{} })()
	var logs bytes.Buffer
	a, err := newApp(context.Background(), dir, static, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	stop := runApp(t, a)

	var responses []string
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/tv", strings.NewReader(`{"eventType":"Download","series":{"id":42},"episodeFile":{"path":"/data/tv/a.mkv"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("sonarr", token)
	a.handler.ServeHTTP(rec, req)
	responses = append(responses, rec.Body.String())
	var job struct {
		ID, Status string
		Rescan     *struct{ Status, Reason string }
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil || rec.Code != http.StatusAccepted {
		t.Fatalf("webhook = %d %s", rec.Code, rec.Body)
	}
	// CA10 of spec 0005: nobody created the account yet, and the job goes on
	// to its end.
	select {
	case got := <-calls:
		if got != apiKey+` {"name":"RescanSeries","seriesId":42}` {
			t.Errorf("rescan call = %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no rescan without an account")
	}
	createAccount(t, a)
	for deadline := time.Now().Add(5 * time.Second); (job.Rescan == nil || job.Rescan.Status == "pending") && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
		_, body := request(t, a.handler, http.MethodGet, "/api/translations/"+job.ID, "")
		responses = append(responses, body)
		_ = json.Unmarshal([]byte(body), &job)
	}
	if job.Status != "done" || job.Rescan == nil || job.Rescan.Status != "failed" || !strings.Contains(job.Rescan.Reason, "401") {
		t.Fatalf("job = %+v, rescan = %+v", job, job.Rescan)
	}
	stop() // the worker writes to logs
	if !strings.Contains(logs.String(), "rescan failed") {
		t.Errorf("no rescan warning in logs:\n%s", logs.String())
	}
	for _, out := range append(responses, logs.String(), readDatabase(t, dir)) {
		if strings.Contains(out, apiKey) || strings.Contains(out, token) {
			t.Errorf("secret leaked: %s", out)
		}
	}
}

// LEGARR_ALLOWED_HOSTS reaches the handler.
func TestAllowedHosts(t *testing.T) {
	t.Setenv("LEGARR_ALLOWED_HOSTS", " legarr.example.org, other.example.org ,")
	dir, _ := configured(t, "http://translator.invalid")
	a := startApp(t, dir)
	defer func() { _ = a.close() }()
	createAccount(t, a)
	for host, want := range map[string]int{"other.example.org": http.StatusOK, "legarr.example.org:443": http.StatusOK, "evil.example": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodGet, "/api/translations?state=active", nil)
		req.Host = host
		req.Header.Set("X-Api-Key", testKey)
		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Errorf("Host %s = %d, want %d", host, rec.Code, want)
		}
	}
}

// LEGARR_TRUSTED_PROXIES reaches the handler, with translations enabled or
// not: a trusted proxy cannot create the account without X-Forwarded-For.
func TestTrustedProxies(t *testing.T) {
	ready, _ := configured(t, "http://translator.invalid")
	for name, dir := range map[string]string{"configured": ready, "unconfigured": t.TempDir()} {
		for _, tt := range []struct {
			proxies string
			want    int
		}{{" 10.1.0.0/16, 127.0.0.1 ,", http.StatusForbidden}, {"", http.StatusCreated}} {
			t.Setenv("LEGARR_TRUSTED_PROXIES", tt.proxies)
			c := &client{t: t, app: startApp(t, dir)}
			if code, body := c.call(http.MethodPost, "/api/auth/setup", accountBody); code != tt.want {
				t.Errorf("%s, trusting %q: setup = %d %s, want %d", name, tt.proxies, code, body, tt.want)
			}
			if err := c.app.close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// CA2 of spec 0006: the start stops before it touches anything, and
// reset-auth does not care.
func TestInvalidTrustedProxies(t *testing.T) {
	for _, item := range []string{"traefik", "10.0.0.0/33", "0.0.0.0/0", "::/0"} {
		t.Setenv("LEGARR_TRUSTED_PROXIES", "10.0.0.1 "+item)
		dir := t.TempDir()
		var stdout, stderr bytes.Buffer
		if code := resetAuth(dir, &stdout, &stderr); code != 0 {
			t.Fatalf("reset-auth = %d %s", code, stderr.String())
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := serve(ctx, "127.0.0.1:0", dir, static, slog.New(slog.DiscardHandler))
		cancel()
		if err == nil || !strings.Contains(err.Error(), "LEGARR_TRUSTED_PROXIES") || !strings.Contains(err.Error(), `"`+item+`"`) {
			t.Errorf("%s: err = %v", item, err)
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 1 || files[0].Name() != "reset-auth.request" {
			t.Errorf("%s: files = %v, %v; want only the pending reset", item, files, err)
		}
	}
}
