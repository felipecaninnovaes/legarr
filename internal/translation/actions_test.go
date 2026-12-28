package translation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var bg = context.Background()

func submitAll(t *testing.T, s *Service, dir string, names ...string) []Job {
	t.Helper()
	jobs := make([]Job, len(names))
	for i, n := range names {
		var err error
		if jobs[i], _, err = s.Submit(bg, filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	return jobs
}

func jobIDs(jobs []Job) string {
	ids := make([]string, len(jobs))
	for i, j := range jobs {
		ids[i] = j.ID
	}
	return strings.Join(ids, ",")
}

// CA14: a queued job is canceled at once and never runs.
func TestCancelQueued(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv", "c.mkv")
	st, r := &memStore{}, &stubRunner{}
	s := newService(t, st, r, nil, dir)
	jobs := submitAll(t, s, dir, "a.mkv", "b.mkv", "c.mkv")

	st.setFailUpdate(func(Job) bool { return true })
	if _, err := s.Cancel(bg, jobs[1].ID); !errors.Is(err, errStore) {
		t.Errorf("Cancel with a failing store = %v", err)
	}
	if j, _ := getJob(t, s, jobs[1].ID); j.Status != StatusQueued {
		t.Errorf("job = %+v, want it still queued", j)
	}
	st.setFailUpdate(nil)

	j, err := s.Cancel(bg, jobs[1].ID)
	if err != nil || j.Status != StatusCanceled || j.FinishedAt.IsZero() {
		t.Fatalf("Cancel = %+v, %v", j, err)
	}
	if got, _, _ := st.Get(bg, j.ID); got.Status != StatusCanceled {
		t.Errorf("stored = %+v", got)
	}
	again, created, err := s.Submit(bg, jobs[1].Path)
	if err != nil || !created {
		t.Errorf("Submit after cancel = %+v, %v, %v; want a new job", again, created, err)
	}
	if _, err := s.Cancel(bg, again.ID); err != nil {
		t.Error(err)
	}
	runService(t, s)
	waitFor(t, s, jobs[2].ID, finished)
	if got := strings.Join(r.order, ","); got != "a.mkv,c.mkv" {
		t.Errorf("ran %s, want a.mkv,c.mkv", got)
	}
}

// CA15: canceling the running job writes nothing, even if the provider had
// already answered the last batch, and the next job runs.
func TestCancelRunning(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv")
	for _, n := range []string{"a.en.srt", "b.en.srt"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(srtEN), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	started, release := make(chan struct{}), make(chan struct{})
	tr := &fakeTranslator{respond: func(call int, b Batch) ([]Line, error) {
		if call == 1 {
			close(started)
			<-release
		}
		return echo(b), nil
	}}
	st, rs := &memStore{}, newFakeRescanner(nil)
	s := newService(t, st, &Runner{Prober: &fakeProber{}, Translator: tr, Languages: []string{"en"}, Batch: BatchOptions{Size: 50}}, rs, dir)
	a, _, err := s.SubmitTriggered(bg, filepath.Join(dir, "a.mkv"), sonarrTrigger)
	if err != nil {
		t.Fatal(err)
	}
	b := submitAll(t, s, dir, "b.mkv")[0]
	runService(t, s)
	<-started
	for range 2 { // canceling again changes nothing
		if j, err := s.Cancel(bg, a.ID); err != nil || j.ID != a.ID || j.Status != StatusRunning {
			t.Fatalf("Cancel = %+v, %v; want the running job", j, err)
		}
	}
	if j, created, err := s.Submit(bg, a.Path); err != nil || created || j.ID != a.ID {
		t.Errorf("Submit while canceling = %+v, %v, %v; want the same job", j, created, err)
	}
	close(release)
	if a = waitFor(t, s, a.ID, finished); a.Status != StatusCanceled || a.Reason != "" || a.Output != "" || a.Rescan != nil {
		t.Errorf("job = %+v, want canceled", a)
	}
	if b = waitFor(t, s, b.ID, finished); b.Status != StatusDone {
		t.Errorf("next job = %+v", b)
	}
	rs.none(t)
	assertOnlyFiles(t, dir, "a.mkv", "a.en.srt", "b.mkv", "b.en.srt", "b.pt-BR.srt")
}

// If the subtitle was already written, the job is done.
func TestCancelAfterWrite(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	r := &stubRunner{release: make(chan struct{})} // ends done whatever its context says
	s := startService(t, r, dir)
	a := submitAll(t, s, dir, "a.mkv")[0]
	waitFor(t, s, a.ID, func(j Job) bool { return j.Status == StatusRunning })
	if _, err := s.Cancel(bg, a.ID); err != nil {
		t.Fatal(err)
	}
	close(r.release)
	if a = waitFor(t, s, a.ID, finished); a.Status != StatusDone || a.Output == "" {
		t.Errorf("job = %+v, want done", a)
	}
}

// A shutdown right after a cancel does not bring the job back.
func TestCancelThenShutdown(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	r := ctxRunner{started: make(chan string, 1)}
	s := newService(t, &memStore{}, r, nil, dir)
	a := submitAll(t, s, dir, "a.mkv")[0]
	stop := runService(t, s)
	<-r.started
	if _, err := s.Cancel(bg, a.ID); err != nil {
		t.Fatal(err)
	}
	stop()
	if a, _ = getJob(t, s, a.ID); a.Status != StatusCanceled {
		t.Errorf("job = %+v, want canceled", a)
	}
}

// CA16
func TestCancelFinished(t *testing.T) {
	for _, status := range []Status{StatusDone, StatusSkipped, StatusFailed, StatusCanceled} {
		st := &memStore{jobs: []Job{stored("/m/a.mkv", status)}}
		s := newService(t, st, &stubRunner{}, nil, "/m")
		before := st.jobs[0]
		if _, err := s.Cancel(bg, "a.mkv"); !errors.Is(err, ErrFinished) {
			t.Errorf("%s: err = %v, want ErrFinished", status, err)
		}
		if st.jobs[0] != before {
			t.Errorf("%s: job changed to %+v", status, st.jobs[0])
		}
	}
	s := newService(t, &memStore{}, &stubRunner{}, nil, "/m")
	if _, err := s.Cancel(bg, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
}

// CA17, CA18
func TestRetry(t *testing.T) {
	trigger := sonarrTrigger
	setup := func(t *testing.T, status Status) (*Service, *memStore, *fakeRescanner, string) {
		dir := mediaDir(t, "a.mkv")
		old := stored(filepath.Join(dir, "a.mkv"), status)
		old.ID, old.Trigger = "old", &trigger
		st, rs := &memStore{jobs: []Job{old}}, newFakeRescanner(nil)
		return newService(t, st, &stubRunner{}, rs, dir), st, rs, old.Path
	}
	for _, status := range []Status{StatusFailed, StatusSkipped, StatusCanceled} {
		t.Run(string(status), func(t *testing.T) {
			s, st, rs, path := setup(t, status)
			j, created, err := s.Retry(bg, "old")
			if err != nil || !created || j.ID == "old" || j.Path != path || j.Trigger == nil || *j.Trigger != trigger {
				t.Fatalf("Retry = %+v, %v, %v", j, created, err)
			}
			if st.jobs[0].ID != "old" || st.jobs[0].Status != status {
				t.Errorf("original = %+v", st.jobs[0])
			}
			again, created, err := s.Retry(bg, "old")
			if err != nil || created || again.ID != j.ID {
				t.Errorf("second Retry = %+v, %v, %v; want the active job", again, created, err)
			}
			if _, _, err := s.Retry(bg, j.ID); !errors.Is(err, ErrNotRetryable) {
				t.Errorf("Retry of an active job = %v", err)
			}
			runService(t, s)
			waitFor(t, s, j.ID, rescanned)
			if c := <-rs.calls; c != (rescanCall{"sonarr-tv", 42}) {
				t.Errorf("rescan call = %+v", c)
			}
		})
	}
	t.Run("done", func(t *testing.T) {
		s, st, _, _ := setup(t, StatusDone)
		if _, _, err := s.Retry(bg, "old"); !errors.Is(err, ErrNotRetryable) || len(st.jobs) != 1 {
			t.Errorf("err = %v, jobs = %+v", err, st.jobs)
		}
	})
	t.Run("video gone", func(t *testing.T) {
		s, _, _, path := setup(t, StatusFailed)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Retry(bg, "old"); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		s, _, _, _ := setup(t, StatusFailed)
		if _, _, err := s.Retry(bg, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}

// CA19, CA20: only finished jobs are deleted, and no file is touched.
func TestDelete(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "old1.mkv", "old1.pt-BR.srt")
	old := stored(filepath.Join(dir, "old1.mkv"), StatusDone)
	old.Output = filepath.Join(dir, "old1.pt-BR.srt")
	st := &memStore{jobs: []Job{old, stored("/m/old2.mkv", StatusFailed), stored("/m/old3.mkv", StatusSkipped)}}
	s := newService(t, st, &stubRunner{}, nil, dir)
	a := submitAll(t, s, dir, "a.mkv")[0]

	if err := s.Delete(bg, a.ID); !errors.Is(err, ErrActive) {
		t.Errorf("active: err = %v", err)
	}
	if err := s.Delete(bg, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
	if err := s.Delete(bg, "old3.mkv"); err != nil {
		t.Error(err)
	}
	if _, found := getJob(t, s, "old3.mkv"); found {
		t.Error("deleted job still found")
	}
	if n, err := s.DeleteFinished(bg); err != nil || n != 2 {
		t.Errorf("DeleteFinished = %d, %v; want 2", n, err)
	}
	if jobIDs(st.jobs) != a.ID {
		t.Errorf("jobs = %+v, want only the active one", st.jobs)
	}
	assertOnlyFiles(t, dir, "a.mkv", "old1.mkv", "old1.pt-BR.srt")
	if _, err := os.Stat(old.Output); err != nil {
		t.Error(err)
	}
}

// A result the store refused is saved before it can be deleted; it must not
// come back later.
func TestDeleteUnsaved(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	st := &memStore{}
	s := startWithStore(t, st, dir)
	st.setFailUpdate(finished)
	a := submitAll(t, s, dir, "a.mkv")[0]
	waitFor(t, s, a.ID, finished)
	if err := s.Delete(bg, a.ID); err == nil {
		t.Error("Delete succeeded while the store fails")
	}
	st.setFailUpdate(nil)
	if err := s.Delete(bg, a.ID); err != nil {
		t.Error(err)
	}
	if _, found := getJob(t, s, a.ID); found {
		t.Error("deleted job still found")
	}
}

func startWithStore(t *testing.T, st Store, dir string) *Service {
	t.Helper()
	s := newService(t, st, &stubRunner{}, nil, dir)
	runService(t, s)
	return s
}

// CA11: the running job comes first, then the queue in execution order.
func TestListActive(t *testing.T) {
	names := []string{"a.mkv", "b.mkv", "c.mkv"}
	dir := mediaDir(t, names...)
	r := &stubRunner{release: make(chan struct{})}
	s := startService(t, r, dir)
	defer close(r.release)
	jobs := submitAll(t, s, dir, names...)
	waitFor(t, s, jobs[0].ID, func(j Job) bool { return j.Status == StatusRunning })

	for _, tt := range []struct {
		limit, offset int
		want          []Job
	}{{50, 0, jobs}, {2, 0, jobs[:2]}, {2, 2, jobs[2:]}, {2, 4, nil}} {
		got, total := s.Active(tt.limit, tt.offset)
		if total != 3 || jobIDs(got) != jobIDs(tt.want) {
			t.Errorf("Active(%d, %d) = %s, %d; want %s, 3", tt.limit, tt.offset, jobIDs(got), total, jobIDs(tt.want))
		}
	}
}

func TestListFinished(t *testing.T) {
	older, newer := stored("/m/older.mkv", StatusDone), stored("/m/newer.mkv", StatusFailed)
	newer.FinishedAt = older.FinishedAt.Add(time.Minute)
	s := newService(t, &memStore{jobs: []Job{older, newer}}, &stubRunner{}, nil, "/m")
	got, total, err := s.Finished(bg, 1, 0)
	if err != nil || total != 2 || jobIDs(got) != "newer.mkv" {
		t.Errorf("Finished = %+v, %d, %v", got, total, err)
	}
}
