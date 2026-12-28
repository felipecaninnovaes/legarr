package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

func (c *countingService) SubmitTriggered(ctx context.Context, path string, t translation.Trigger) (translation.Job, bool, error) {
	c.triggered.Add(1)
	return c.Service.SubmitTriggered(ctx, path, t)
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
		handler: loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Translations: svc, Instances: instances}),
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
	h := loggedIn(t, Options{
		AllowedHosts: testHosts,
		Static:       testFS,
		Missing:      []string{"translator.model"},
		Instances:    []Instance{{Name: "tv", Type: arr.Sonarr, Token: "tv-token"}},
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

type arrCall struct {
	Path, APIKey string
	Body         map[string]any
}

// fakeArr imitates POST /api/v3/command, answering with status after
// delay.
func fakeArr(t *testing.T, status int, delay time.Duration) (*httptest.Server, chan arrCall) {
	t.Helper()
	calls := make(chan arrCall, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		c := arrCall{Path: r.URL.Path, APIKey: r.Header.Get("X-Api-Key")}
		_ = json.Unmarshal(data, &c.Body)
		calls <- c
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

func noCall(t *testing.T, calls chan arrCall) {
	t.Helper()
	select {
	case c := <-calls:
		t.Errorf("unexpected *arr call %+v", c)
	case <-time.After(30 * time.Millisecond):
	}
}

// resultRunner ends every job with res.
type resultRunner struct{ res translation.Result }

func (r resultRunner) Run(context.Context, string, func(int, int)) translation.Result { return r.res }

func getJob(t *testing.T, h http.Handler, id string, ok func(jobBody) bool) jobBody {
	t.Helper()
	a := api{handler: h}
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, b := a.do(t, http.MethodGet, "/api/translations/"+id, "")
		if ok(b) {
			return b
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for job %s: %+v", id, b)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func rescanDone(b jobBody) bool { return b.Rescan != nil && b.Rescan.Status != "pending" }

// CA16: a done webhook job asks its instance to rescan, once.
func TestWebhookRescan(t *testing.T) {
	tests := []struct {
		name, instance, pass, fixture, key string
		want                               map[string]any
		seriesID, movieID                  int
	}{
		{"sonarr", "tv", "tv-token", "sonarr-download.json", "tv-key", map[string]any{"name": "RescanSeries", "seriesId": float64(42)}, 42, 0},
		{"radarr", "movies", "movies-token", "radarr-download.json", "movies-key", map[string]any{"name": "RescanMovie", "movieId": float64(7)}, 0, 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, calls := fakeArr(t, http.StatusCreated, 0)
			rs := arr.Rescanners{
				"tv":     arr.New(arr.Sonarr, srv.URL, "tv-key", time.Second),
				"movies": arr.New(arr.Radarr, srv.URL, "movies-key", time.Second),
			}
			a := newWebhookAPI(t, stubRunner{}, rs)
			rec := a.send(t, hook{instance: tt.instance, pass: tt.pass, body: fixture(t, tt.fixture)})
			if rec.Code != http.StatusAccepted {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			b := getJob(t, a.handler, decodeJob(t, rec).ID, rescanDone)
			if b.Status != "done" || b.Rescan.Status != "ok" || b.Rescan.Reason != "" {
				t.Errorf("job = %+v, rescan = %+v", b, b.Rescan)
			}
			tr := b.Trigger
			if tr == nil || tr.Instance != tt.instance || tr.Event != "Download" ||
				(tt.seriesID != 0) != (tr.SeriesID != nil) || (tt.movieID != 0) != (tr.MovieID != nil) ||
				(tr.SeriesID != nil && *tr.SeriesID != tt.seriesID) || (tr.MovieID != nil && *tr.MovieID != tt.movieID) {
				t.Errorf("trigger = %+v", tr)
			}
			c := <-calls
			if c.Path != "/api/v3/command" || c.APIKey != tt.key || len(c.Body) != 2 ||
				c.Body["name"] != tt.want["name"] || c.Body["seriesId"] != tt.want["seriesId"] || c.Body["movieId"] != tt.want["movieId"] {
				t.Errorf("call = %+v, want %v with key %s", c, tt.want, tt.key)
			}
			noCall(t, calls)
		})
	}
}

// CA17 and CA19: skipped, failed and manual jobs never call the *arr.
func TestWebhookNoRescan(t *testing.T) {
	for _, res := range []translation.Result{
		{Status: translation.StatusSkipped, Reason: translation.ReasonAlreadyHasPortuguese},
		{Status: translation.StatusFailed, Reason: translation.ReasonNoSource},
	} {
		t.Run(string(res.Status), func(t *testing.T) {
			srv, calls := fakeArr(t, http.StatusCreated, 0)
			a := newWebhookAPI(t, resultRunner{res}, arr.Rescanners{"tv": arr.New(arr.Sonarr, srv.URL, "k", time.Second)})
			rec := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
			b := getJob(t, a.handler, decodeJob(t, rec).ID, func(b jobBody) bool { return b.FinishedAt != nil })
			if b.Status != string(res.Status) || b.Rescan != nil || b.Trigger == nil {
				t.Errorf("job = %+v", b)
			}
			noCall(t, calls)
		})
	}

	t.Run("manual job", func(t *testing.T) {
		srv, calls := fakeArr(t, http.StatusCreated, 0)
		a := newWebhookAPI(t, stubRunner{}, arr.Rescanners{"tv": arr.New(arr.Sonarr, srv.URL, "k", time.Second)})
		code, job := api{handler: a.handler}.do(t, http.MethodPost, "/api/translations", pathBody(filepath.Join(a.media, "tv/Show/Season 01/Show - S01E01.mkv")))
		if code != http.StatusAccepted {
			t.Fatalf("POST = %d", code)
		}
		getJob(t, a.handler, job.ID, func(b jobBody) bool { return b.FinishedAt != nil })
		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/translations/"+job.ID, nil))
		if body := rec.Body.String(); strings.Contains(body, `"trigger"`) || strings.Contains(body, `"rescan"`) {
			t.Errorf("manual job shows webhook fields: %s", body)
		}
		noCall(t, calls)
	})
}

// CA18: a failing or slow *arr leaves the job done with rescan failed.
func TestWebhookRescanFailure(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		delay   time.Duration
		timeout time.Duration
		reason  string
	}{
		{"500", http.StatusInternalServerError, 0, time.Second, "http_status: 500"},
		{"timeout", http.StatusCreated, time.Second, 50 * time.Millisecond, "request_failed: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := fakeArr(t, tt.status, tt.delay)
			a := newWebhookAPI(t, stubRunner{}, arr.Rescanners{"tv": arr.New(arr.Sonarr, srv.URL, "k", tt.timeout)})
			rec := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
			b := getJob(t, a.handler, decodeJob(t, rec).ID, rescanDone)
			if b.Status != "done" || b.Rescan.Status != "failed" || !strings.HasPrefix(b.Rescan.Reason, tt.reason) {
				t.Errorf("job = %+v, rescan = %+v", b, b.Rescan)
			}
		})
	}

	t.Run("missing id", func(t *testing.T) {
		srv, calls := fakeArr(t, http.StatusCreated, 0)
		a := newWebhookAPI(t, stubRunner{}, arr.Rescanners{"tv": arr.New(arr.Sonarr, srv.URL, "k", time.Second)})
		body := `{"eventType":"Download","episodeFile":{"path":"` + sonarrEpisode + `"}}`
		rec := a.send(t, tvHook([]byte(body)))
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
		b := getJob(t, a.handler, decodeJob(t, rec).ID, rescanDone)
		if b.Status != "done" || b.Rescan.Status != "failed" || b.Rescan.Reason != translation.ReasonMissingID {
			t.Errorf("job = %+v, rescan = %+v", b, b.Rescan)
		}
		noCall(t, calls)
	})
}

// CA20 (R13): a webhook adopts a running manual job, which then rescans.
func TestWebhookAdoptsManualJob(t *testing.T) {
	srv, calls := fakeArr(t, http.StatusCreated, 0)
	release := make(chan struct{})
	a := newWebhookAPI(t, stubRunner{release: release}, arr.Rescanners{"tv": arr.New(arr.Sonarr, srv.URL, "tv-key", time.Second)})
	_, manual := api{handler: a.handler}.do(t, http.MethodPost, "/api/translations", pathBody(filepath.Join(a.media, "tv/Show/Season 01/Show - S01E01.mkv")))
	getJob(t, a.handler, manual.ID, func(b jobBody) bool { return b.Status == "running" })

	rec := a.send(t, tvHook(fixture(t, "sonarr-download.json")))
	if b := decodeJob(t, rec); rec.Code != http.StatusOK || b.ID != manual.ID || b.Trigger == nil || b.Trigger.Instance != "tv" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	close(release)
	if b := getJob(t, a.handler, manual.ID, rescanDone); b.Rescan.Status != "ok" {
		t.Errorf("rescan = %+v", b.Rescan)
	}
	if c := <-calls; c.Body["seriesId"] != float64(42) {
		t.Errorf("call = %+v", c)
	}
}
