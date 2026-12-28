package translation

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type rescanCall struct {
	Instance string
	ItemID   int
}

// fakeRescanner records calls and answers with err.
type fakeRescanner struct {
	err   error
	calls chan rescanCall
}

func newFakeRescanner(err error) *fakeRescanner {
	return &fakeRescanner{err: err, calls: make(chan rescanCall, 10)}
}

func (f *fakeRescanner) Rescan(_ context.Context, instance string, itemID int) error {
	f.calls <- rescanCall{instance, itemID}
	return f.err
}

func (f *fakeRescanner) none(t *testing.T) {
	t.Helper()
	select {
	case c := <-f.calls:
		t.Errorf("unexpected rescan %+v", c)
	default:
	}
}

// resultRunner ends every job with res.
type resultRunner struct{ res Result }

func (r resultRunner) Run(context.Context, string, func(int, int)) Result { return r.res }

// syncBuffer is a bytes.Buffer safe for the worker and the test.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func startRescanService(t *testing.T, r JobRunner, rs Rescanner, root string) (*Service, *syncBuffer) {
	t.Helper()
	logs := &syncBuffer{}
	s, err := NewService(context.Background(), &memStore{}, r, rs, []string{root}, slog.New(slog.NewTextHandler(logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	runService(t, s)
	return s, logs
}

var sonarrTrigger = Trigger{Instance: "sonarr-tv", Event: "Download", Kind: TriggerSeries, ItemID: 42}

func rescanned(j Job) bool { return j.Rescan != nil && j.Rescan.Status != RescanPending }

// CA16: a webhook job that ends done asks its instance to rescan once.
func TestRescanAfterDone(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	rs := newFakeRescanner(nil)
	s, _ := startRescanService(t, &stubRunner{}, rs, dir)

	j, created, err := s.SubmitTriggered(context.Background(), filepath.Join(dir, "a.mkv"), sonarrTrigger)
	if err != nil || !created {
		t.Fatalf("SubmitTriggered = %+v, %v, %v", j, created, err)
	}
	if j.Trigger == nil || *j.Trigger != sonarrTrigger || j.Rescan != nil {
		t.Errorf("queued job = %+v", j)
	}
	j = waitFor(t, s, j.ID, rescanned)
	if j.Status != StatusDone || *j.Rescan != (Rescan{Status: RescanOK}) {
		t.Errorf("job = %+v, rescan = %+v", j, j.Rescan)
	}
	if c := <-rs.calls; c != (rescanCall{"sonarr-tv", 42}) {
		t.Errorf("rescan call = %+v", c)
	}
	rs.none(t)
}

// CA17 and CA19: only webhook jobs that end done are rescanned.
func TestNoRescan(t *testing.T) {
	tests := []struct {
		name    string
		res     Result
		trigger *Trigger
	}{
		{"skipped", Result{Status: StatusSkipped, Reason: ReasonAlreadyHasPortuguese}, &sonarrTrigger},
		{"failed", Result{Status: StatusFailed, Reason: ReasonNoSource}, &sonarrTrigger},
		{"manual job done", Result{Status: StatusDone, Output: "x"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := mediaDir(t, "a.mkv")
			rs := newFakeRescanner(nil)
			s, _ := startRescanService(t, resultRunner{tt.res}, rs, dir)
			var j Job
			if tt.trigger != nil {
				j, _, _ = s.SubmitTriggered(context.Background(), filepath.Join(dir, "a.mkv"), *tt.trigger)
			} else {
				j, _, _ = s.Submit(context.Background(), filepath.Join(dir, "a.mkv"))
			}
			j = waitFor(t, s, j.ID, finished)
			time.Sleep(20 * time.Millisecond) // a rescan would run right after
			if j, _ = getJob(t, s, j.ID); j.Rescan != nil {
				t.Errorf("rescan = %+v, want none", j.Rescan)
			}
			if tt.trigger == nil && j.Trigger != nil {
				t.Errorf("manual job has trigger %+v", j.Trigger)
			}
			rs.none(t)
		})
	}
}

// CA18: a failed rescan keeps the job done and logs a warning.
func TestRescanFailureKeepsDone(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		itemID     int
		wantReason string
		wantCall   bool
	}{
		{"arr error", errors.New("http_status: 500 Internal Server Error"), 42, "http_status: 500 Internal Server Error", true},
		{"missing id", nil, 0, ReasonMissingID, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := mediaDir(t, "a.mkv")
			rs := newFakeRescanner(tt.err)
			s, logs := startRescanService(t, &stubRunner{}, rs, dir)
			trigger := sonarrTrigger
			trigger.ItemID = tt.itemID
			j, _, _ := s.SubmitTriggered(context.Background(), filepath.Join(dir, "a.mkv"), trigger)
			j = waitFor(t, s, j.ID, rescanned)
			if j.Status != StatusDone || j.Rescan.Status != RescanFailed || j.Rescan.Reason != tt.wantReason {
				t.Errorf("job = %+v, rescan = %+v", j, j.Rescan)
			}
			if out := logs.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "rescan failed") {
				t.Errorf("no warning logged:\n%s", out)
			}
			if tt.wantCall {
				<-rs.calls
			}
			rs.none(t)
		})
	}
}

// reasonError is an error whose Reason is shorter than its message.
type reasonError struct{ reason, msg string }

func (e reasonError) Error() string  { return e.msg }
func (e reasonError) Reason() string { return e.reason }

// The job shows the adapter's short reason; the log has the full error.
func TestRescanReasonAndLog(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	err := reasonError{reason: "request_failed: connection error", msg: `request_failed: Post "http://10.0.0.5:8989/api/v3/command": connection refused`}
	s, logs := startRescanService(t, &stubRunner{}, newFakeRescanner(err), dir)
	j, _, _ := s.SubmitTriggered(context.Background(), filepath.Join(dir, "a.mkv"), sonarrTrigger)
	j = waitFor(t, s, j.ID, rescanned)
	if j.Rescan.Reason != "request_failed: connection error" {
		t.Errorf("reason = %q", j.Rescan.Reason)
	}
	if !strings.Contains(logs.String(), "10.0.0.5:8989") {
		t.Errorf("log lacks the full error:\n%s", logs.String())
	}
}

// blockingRescanner waits for release, reporting whether ctx was canceled.
type blockingRescanner struct {
	started, release chan struct{}
	canceled         chan bool
}

func (b blockingRescanner) Rescan(ctx context.Context, _ string, _ int) error {
	close(b.started)
	<-b.release
	b.canceled <- ctx.Err() != nil
	return nil
}

// A rescan in progress at shutdown is not canceled; the adapter's timeout
// bounds it.
func TestRescanSurvivesShutdown(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	rs := blockingRescanner{started: make(chan struct{}), release: make(chan struct{}), canceled: make(chan bool, 1)}
	s := newService(t, &memStore{}, &stubRunner{}, rs, dir)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()

	j, _, _ := s.SubmitTriggered(context.Background(), filepath.Join(dir, "a.mkv"), sonarrTrigger)
	<-rs.started
	cancel()
	close(rs.release)
	<-done
	if <-rs.canceled {
		t.Error("rescan context was canceled at shutdown")
	}
	if j, _ = getJob(t, s, j.ID); j.Rescan == nil || j.Rescan.Status != RescanOK {
		t.Errorf("rescan = %+v", j.Rescan)
	}
}

// CA20 (R13): a webhook for a video with a running manual job adopts it.
func TestTriggerAdoptsManualJob(t *testing.T) {
	dir := mediaDir(t, "a.mkv")
	r := &stubRunner{release: make(chan struct{})}
	rs := newFakeRescanner(nil)
	s, _ := startRescanService(t, r, rs, dir)
	video := filepath.Join(dir, "a.mkv")

	manual, _, _ := s.Submit(context.Background(), video)
	waitFor(t, s, manual.ID, func(j Job) bool { return j.Status == StatusRunning })
	j, created, err := s.SubmitTriggered(context.Background(), video, sonarrTrigger)
	if err != nil || created || j.ID != manual.ID || j.Trigger == nil || *j.Trigger != sonarrTrigger {
		t.Fatalf("SubmitTriggered = %+v, %v, %v", j, created, err)
	}
	// The first trigger stays.
	other := Trigger{Instance: "sonarr-anime", Event: "Download", Kind: TriggerSeries, ItemID: 7}
	if j, _, _ = s.SubmitTriggered(context.Background(), video, other); *j.Trigger != sonarrTrigger {
		t.Errorf("trigger = %+v, want the first one", j.Trigger)
	}
	close(r.release)
	waitFor(t, s, manual.ID, rescanned)
	if c := <-rs.calls; c != (rescanCall{"sonarr-tv", 42}) {
		t.Errorf("rescan call = %+v", c)
	}
}
