package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/arr"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

const (
	sonarrEpisode = "/data/tv/Show/Season 01/Show - S01E01.mkv"
	radarrMovie   = "/data/movies/Movie (2020)/Movie (2020).mkv"
)

// countingService counts webhook submissions that reach the service.
type countingService struct {
	*translation.Service
	triggered atomic.Int32
}

func (c *countingService) SubmitTriggered(path string, t translation.Trigger) (translation.Job, bool, error) {
	c.triggered.Add(1)
	return c.Service.SubmitTriggered(path, t)
}

type webhookAPI struct {
	handler http.Handler
	media   string
	svc     *countingService
}

// newWebhookAPI serves instances "tv" (sonarr, token tv-token), "movies"
// (radarr, token movies-token) and "notoken" (sonarr, no token) over a media
// root holding the episode and movie of the fixtures, mapped from /data.
func newWebhookAPI(t *testing.T, r translation.JobRunner, rs translation.Rescanner) webhookAPI {
	t.Helper()
	a := newAPIWithRescanner(t, r, rs)
	for _, p := range []string{sonarrEpisode, radarrMovie} {
		dst := filepath.Join(a.media, strings.TrimPrefix(p, "/data/"))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc := &countingService{Service: a.svc}
	instances := []Instance{
		{Name: "tv", Type: arr.Sonarr, Token: "tv-token", PathMappings: []arr.PathMapping{
			{From: "/data", To: "/mnt"},
			{From: "/data/tv", To: filepath.Join(a.media, "tv")},
		}},
		{Name: "movies", Type: arr.Radarr, Token: "movies-token", PathMappings: []arr.PathMapping{
			{From: "/data/movies", To: filepath.Join(a.media, "movies")},
		}},
		{Name: "notoken", Type: arr.Sonarr},
	}
	return webhookAPI{
		handler: NewHandler(Options{Static: testFS, Translations: svc, Instances: instances}),
		media:   a.media,
		svc:     svc,
	}
}

type hook struct {
	instance, user, pass string
	noAuth               bool
	contentType          string
	body                 []byte
}

func (a webhookAPI) send(t *testing.T, h hook) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/"+h.instance, bytes.NewReader(h.body))
	if !h.noAuth {
		req.SetBasicAuth(h.user, h.pass)
	}
	ct := h.contentType
	if ct == "" {
		ct = "application/json"
	}
	req.Header.Set("Content-Type", ct)
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	return rec
}

func decodeJob(t *testing.T, rec *httptest.ResponseRecorder) jobBody {
	t.Helper()
	var b jobBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("body %q: %v", rec.Body, err)
	}
	return b
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "arr", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func tvHook(body []byte) hook {
	return hook{instance: "tv", user: "sonarr", pass: "tv-token", body: body}
}

// CA4: every authentication failure looks the same and creates no job.
func TestWebhookAuth(t *testing.T) {
	a := newWebhookAPI(t, stubRunner{release: make(chan struct{})}, nil)
	body := fixture(t, "sonarr-download.json")

	if rec := a.send(t, tvHook(body)); rec.Code != http.StatusAccepted {
		t.Fatalf("valid credentials: %d %s", rec.Code, rec.Body)
	}
	if rec := a.send(t, hook{instance: "tv", user: "", pass: "tv-token", body: body}); rec.Code != http.StatusOK {
		t.Errorf("any username: %d %s", rec.Code, rec.Body) // dedup of the job above
	}
	before := a.svc.triggered.Load()

	var first string
	for _, h := range []hook{
		{instance: "tv", noAuth: true, body: body},
		{instance: "tv", user: "sonarr", pass: "wrong", body: body},
		{instance: "tv", user: "sonarr", pass: "", body: body},
		{instance: "tv", user: "radarr", pass: "movies-token", body: body},
		{instance: "missing", user: "sonarr", pass: "tv-token", body: body},
		{instance: "notoken", user: "sonarr", pass: "", body: body},
		{instance: "notoken", noAuth: true, body: body},
		{instance: "tv", noAuth: true, contentType: "text/plain", body: []byte("x")},
	} {
		rec := a.send(t, h)
		if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%+v: %d, WWW-Authenticate %q", h, rec.Code, rec.Header().Get("WWW-Authenticate"))
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%+v: body %q differs from %q", h, rec.Body, first)
		}
	}
	if n := a.svc.triggered.Load(); n != before {
		t.Errorf("%d submissions after failed auth", n-before)
	}
}

// CA5 and empty bodies.
func TestWebhookInput(t *testing.T) {
	a := newWebhookAPI(t, stubRunner{}, nil)
	big := append([]byte(`{"eventType":"Test","pad":"`), bytes.Repeat([]byte("a"), 2<<20)...)
	big = append(big, `"}`...)
	tests := []struct {
		name string
		h    hook
		want int
	}{
		{"text/plain", hook{instance: "tv", pass: "tv-token", contentType: "text/plain", body: fixture(t, "sonarr-test.json")}, http.StatusUnsupportedMediaType},
		{"2 MiB", tvHook(big), http.StatusBadRequest},
		{"malformed", tvHook([]byte(`{"eventType":`)), http.StatusBadRequest},
		{"empty", tvHook(nil), http.StatusBadRequest},
		{"no eventType", tvHook([]byte(`{"series":{"id":1}}`)), http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := a.send(t, tt.h)
			if rec.Code != tt.want || decodeJob(t, rec).Error == "" {
				t.Errorf("%d %s, want %d with an error", rec.Code, rec.Body, tt.want)
			}
		})
	}
	if n := a.svc.triggered.Load(); n != 0 {
		t.Errorf("%d submissions", n)
	}
}

// CA6–CA10.
func TestWebhookEvents(t *testing.T) {
	tests := []struct {
		name, instance, pass, fixture, path string
		want                                int
		status                              string
	}{
		{"test", "tv", "tv-token", "sonarr-test.json", "", http.StatusOK, "ok"},
		{"sonarr download", "tv", "tv-token", "sonarr-download.json", "tv/Show/Season 01/Show - S01E01.mkv", http.StatusAccepted, "queued"},
		{"radarr upgrade", "movies", "movies-token", "radarr-download.json", "movies/Movie (2020)/Movie (2020).mkv", http.StatusAccepted, "queued"},
		{"grab", "tv", "tv-token", "sonarr-grab.json", "", http.StatusOK, "ignored"},
		{"import complete", "tv", "tv-token", "sonarr-import-complete.json", "", http.StatusOK, "ignored"},
		{"radarr payload to sonarr", "tv", "tv-token", "radarr-download.json", "", http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := newWebhookAPI(t, stubRunner{release: make(chan struct{})}, nil)
			rec := a.send(t, hook{instance: tt.instance, pass: tt.pass, body: fixture(t, tt.fixture)})
			b := decodeJob(t, rec)
			if rec.Code != tt.want || b.Status != tt.status {
				t.Fatalf("%d %s, want %d status %q", rec.Code, rec.Body, tt.want, tt.status)
			}
			if tt.path != "" && b.Path != filepath.Join(a.media, tt.path) {
				t.Errorf("path = %q", b.Path)
			}
			if wantJobs := int32(0); tt.path != "" {
				wantJobs = 1
				if n := a.svc.triggered.Load(); n != wantJobs {
					t.Errorf("%d submissions, want %d", n, wantJobs)
				}
			} else if n := a.svc.triggered.Load(); n != wantJobs {
				t.Errorf("%d submissions, want none", n)
			}
		})
	}
}

func downloadBody(path string) []byte {
	b, _ := json.Marshal(map[string]any{
		"eventType": "Download", "series": map[string]int{"id": 1}, "episodeFile": map[string]string{"path": path},
	})
	return b
}

// CA11–CA13.
func TestWebhookPaths(t *testing.T) {
	a := newWebhookAPI(t, stubRunner{release: make(chan struct{})}, nil)
	unmapped := filepath.Join(a.media, "tv/Show/Season 01/Show - S01E01.mkv")
	tests := []struct {
		name, path string
		want       int
		wantPath   string
	}{
		{"longest mapping", sonarrEpisode, http.StatusAccepted, unmapped},
		{"already in media_roots", unmapped, http.StatusOK, unmapped},
		{"shorter mapping leaves media_roots", "/data/tv2/Show/x.mkv", http.StatusBadRequest, ""},
		{"missing file", "/data/tv/Show/Season 01/missing.mkv", http.StatusBadRequest, ""},
		{"dot-dot", "/data/tv/../movies/Movie (2020)/Movie (2020).mkv", http.StatusBadRequest, ""},
		{"windows path", `C:\tv\x.mkv`, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := a.send(t, tvHook(downloadBody(tt.path)))
			b := decodeJob(t, rec)
			if rec.Code != tt.want || b.Path != tt.wantPath {
				t.Errorf("%d %s, want %d path %q", rec.Code, rec.Body, tt.want, tt.wantPath)
			}
			if tt.want == http.StatusBadRequest && b.Error == "" {
				t.Error("400 without an error message")
			}
		})
	}
}

// CA14: the same webhook again returns the queued job.
func TestWebhookDedup(t *testing.T) {
	a := newWebhookAPI(t, stubRunner{release: make(chan struct{})}, nil)
	first := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
	again := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
	if first.Code != http.StatusAccepted || again.Code != http.StatusOK || decodeJob(t, first).ID != decodeJob(t, again).ID {
		t.Errorf("first %d %s, again %d %s", first.Code, first.Body, again.Code, again.Body)
	}
}

// CA15: an unconfigured legarr answers authenticated webhooks with 503.
func TestWebhookUnconfigured(t *testing.T) {
	h := NewHandler(Options{
		Static:    testFS,
		Missing:   []string{"translator.model"},
		Instances: []Instance{{Name: "tv", Type: arr.Sonarr, Token: "tv-token"}},
	})
	a := webhookAPI{handler: h}
	rec := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
	if b := decodeJob(t, rec); rec.Code != http.StatusServiceUnavailable || len(b.Missing) != 1 || b.Missing[0] != "translator.model" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if rec := a.send(t, hook{instance: "tv", pass: "wrong", body: []byte("{}")}); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: %d, want 401 before 503", rec.Code)
	}
}
