package translation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubRunner blocks each job until release is closed (if set) and records
// the order and concurrency of runs.
type stubRunner struct {
	mu      sync.Mutex
	order   []string
	running int
	maxSeen int
	release chan struct{}
}

func (s *stubRunner) Run(_ context.Context, video string, _ func(int, int)) Result {
	s.mu.Lock()
	s.order = append(s.order, filepath.Base(video))
	s.running++
	s.maxSeen = max(s.maxSeen, s.running)
	s.mu.Unlock()
	if s.release != nil {
		<-s.release
	}
	s.mu.Lock()
	s.running--
	s.mu.Unlock()
	return Result{Status: StatusDone, Output: video + ".out"}
}

func mediaDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func startService(t *testing.T, r JobRunner, root string) *Service {
	t.Helper()
	s := newService(t, &memStore{}, r, nil, root)
	runService(t, s)
	return s
}

func newService(t *testing.T, st Store, r JobRunner, rs Rescanner, root string) *Service {
	t.Helper()
	s, err := NewService(context.Background(), st, r, rs, []string{root}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// runService starts the worker and returns a function that shuts it down.
func runService(t *testing.T, s *Service) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	stop = func() { cancel(); <-done }
	t.Cleanup(stop)
	return stop
}

func getJob(t *testing.T, s *Service, id string) (Job, bool) {
	t.Helper()
	j, found, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return j, found
}

func waitFor(t *testing.T, s *Service, id string, ok func(Job) bool) Job {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		j, found := getJob(t, s, id)
		if found && ok(j) {
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for job %s, last state %+v", id, j)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func finished(j Job) bool { return !j.FinishedAt.IsZero() }

func TestSubmitAndRun(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	s := startService(t, &stubRunner{}, dir)

	j, created, err := s.Submit(context.Background(), filepath.Join(dir, "a.mkv"))
	if err != nil || !created {
		t.Fatalf("Submit = %+v, %v, %v", j, created, err)
	}
	if len(j.ID) != 16 || j.Path != filepath.Join(dir, "a.mkv") || j.CreatedAt.IsZero() {
		t.Errorf("job = %+v", j)
	}
	j = waitFor(t, s, j.ID, finished)
	if j.Status != StatusDone || j.Output != filepath.Join(dir, "a.mkv.out") {
		t.Errorf("job = %+v", j)
	}
}

func TestSubmitInvalidPathCreatesNoJob(t *testing.T) {
	dir := mediaDir(t, "notes.txt")
	st := &memStore{}
	s := newService(t, st, &stubRunner{}, nil, dir)
	if _, _, err := s.Submit(context.Background(), filepath.Join(dir, "notes.txt")); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("err = %v", err)
	}
	if len(st.jobs) != 0 {
		t.Errorf("jobs = %d, want 0", len(st.jobs))
	}
}

// CA23: a video with a queued or running job is not queued again.
func TestDedup(t *testing.T) {
	dir := mediaDir(t, "a.mkv", "b.mkv")
	mustSymlink(t, filepath.Join(dir, "a.mkv"), filepath.Join(dir, "alias.mkv"))
	r := &stubRunner{release: make(chan struct{})}
	s := startService(t, r, dir)

	a, _, _ := s.Submit(context.Background(), filepath.Join(dir, "a.mkv"))
	b, _, _ := s.Submit(context.Background(), filepath.Join(dir, "b.mkv")) // queued behind a
	waitFor(t, s, a.ID, func(j Job) bool { return j.Status == StatusRunning })

	for _, p := range []string{"a.mkv", "alias.mkv", "b.mkv"} {
		j, created, err := s.Submit(context.Background(), filepath.Join(dir, p))
		want := a.ID
		if p == "b.mkv" {
			want = b.ID
		}
		if err != nil || created || j.ID != want {
			t.Errorf("Submit(%s) = %s, created=%v, %v; want existing %s", p, j.ID, created, err, want)
		}
	}

	close(r.release)
	waitFor(t, s, b.ID, finished)
	again, created, err := s.Submit(context.Background(), filepath.Join(dir, "a.mkv"))
	if err != nil || !created || again.ID == a.ID {
		t.Errorf("Submit after done = %s, created=%v, %v; want a new job", again.ID, created, err)
	}
}

// CA24: jobs run one at a time, in arrival order.
func TestFIFOSingleWorker(t *testing.T) {
	names := []string{"1.mkv", "2.mkv", "3.mkv", "4.mkv"}
	dir := mediaDir(t, names...)
	r := &stubRunner{release: make(chan struct{})}
	s := startService(t, r, dir)
	var ids []string
	for _, n := range names {
		j, _, err := s.Submit(context.Background(), filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	close(r.release)
	for _, id := range ids {
		waitFor(t, s, id, finished)
	}
	if got := strings.Join(r.order, ","); got != strings.Join(names, ",") || r.maxSeen != 1 {
		t.Errorf("order = %s, max concurrent = %d", got, r.maxSeen)
	}
}

func TestGetUnknown(t *testing.T) {
	s := newService(t, &memStore{}, &stubRunner{}, nil, "")
	if _, ok := getJob(t, s, "nope"); ok {
		t.Error("Get(unknown) found a job")
	}
}

// CA31: progress shows while the job runs.
func TestProgress(t *testing.T) {
	dir := mediaDir(t, video)
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "%d\n00:00:01,000 --> 00:00:02,000\nline %d\n\n", i+1, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "Show S01E01.en.srt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	tr := &fakeTranslator{respond: func(call int, bt Batch) ([]Line, error) {
		if call == 2 {
			<-release
		}
		return echo(bt), nil
	}}
	r := &Runner{Prober: &fakeProber{}, Translator: tr, Languages: []string{"en"}, Batch: BatchOptions{Size: 50}}
	s := startService(t, r, dir)

	j, _, err := s.Submit(context.Background(), filepath.Join(dir, video))
	if err != nil {
		t.Fatal(err)
	}
	j = waitFor(t, s, j.ID, func(j Job) bool { return j.TranslatedCues == 50 })
	if j.Status != StatusRunning || j.TotalCues != 120 {
		t.Errorf("job = %+v", j)
	}
	close(release)
	j = waitFor(t, s, j.ID, finished)
	if j.Status != StatusDone || j.TranslatedCues != 120 || j.Source == nil || j.Source.Language != "en" {
		t.Errorf("job = %+v", j)
	}
}
