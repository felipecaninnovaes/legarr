package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

// history is n finished jobs, f1 to fn, each ending after the one before.
func history(n int) []translation.Job {
	at := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	jobs := make([]translation.Job, n)
	for i := range jobs {
		id := fmt.Sprintf("f%d", i+1)
		jobs[i] = translation.Job{
			ID: id, Path: "/m/" + id + ".mkv", Status: translation.StatusFailed, Reason: "no reason",
			CreatedAt: at, FinishedAt: at.Add(time.Duration(i) * time.Minute),
		}
	}
	return jobs
}

func newAPIWithJobs(t *testing.T, r translation.JobRunner, jobs ...translation.Job) api {
	t.Helper()
	st := newStore(t)
	for _, j := range jobs {
		if err := st.Insert(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
	return newAPIWithStore(t, st, r, nil)
}

// submit queues new videos, waiting until the first one runs.
func (a api) submit(t *testing.T, names ...string) []string {
	t.Helper()
	ids := make([]string, len(names))
	for i, n := range names {
		path := filepath.Join(a.media, n)
		if err := os.WriteFile(path, []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
		code, job := a.do(t, http.MethodPost, "/api/translations", pathBody(path))
		if code != http.StatusAccepted {
			t.Fatalf("POST %s = %d %+v", n, code, job)
		}
		ids[i] = job.ID
	}
	a.waitStatus(t, ids[0], "running")
	return ids
}

func (a api) waitStatus(t *testing.T, id, status string) jobBody {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		_, job := a.do(t, http.MethodGet, "/api/translations/"+id, "")
		if job.Status == status {
			return job
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s is %s, want %s", id, job.Status, status)
		}
	}
}

type listBody struct {
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
	Total    int       `json:"total"`
	Items    []jobBody `json:"items"`
}

func (a api) list(t *testing.T, query string) (int, listBody) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/translations"+query, nil))
	var b listBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("GET %s: body %q: %v", query, rec.Body, err)
	}
	if rec.Code == http.StatusOK && b.Items == nil {
		t.Errorf("GET %s: items must be a list, never null: %s", query, rec.Body)
	}
	return rec.Code, b
}

func (b listBody) ids() []string {
	ids := []string{}
	for _, j := range b.Items {
		ids = append(ids, j.ID)
	}
	return ids
}

// CA11, CA12
func TestList(t *testing.T) {
	a := newAPIWithJobs(t, stubRunner{release: make(chan struct{})}, history(5)...)
	active := a.submit(t, "1.mkv", "2.mkv", "3.mkv")
	for _, tt := range []struct {
		query                 string
		page, pageSize, total int
		ids                   []string
	}{
		{"?state=active", 1, 50, 3, active},
		{"?state=active&page=2&page_size=2", 2, 2, 3, active[2:]},
		{"?state=finished", 1, 50, 5, []string{"f5", "f4", "f3", "f2", "f1"}},
		{"?state=finished&page_size=2&page=3", 3, 2, 5, []string{"f1"}},
		{"?state=finished&page_size=2&page=4", 4, 2, 5, []string{}},
		{"?state=finished&page=2147483647&page_size=200", 2147483647, 200, 5, []string{}},
	} {
		code, b := a.list(t, tt.query)
		if code != http.StatusOK || b.Page != tt.page || b.PageSize != tt.pageSize || b.Total != tt.total || !slices.Equal(b.ids(), tt.ids) {
			t.Errorf("GET %s = %d %+v, want ids %v of %d", tt.query, code, b, tt.ids, tt.total)
		}
	}

	// Items look exactly like GET /api/translations/{id}.
	get := func(target string) []byte {
		rec := httptest.NewRecorder()
		a.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		return rec.Body.Bytes()
	}
	var list struct{ Items []json.RawMessage }
	if err := json.Unmarshal(get("/api/translations?state=finished&page_size=1"), &list); err != nil {
		t.Fatal(err)
	}
	if one := get("/api/translations/f5"); string(list.Items[0])+"\n" != string(one) {
		t.Errorf("item = %s\njob  = %s", list.Items[0], one)
	}
}

// CA13
func TestListInvalid(t *testing.T) {
	a := newAPI(t, stubRunner{})
	for _, query := range []string{
		"", "?state=", "?state=queued", "?page=1",
		"?state=active&page=0", "?state=active&page=-1", "?state=active&page=x", "?state=active&page=", "?state=active&page=99999999999999999999",
		"?state=finished&page_size=0", "?state=finished&page_size=201", "?state=finished&page_size=1.5",
	} {
		if code, b := a.do(t, http.MethodGet, "/api/translations"+query, ""); code != http.StatusBadRequest || b.Error == "" {
			t.Errorf("GET %s = %d %+v", query, code, b)
		}
	}
}
