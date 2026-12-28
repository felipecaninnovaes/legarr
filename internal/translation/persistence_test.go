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

// stored is a job as a previous run left it in the store.
func stored(path string, status Status) Job {
	j := Job{ID: filepath.Base(path), Path: path, Status: status, CreatedAt: time.Now().UTC()}
	if status != StatusQueued && status != StatusRunning {
		j.FinishedAt = j.CreatedAt
	}
	return j
}

// CA3: a job that could not be saved does not exist, and a trigger that
// could not be saved is not adopted.
func TestSubmitStoreFailure(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv")
	st := &memStore{failInsert: true}
	r := &stubRunner{}
	s := newService(t, st, r, nil, dir)
	a := filepath.Join(dir, "a.mkv")
	if _, _, err := s.Submit(context.Background(), a); !errors.Is(err, errStore) {
		t.Errorf("Submit err = %v", err)
	}
	if _, _, err := s.SubmitTriggered(context.Background(), a, sonarrTrigger); !errors.Is(err, errStore) {
		t.Errorf("SubmitTriggered err = %v", err)
	}

	st.failInsert = false
	b, _, err := s.Submit(context.Background(), filepath.Join(dir, "b.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	st.setFailUpdate(func(Job) bool { return true })
	if _, _, err := s.SubmitTriggered(context.Background(), b.Path, sonarrTrigger); !errors.Is(err, errStore) {
		t.Errorf("adoption err = %v", err)
	}
	if b, _ = getJob(t, s, b.ID); b.Trigger != nil {
		t.Errorf("trigger adopted without being saved: %+v", b.Trigger)
	}
	st.setFailUpdate(nil)

	runService(t, s)
	waitFor(t, s, b.ID, finished)
	if got := strings.Join(r.order, ","); got != "b.mkv" {
		t.Errorf("ran %s, want only b.mkv", got)
	}
}

// A client that disconnects does not leave store and queue different.
func TestSubmitIgnoresClientDisconnect(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	st := &ctxStore{memStore: &memStore{}}
	s := newService(t, st, &stubRunner{}, nil, dir)
	if _, created, err := s.Submit(ctx, filepath.Join(dir, "a.mkv")); err != nil || !created {
		t.Errorf("Submit = %v, %v", created, err)
	}
}

// ctxStore refuses to insert with a done context, as database/sql does.
type ctxStore struct{ *memStore }

func (c *ctxStore) Insert(ctx context.Context, j Job) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return c.memStore.Insert(ctx, j)
}

// CA4: queued jobs survive a restart and keep their order.
func TestResumeOrder(t *testing.T) {
	names := []string{"3.mkv", "1.mkv", "2.mkv"}
	dir := mediaDir(t, names...)
	st := &memStore{}
	before := newService(t, st, &stubRunner{}, nil, dir)
	var last string
	for _, n := range names {
		j, _, err := before.SubmitTriggered(context.Background(), filepath.Join(dir, n), sonarrTrigger)
		if err != nil {
			t.Fatal(err)
		}
		last = j.ID
	}

	r := &stubRunner{}
	s := newService(t, st, r, nil, dir)
	if j, created, err := s.Submit(context.Background(), filepath.Join(dir, "2.mkv")); err != nil || created || j.ID != last {
		t.Errorf("resumed job is not deduplicated: %+v, %v, %v", j, created, err)
	}
	runService(t, s)
	j := waitFor(t, s, last, finished)
	if got := strings.Join(r.order, ","); got != strings.Join(names, ",") {
		t.Errorf("order = %s, want %v", got, names)
	}
	if j.Trigger == nil || *j.Trigger != sonarrTrigger {
		t.Errorf("trigger = %+v", j.Trigger)
	}
}

// CA6: a job found running was cut short by a crash. It goes back to the
// front of the queue, until the third time.
func TestInterrupted(t *testing.T) {
	for before := range 3 {
		dir := mediaDir(t, "a.mkv", "b.mkv")
		a, b := stored(filepath.Join(dir, "a.mkv"), StatusRunning), stored(filepath.Join(dir, "b.mkv"), StatusQueued)
		a.Interruptions, a.TranslatedCues, a.TotalCues = before, 50, 120
		st := &memStore{jobs: []Job{a, b}}
		r := &stubRunner{}
		s := newService(t, st, r, nil, dir)

		j, _ := getJob(t, s, a.ID)
		wantOrder := "a.mkv,b.mkv"
		if before < 2 {
			if j.Status != StatusQueued || j.TotalCues != 0 || j.TranslatedCues != 0 || !j.FinishedAt.IsZero() {
				t.Errorf("%d interruptions before: job = %+v, want queued without progress", before, j)
			}
			if st.jobs[0].Interruptions != before+1 || st.jobs[0].Status != StatusQueued {
				t.Errorf("stored job = %+v", st.jobs[0])
			}
		} else {
			wantOrder = "b.mkv"
			if j.Status != StatusFailed || j.Reason != "interrupted" || j.FinishedAt.IsZero() {
				t.Errorf("%d interruptions before: job = %+v, want failed/interrupted", before, j)
			}
		}
		runService(t, s)
		waitFor(t, s, b.ID, finished)
		if got := strings.Join(r.order, ","); got != wantOrder {
			t.Errorf("%d interruptions before: ran %s, want %s", before, got, wantOrder)
		}
	}
}

// CA7: a path that is no longer valid fails the job without running it.
func TestRevalidatesPath(t *testing.T) {
	dir, outside := mediaDir(t, "gone.mkv", "moved.mkv", "ok.mkv"), mediaDir(t, "x.mkv")
	jobs := []Job{
		stored(filepath.Join(outside, "x.mkv"), StatusQueued),
		stored(filepath.Join(dir, "gone.mkv"), StatusQueued),
		stored(filepath.Join(dir, "moved.mkv"), StatusQueued),
		stored(filepath.Join(dir, "ok.mkv"), StatusQueued),
	}
	for _, n := range []string{"gone.mkv", "moved.mkv"} {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			t.Fatal(err)
		}
	}
	mustSymlink(t, filepath.Join(dir, "ok.mkv"), filepath.Join(dir, "moved.mkv"))

	r := &stubRunner{}
	s := newService(t, &memStore{jobs: jobs}, r, nil, dir)
	runService(t, s)
	if j := waitFor(t, s, "ok.mkv", finished); j.Status != StatusDone {
		t.Errorf("next job = %+v", j)
	}
	for id, want := range map[string]string{
		"x.mkv":     "invalid_path: path is outside the media roots",
		"gone.mkv":  "invalid_path: file not found",
		"moved.mkv": "invalid_path: path now leads to another file",
	} {
		if j, _ := getJob(t, s, id); j.Status != StatusFailed || j.Reason != want {
			t.Errorf("%s = %s %q, want failed %q", id, j.Status, j.Reason, want)
		}
	}
	if got := strings.Join(r.order, ","); got != "ok.mkv" {
		t.Errorf("ran %s, want only ok.mkv", got)
	}
}

// CA8: a rescan cut short by a restart is requested again, once.
func TestPendingRescan(t *testing.T) {
	pending := func(dir string) *memStore {
		j := stored(filepath.Join(dir, "a.mkv"), StatusDone)
		trigger := sonarrTrigger
		j.Trigger, j.Rescan = &trigger, &Rescan{Status: RescanPending}
		return &memStore{jobs: []Job{j}}
	}
	t.Run("requested", func(t *testing.T) {
		dir := mediaDir(t)
		st, rs := pending(dir), newFakeRescanner(nil)
		s := newService(t, st, &stubRunner{}, rs, dir)
		stop := runService(t, s)
		if j := waitFor(t, s, "a.mkv", rescanned); j.Rescan.Status != RescanOK || j.Status != StatusDone {
			t.Errorf("job = %+v, rescan = %+v", j, j.Rescan)
		}
		stop()
		if c := <-rs.calls; c != (rescanCall{"sonarr-tv", 42}) {
			t.Errorf("rescan call = %+v", c)
		}
		runService(t, newService(t, st, &stubRunner{}, rs, dir))
		time.Sleep(20 * time.Millisecond)
		rs.none(t)
	})
	t.Run("instance removed", func(t *testing.T) {
		dir := mediaDir(t)
		rs := newFakeRescanner(errors.New(`request_failed: unknown instance "sonarr-tv"`))
		s := newService(t, pending(dir), &stubRunner{}, rs, dir)
		runService(t, s)
		if j := waitFor(t, s, "a.mkv", rescanned); j.Rescan.Status != RescanFailed || !strings.Contains(j.Rescan.Reason, "unknown instance") {
			t.Errorf("rescan = %+v", j.Rescan)
		}
	})
	t.Run("no instances left", func(t *testing.T) {
		dir := mediaDir(t)
		s := newService(t, pending(dir), &stubRunner{}, nil, dir)
		runService(t, s)
		if j := waitFor(t, s, "a.mkv", rescanned); j.Rescan.Status != RescanFailed || j.Rescan.Reason == "" {
			t.Errorf("rescan = %+v", j.Rescan)
		}
	})
}

// A result the store refused stays visible, does not stop the worker and is
// saved later, before the same video can be queued again.
func TestResultStoreFailure(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv")
	st := &memStore{}
	s := newService(t, st, &stubRunner{}, nil, dir)
	aPath := filepath.Join(dir, "a.mkv")
	a, _, _ := s.Submit(context.Background(), aPath)
	st.setFailUpdate(func(j Job) bool { return j.ID == a.ID && finished(j) })
	stop := runService(t, s)
	waitFor(t, s, a.ID, finished)
	b, _, err := s.Submit(context.Background(), filepath.Join(dir, "b.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, b.ID, finished)
	if got, _, _ := st.Get(context.Background(), a.ID); got.Status != StatusRunning {
		t.Fatalf("stored = %+v, want the last saved state", got)
	}

	st.setFailUpdate(nil)
	again, created, err := s.Submit(context.Background(), aPath)
	if err != nil || !created {
		t.Fatalf("Submit after an unsaved result = %+v, %v, %v", again, created, err)
	}
	if got, _, _ := st.Get(context.Background(), a.ID); got.Status != StatusDone {
		t.Errorf("stored = %+v, want done", got)
	}

	// Shutdown is the last chance to save.
	waitFor(t, s, again.ID, finished)
	st.setFailUpdate(func(j Job) bool { return finished(j) })
	c, _, _ := s.Submit(context.Background(), aPath)
	waitFor(t, s, c.ID, finished)
	st.setFailUpdate(nil)
	stop()
	if got, _, _ := st.Get(context.Background(), c.ID); got.Status != StatusDone {
		t.Errorf("stored after shutdown = %+v, want done", got)
	}
}

// ctxRunner reports progress and works until its context ends, then fails as
// the real runner does.
type ctxRunner struct{ started chan string }

func (r ctxRunner) Run(ctx context.Context, video string, progress func(int, int)) Result {
	progress(50, 120)
	r.started <- filepath.Base(video)
	<-ctx.Done()
	return failed(ReasonTranslationFailed, ctx.Err())
}

// CA5: a clean shutdown puts the running job back at the front of the queue,
// and does not count as an interruption.
func TestShutdownRequeues(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv")
	st := &memStore{}
	for range maxInterruptions + 1 { // any number of restarts is fine
		r := ctxRunner{started: make(chan string, 2)}
		s := newService(t, st, r, nil, dir)
		for _, n := range []string{"a.mkv", "b.mkv"} {
			if _, _, err := s.Submit(context.Background(), filepath.Join(dir, n)); err != nil {
				t.Fatal(err)
			}
		}
		stop := runService(t, s)
		if got := <-r.started; got != "a.mkv" {
			t.Fatalf("started %s, want a.mkv", got)
		}
		stop()
		if len(r.started) != 0 {
			t.Error("another job started during shutdown")
		}
		if len(st.jobs) != 2 {
			t.Fatalf("jobs = %+v, want the same two", st.jobs)
		}
		for _, j := range st.jobs {
			if j.Status != StatusQueued || j.Reason != "" || j.Interruptions != 0 || j.TotalCues != 0 || finished(j) {
				t.Errorf("after shutdown: %+v, want queued as new", j)
			}
		}
	}
}

// A job that ended before the shutdown reached it keeps its result.
func TestShutdownKeepsResult(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	st := &memStore{}
	r := &stubRunner{release: make(chan struct{})}
	s := newService(t, st, r, nil, dir)
	j, _, _ := s.Submit(context.Background(), filepath.Join(dir, "a.mkv"))
	stop := runService(t, s)
	waitFor(t, s, j.ID, func(j Job) bool { return j.Status == StatusRunning })
	go func() { time.Sleep(20 * time.Millisecond); close(r.release) }()
	stop()
	if j, _ = getJob(t, s, j.ID); j.Status != StatusDone {
		t.Errorf("job = %+v, want done", j)
	}
}

// Shutdown does not wait for rescans that did not start yet.
func TestShutdownLeavesRescansPending(t *testing.T) {
	j := stored("/m/a.mkv", StatusDone)
	trigger := sonarrTrigger
	j.Trigger, j.Rescan = &trigger, &Rescan{Status: RescanPending}
	st, rs := &memStore{jobs: []Job{j}}, newFakeRescanner(nil)
	s := newService(t, st, &stubRunner{}, rs, "/m")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Run(ctx)
	rs.none(t)
	if st.jobs[0].Rescan.Status != RescanPending {
		t.Errorf("rescan = %+v", st.jobs[0].Rescan)
	}
}
