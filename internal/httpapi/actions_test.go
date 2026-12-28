package httpapi

import (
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
	a := api{handler: NewHandler(Options{Static: testFS, Missing: []string{"media_roots"}})}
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
	a := api{handler: NewHandler(Options{Static: testFS, Translations: brokenService{}})}
	routes := append(newRoutes("x")[:4], [2]string{http.MethodGet, "/api/translations?state=finished"})
	for _, r := range routes {
		if code, b := a.do(t, r[0], r[1], ""); code != http.StatusInternalServerError || b.Error == "" || strings.Contains(b.Error, "legarr.db") {
			t.Errorf("%s %s = %d %+v", r[0], r[1], code, b)
		}
	}
}
