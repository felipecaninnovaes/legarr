package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/arr"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
	"github.com/felipecaninnovaes/legarr/internal/subtitle"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// stubRunner finishes every job as done, after release is closed (if set)
// or the service stops.
type stubRunner struct{ release chan struct{} }

func (s stubRunner) Run(ctx context.Context, video string, _ func(int, int)) translation.Result {
	if s.release != nil {
		select {
		case <-s.release:
		case <-ctx.Done():
		}
	}
	return translation.Result{
		Status: translation.StatusDone,
		Output: strings.TrimSuffix(video, ".mkv") + ".pt-BR.srt",
		Source: &translation.Candidate{Language: "eng", Kind: translation.KindEmbedded, Format: subtitle.FormatSRT, Track: 2},
	}
}

type jobBody struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Path           string `json:"path"`
	Reason         string `json:"reason"`
	Output         string `json:"output"`
	TranslatedCues *int   `json:"translated_cues"`
	Source         *struct {
		Language string `json:"language"`
		Kind     string `json:"kind"`
		Track    *int   `json:"track"`
		File     string `json:"file"`
	} `json:"source"`
	CreatedAt  *time.Time `json:"created_at"`
	FinishedAt *time.Time `json:"finished_at"`
	Error      string     `json:"error"`
	Missing    []string   `json:"missing"`
	Trigger    *struct {
		Instance string `json:"instance"`
		Event    string `json:"event"`
		SeriesID *int   `json:"series_id"`
		MovieID  *int   `json:"movie_id"`
	} `json:"trigger"`
	Rescan *struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"rescan"`
}

// api serves a handler backed by a real Service over a temp media root that
// holds a.mkv and notes.txt.
type api struct {
	handler http.Handler
	media   string
	svc     *translation.Service
}

func newAPI(t *testing.T, r translation.JobRunner) api {
	t.Helper()
	return newAPIWithRescanner(t, r, nil)
}

func newAPIWithRescanner(t *testing.T, r translation.JobRunner, rs translation.Rescanner) api {
	t.Helper()
	return newAPIWithStore(t, newStore(t), r, rs)
}

func newStore(t *testing.T) *sqlite.Store {
	t.Helper()
	st, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), sqlite.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func newAPIWithStore(t *testing.T, st translation.Store, r translation.JobRunner, rs translation.Rescanner) api {
	t.Helper()
	media, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a.mkv", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(media, n), []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	svc, err := translation.NewService(context.Background(), st, r, rs, []string{media}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return api{handler: loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Translations: svc}), media: media, svc: svc}
}

func (a api) do(t *testing.T, method, target, body string) (int, jobBody) {
	t.Helper()
	return a.doWithType(t, method, target, "application/json", body)
}

func (a api) doWithType(t *testing.T, method, target, contentType, body string) (int, jobBody) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	a.handler.ServeHTTP(rec, req)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("%s %s: Content-Type = %q", method, target, ct)
	}
	var b jobBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("%s %s: body %q: %v", method, target, rec.Body, err)
	}
	return rec.Code, b
}

func pathBody(p string) string {
	b, _ := json.Marshal(map[string]string{"path": p})
	return string(b)
}

// CA19: POST queues a job; GET eventually shows it done with output and source.
func TestCreateAndGet(t *testing.T) {
	a := newAPI(t, stubRunner{})
	video := filepath.Join(a.media, "a.mkv")
	code, job := a.do(t, http.MethodPost, "/api/translations", pathBody(video))
	if code != http.StatusAccepted || job.ID == "" || job.Status != "queued" || job.Path != video {
		t.Fatalf("POST = %d %+v", code, job)
	}

	deadline := time.Now().Add(5 * time.Second)
	for job.Status != "done" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		code, job = a.do(t, http.MethodGet, "/api/translations/"+job.ID, "")
		if code != http.StatusOK {
			t.Fatalf("GET = %d %+v", code, job)
		}
	}
	if job.Status != "done" || job.Output != filepath.Join(a.media, "a.pt-BR.srt") || job.Reason != "" ||
		job.CreatedAt == nil || job.FinishedAt == nil {
		t.Errorf("job = %+v", job)
	}
	if s := job.Source; s == nil || s.Language != "eng" || s.Kind != "embedded" || s.Track == nil || *s.Track != 2 || s.File != "" {
		t.Errorf("source = %+v", job.Source)
	}
}

// CA20
func TestGetNotFound(t *testing.T) {
	a := newAPI(t, stubRunner{})
	if code, body := a.do(t, http.MethodGet, "/api/translations/inexistente", ""); code != http.StatusNotFound || body.Error == "" {
		t.Errorf("GET = %d %+v", code, body)
	}
}

// CA21
func TestInvalidPath(t *testing.T) {
	a := newAPI(t, stubRunner{})
	outside := filepath.Join(t.TempDir(), "x.mkv")
	if err := os.WriteFile(outside, []byte("v"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(a.media, "escape.mkv")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(a.media, "dir.mkv"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/etc/passwd",
		a.media + "/../etc/passwd",
		filepath.Join(a.media, "escape.mkv"),
		filepath.Join(a.media, "dir.mkv"),
		filepath.Join(a.media, "missing.mkv"),
		filepath.Join(a.media, "notes.txt"),
	} {
		if code, body := a.do(t, http.MethodPost, "/api/translations", pathBody(p)); code != http.StatusBadRequest || body.Error == "" || body.ID != "" {
			t.Errorf("POST %s = %d %+v", p, code, body)
		}
	}
}

// CA22
func TestInvalidBody(t *testing.T) {
	a := newAPI(t, stubRunner{})
	for _, body := range []string{
		"",
		"{",
		"{}",
		`{"path": ""}`,
		`{"path": null}`,
		`{"path": 5}`,
		`{"path": "a.mkv"}`,
		`{"path": "/m/a.mkv"} {"path": "/m/b.mkv"}`,
		`{"path": "` + strings.Repeat("a", 5000) + `"}`,
	} {
		if code, b := a.do(t, http.MethodPost, "/api/translations", body); code != http.StatusBadRequest || b.Error == "" {
			t.Errorf("POST %.40q = %d %+v", body, code, b)
		}
	}
}

// Browsers send text/plain and form bodies cross-site without a CORS
// preflight; requiring JSON stops other sites from queuing jobs (CSRF).
func TestPostRequiresJSON(t *testing.T) {
	a := newAPI(t, stubRunner{})
	body := pathBody(filepath.Join(a.media, "a.mkv"))
	for _, ct := range []string{"", "text/plain", "text/plain;charset=UTF-8", "application/x-www-form-urlencoded", "multipart/form-data; boundary=x"} {
		if code, b := a.doWithType(t, http.MethodPost, "/api/translations", ct, body); code != http.StatusUnsupportedMediaType || b.Error == "" {
			t.Errorf("Content-Type %q: %d %+v", ct, code, b)
		}
	}
	if code, _ := a.doWithType(t, http.MethodPost, "/api/translations", "application/json; charset=utf-8", body); code != http.StatusAccepted {
		t.Errorf("application/json with charset: %d", code)
	}
}

// CA23: a second POST for a video in progress returns the same job.
func TestDuplicateReturns200(t *testing.T) {
	release := make(chan struct{})
	a := newAPI(t, stubRunner{release: release})
	t.Cleanup(func() { close(release) })
	video := filepath.Join(a.media, "a.mkv")
	code1, first := a.do(t, http.MethodPost, "/api/translations", pathBody(video))
	code2, second := a.do(t, http.MethodPost, "/api/translations", pathBody(video))
	if code1 != http.StatusAccepted || code2 != http.StatusOK || first.ID != second.ID {
		t.Errorf("POSTs = %d %s, %d %s", code1, first.ID, code2, second.ID)
	}
}

// readOnlyStore refuses new jobs, as a full disk would.
type readOnlyStore struct{ translation.Store }

func (readOnlyStore) Insert(context.Context, translation.Job) error {
	return errors.New("disk full at /config/legarr.db")
}

// CA3: a job that could not be saved is a 500, without internals, and never
// runs.
func TestStoreFailure(t *testing.T) {
	st := newStore(t)
	a := newAPIWithStore(t, readOnlyStore{st}, stubRunner{}, nil)
	code, body := a.do(t, http.MethodPost, "/api/translations", pathBody(filepath.Join(a.media, "a.mkv")))
	if code != http.StatusInternalServerError || body.Error == "" || strings.Contains(body.Error, "disk full") {
		t.Errorf("POST = %d %+v", code, body)
	}

	a.handler = loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Translations: a.svc, Instances: []Instance{{
		Name: "tv", Type: arr.Sonarr, Token: "tv-token", PathMappings: []arr.PathMapping{{From: "/data", To: a.media}},
	}}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/tv", strings.NewReader(
		`{"eventType":"Download","series":{"id":42},"episodeFile":{"path":"/data/a.mkv"}}`))
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth("sonarr", "tv-token")
	a.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("webhook = %d %s", rec.Code, rec.Body)
	}
	if jobs, err := st.Unfinished(context.Background()); err != nil || len(jobs) != 0 {
		t.Errorf("jobs = %+v, %v", jobs, err)
	}
}

// CA25 (API side): unconfigured → 503 listing what is missing; health is fine.
func TestUnconfigured503(t *testing.T) {
	missing := []string{"translator.base_url", "translator.model", "media_roots"}
	a := api{handler: loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Missing: missing})}
	code, body := a.do(t, http.MethodPost, "/api/translations", `{"path": "/m/a.mkv"}`)
	if code != http.StatusServiceUnavailable || !slices.Equal(body.Missing, missing) || body.Error == "" {
		t.Errorf("POST = %d %+v", code, body)
	}
	if code, _ := a.do(t, http.MethodGet, "/api/translations/x", ""); code != http.StatusServiceUnavailable {
		t.Errorf("GET = %d", code)
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("health = %d", rec.Code)
	}
}
