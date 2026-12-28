package httpapi

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// cancelableRunner works until its context ends.
type cancelableRunner struct{}

func (cancelableRunner) Run(ctx context.Context, _ string, _ func(int, int)) translation.Result {
	<-ctx.Done()
	return translation.Result{Status: translation.StatusFailed, Reason: "translation_failed: " + ctx.Err().Error()}
}

// send makes a request that may answer without a body.
func (a api) send(method, target string, header ...string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, nil)
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	a.handler.ServeHTTP(rec, req)
	return rec
}

// CA14, CA15, CA16
func TestCancel(t *testing.T) {
	a := newAPI(t, cancelableRunner{})
	ids := a.submit(t, "1.mkv", "2.mkv", "3.mkv")

	code, job := a.do(t, http.MethodPost, "/api/translations/"+ids[1]+"/cancel", "")
	if code != http.StatusOK || job.ID != ids[1] || job.Status != "canceled" || job.FinishedAt == nil {
		t.Errorf("cancel queued = %d %+v", code, job)
	}
	code, job = a.do(t, http.MethodPost, "/api/translations/"+ids[0]+"/cancel", "")
	if code != http.StatusAccepted || job.ID != ids[0] || job.Status != "running" {
		t.Errorf("cancel running = %d %+v", code, job)
	}
	a.waitStatus(t, ids[0], "canceled")
	a.waitStatus(t, ids[2], "running")
	if code, job = a.do(t, http.MethodPost, "/api/translations/"+ids[0]+"/cancel", ""); code != http.StatusConflict || job.Error == "" {
		t.Errorf("cancel finished = %d %+v", code, job)
	}
}

// CA17, CA18
func TestRetry(t *testing.T) {
	jobs := history(3)
	jobs[1].Status, jobs[1].Reason = translation.StatusDone, ""
	jobs[2].Path = "/gone.mkv"
	st := newStore(t)
	a := newAPIWithStore(t, st, cancelableRunner{}, nil)
	jobs[0].Path = filepath.Join(a.media, "a.mkv")
	jobs[0].Trigger = &translation.Trigger{Instance: "tv", Event: "Download", Kind: translation.TriggerSeries, ItemID: 42}
	for _, j := range jobs {
		if err := st.Insert(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}

	code, job := a.do(t, http.MethodPost, "/api/translations/f1/retry", "")
	if code != http.StatusAccepted || job.ID == "f1" || job.Path != jobs[0].Path || job.Trigger == nil || *job.Trigger.SeriesID != 42 {
		t.Errorf("retry = %d %+v", code, job)
	}
	if _, old := a.do(t, http.MethodGet, "/api/translations/f1", ""); old.Status != "failed" {
		t.Errorf("original = %+v", old)
	}
	if code, again := a.do(t, http.MethodPost, "/api/translations/f1/retry", ""); code != http.StatusOK || again.ID != job.ID {
		t.Errorf("second retry = %d %+v, want the active job", code, again)
	}
	for id, want := range map[string]int{job.ID: http.StatusConflict, "f2": http.StatusConflict, "f3": http.StatusBadRequest} {
		if code, b := a.do(t, http.MethodPost, "/api/translations/"+id+"/retry", ""); code != want || b.Error == "" {
			t.Errorf("retry %s = %d %+v, want %d", id, code, b, want)
		}
	}
}

// CA19, CA20
func TestDelete(t *testing.T) {
	a := newAPIWithJobs(t, cancelableRunner{}, history(3)...)
	active := a.submit(t, "1.mkv")[0]
	subtitle := filepath.Join(a.media, "f1.pt-BR.srt")
	if err := os.WriteFile(subtitle, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}

	if rec := a.send(http.MethodDelete, "/api/translations/f3"); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
		t.Errorf("DELETE f3 = %d %q", rec.Code, rec.Body)
	}
	if code, _ := a.do(t, http.MethodGet, "/api/translations/f3", ""); code != http.StatusNotFound {
		t.Errorf("GET after DELETE = %d", code)
	}
	if code, b := a.do(t, http.MethodDelete, "/api/translations/"+active, ""); code != http.StatusConflict || b.Error == "" {
		t.Errorf("DELETE active = %d %+v", code, b)
	}
	if rec := a.send(http.MethodDelete, "/api/translations"); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"deleted":2}` {
		t.Errorf("DELETE all = %d %s", rec.Code, rec.Body)
	}
	if _, b := a.list(t, "?state=active"); !slices.Equal(b.ids(), []string{active}) {
		t.Errorf("active = %v", b.ids())
	}
	if _, err := os.Stat(subtitle); err != nil {
		t.Error(err)
	}
}

// newRoutes are the routes of spec 0004, for the job with id.
func newRoutes(id string) [][2]string {
	return [][2]string{
		{http.MethodPost, "/api/translations/" + id + "/cancel"},
		{http.MethodPost, "/api/translations/" + id + "/retry"},
		{http.MethodDelete, "/api/translations/" + id},
		{http.MethodDelete, "/api/translations"},
		{http.MethodGet, "/api/translations?state=active"},
	}
}

// CA21
func TestUnknownID(t *testing.T) {
	a := newAPI(t, stubRunner{})
	for _, r := range newRoutes("nope")[:3] {
		if code, b := a.do(t, r[0], r[1], ""); code != http.StatusNotFound || b.Error == "" {
			t.Errorf("%s %s = %d %+v", r[0], r[1], code, b)
		}
	}
}

// CA21
func TestUnconfigured(t *testing.T) {
	a := api{handler: loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Missing: []string{"media_roots"}})}
	for _, r := range newRoutes("x") {
		if code, b := a.do(t, r[0], r[1], ""); code != http.StatusServiceUnavailable || !slices.Equal(b.Missing, []string{"media_roots"}) {
			t.Errorf("%s %s = %d %+v", r[0], r[1], code, b)
		}
	}
}

// brokenService fails every action with an error that names internals.
type brokenService struct{ Translations }

var errInternal = errors.New("disk I/O error at /config/legarr.db")

func (brokenService) Finished(context.Context, int, int) ([]translation.Job, int, error) {
	return nil, 0, errInternal
}
func (brokenService) Cancel(context.Context, string) (translation.Job, error) {
	return translation.Job{}, errInternal
}
func (brokenService) Retry(context.Context, string) (translation.Job, bool, error) {
	return translation.Job{}, false, errInternal
}
func (brokenService) Delete(context.Context, string) error        { return errInternal }
func (brokenService) DeleteFinished(context.Context) (int, error) { return 0, errInternal }

func TestActionStoreFailure(t *testing.T) {
	a := api{handler: loggedIn(t, Options{AllowedHosts: testHosts, Static: testFS, Translations: brokenService{}})}
	routes := append(newRoutes("x")[:4], [2]string{http.MethodGet, "/api/translations?state=finished"})
	for _, r := range routes {
		if code, b := a.do(t, r[0], r[1], ""); code != http.StatusInternalServerError || b.Error == "" || strings.Contains(b.Error, "legarr.db") {
			t.Errorf("%s %s = %d %+v", r[0], r[1], code, b)
		}
	}
}

// CA22: browsers on another site cannot change anything. Requests without
// browser headers (curl, scripts) and the UI itself go through.
func TestCrossOrigin(t *testing.T) {
	routes := append(newRoutes("f1")[:4], [2]string{http.MethodPost, "/api/translations"})
	for _, headers := range [][]string{
		{"Sec-Fetch-Site", "cross-site"},
		{"Sec-Fetch-Site", "same-site"},
		{"Origin", "http://evil.example"}, // plain HTTP: browsers send no Sec-Fetch-Site
	} {
		a := newAPIWithJobs(t, stubRunner{}, history(2)...)
		for _, r := range routes {
			rec := a.send(r[0], r[1], headers...)
			if rec.Code != http.StatusForbidden || rec.Header().Get("Content-Type") != "application/json" || !strings.Contains(rec.Body.String(), `"error"`) {
				t.Errorf("%v %s %s = %d %s", headers, r[0], r[1], rec.Code, rec.Body)
			}
		}
		if _, b := a.list(t, "?state=finished"); b.Total != 2 {
			t.Errorf("%v: history has %d jobs, want 2", headers, b.Total)
		}
		if rec := a.send(http.MethodGet, "/api/translations?state=finished", headers...); rec.Code != http.StatusOK {
			t.Errorf("%v GET = %d", headers, rec.Code)
		}
	}

	for _, headers := range [][]string{nil, {"Sec-Fetch-Site", "same-origin"}, {"Origin", "http://example.com"}} { // httptest's Host
		a := newAPIWithJobs(t, stubRunner{}, history(2)...)
		if rec := a.send(http.MethodDelete, "/api/translations/f1", headers...); rec.Code != http.StatusNoContent {
			t.Errorf("%v DELETE = %d %s", headers, rec.Code, rec.Body)
		}
	}
}

// The webhook has its own token, so where it comes from does not matter.
func TestCrossOriginWebhook(t *testing.T) {
	a := newWebhookAPI(t, stubRunner{}, nil)
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/tv", bytes.NewReader(fixture(t, "sonarr-test.json")))
	req.SetBasicAuth("sonarr", "tv-token")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	req.Host = "evil.example"
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("webhook = %d %s", rec.Code, rec.Body)
	}
}

// testHosts allows the Host that httptest.NewRequest sends.
var testHosts = []string{"example.com"}

// CA31: a site that points its own name at legarr (DNS rebinding) looks like
// the same origin to the browser, so its name in Host is what gives it away.
func TestHost(t *testing.T) {
	st := newStore(t)
	for _, j := range history(1) {
		if err := st.Insert(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
	svc := newAPIWithStore(t, st, stubRunner{}, nil).svc
	h := loggedIn(t, Options{Static: testFS, Translations: svc, AllowedHosts: []string{"Legarr.Example.org"}})
	do := func(method, target, host string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil)
		req.Host = host
		req.Header.Set("Origin", "http://"+host)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	routes := append(newRoutes("f1"), [2]string{http.MethodPost, "/api/translations"}, [2]string{http.MethodGet, "/api/translations/f1"})
	for _, host := range []string{"evil.example:6868", "evil.example", "127.0.0.1.evil.example", "notlegarr.example.org", "legarr.example.org.evil.example", "local.evil.example."} {
		for _, r := range routes {
			rec := do(r[0], r[1], host)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "LEGARR_ALLOWED_HOSTS") {
				t.Errorf("Host %s: %s %s = %d %s", host, r[0], r[1], rec.Code, rec.Body)
			}
		}
		if rec := do(http.MethodGet, "/api/health", host); rec.Code != http.StatusOK {
			t.Errorf("Host %s: health = %d", host, rec.Code)
		}
	}
	for _, host := range []string{
		"192.168.0.10:6868", "10.0.0.2", "[::1]:6868", "[fd00::1]", "localhost:6868", "legarr:6868", "NAS",
		"nas.local:6868", "nas.lan", "nas.home", "nas.internal", "nas.localdomain", "nas.localhost", "nas.home.arpa", "legarr.example.org", "LEGARR.example.org.:443",
	} {
		if rec := do(http.MethodGet, "/api/translations/f1", host); rec.Code != http.StatusOK {
			t.Errorf("Host %s = %d %s", host, rec.Code, rec.Body)
		}
	}
}
