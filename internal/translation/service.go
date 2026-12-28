package translation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"sync"
	"time"
)

// Job is a snapshot of a translation request.
type Job struct {
	ID             string
	Path           string // resolved video path
	Status         Status
	Reason         string
	Output         string
	Source         *Candidate
	TranslatedCues int
	TotalCues      int
	CreatedAt      time.Time
	FinishedAt     time.Time // zero until done, skipped or failed
	// Trigger and Rescan are nil for jobs created by hand. The Service
	// replaces them instead of changing them, so snapshots can share them.
	Trigger *Trigger
	Rescan  *Rescan
	// Interruptions counts the crashes that cut this job short.
	Interruptions int
}

// TriggerKind is what a webhook's ItemID refers to.
type TriggerKind string

// Trigger kinds.
const (
	TriggerSeries TriggerKind = "series"
	TriggerMovie  TriggerKind = "movie"
)

// Trigger is the webhook that created or adopted a job (R11).
type Trigger struct {
	Instance string // instance name in config.yaml
	Event    string // eventType, as sent
	Kind     TriggerKind
	ItemID   int // series or movie id; 0 when the payload had none
}

// RescanStatus is the state of the rescan request after a job.
type RescanStatus string

// Rescan statuses.
const (
	RescanPending RescanStatus = "pending"
	RescanOK      RescanStatus = "ok"
	RescanFailed  RescanStatus = "failed"
)

// ReasonMissingID is the rescan reason when the webhook had no series or
// movie id.
const ReasonMissingID = "missing_id"

// Rescan is how the rescan request after a done job went (R9, R10).
type Rescan struct {
	Status RescanStatus
	Reason string
}

// JobRunner processes one video; *Runner implements it.
type JobRunner interface {
	Run(ctx context.Context, video string, progress func(done, total int)) Result
}

// Service queues translation jobs in memory and runs them one at a time
// (R13). Jobs are lost on restart.
type Service struct {
	runner JobRunner
	rescan Rescanner
	roots  []string
	log    *slog.Logger

	mu     sync.Mutex
	jobs   map[string]*Job
	active map[string]string // resolved path → id of a queued or running job
	queue  []string
	wake   chan struct{}
}

// NewService returns a service that accepts videos under roots. rescan may
// be nil when no *arr instance is configured. Call Run to start processing.
func NewService(r JobRunner, rescan Rescanner, roots []string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{
		runner: r,
		rescan: rescan,
		roots:  roots,
		log:    log,
		jobs:   map[string]*Job{},
		active: map[string]string{},
		wake:   make(chan struct{}, 1),
	}
}

// Submit validates path and queues a job for it. If the video already has a
// queued or running job, that job is returned with created == false. Invalid
// paths return an error wrapping ErrInvalidPath.
func (s *Service) Submit(path string) (job Job, created bool, err error) {
	return s.submit(path, nil)
}

// SubmitTriggered is Submit for a webhook. Once the job ends done, the
// instance in t is asked to rescan. A queued or running job without a
// trigger adopts t (R13); one that already has a trigger keeps it.
func (s *Service) SubmitTriggered(path string, t Trigger) (job Job, created bool, err error) {
	return s.submit(path, &t)
}

func (s *Service) submit(path string, trigger *Trigger) (Job, bool, error) {
	resolved, err := ResolveVideoPath(s.roots, path)
	if err != nil {
		return Job{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.active[resolved]; ok {
		j := s.jobs[id]
		if trigger != nil && j.Trigger == nil {
			j.Trigger = trigger
			s.log.Info("translation adopted by webhook", "id", id, "instance", trigger.Instance)
		}
		return *j, false, nil
	}
	j := &Job{ID: newID(), Path: resolved, Status: StatusQueued, CreatedAt: time.Now().UTC(), Trigger: trigger}
	s.jobs[j.ID] = j
	s.active[resolved] = j.ID
	s.queue = append(s.queue, j.ID)
	select {
	case s.wake <- struct{}{}:
	default:
	}
	s.log.Info("translation queued", "id", j.ID, "path", j.Path)
	return *j, true, nil
}

// Get returns a snapshot of the job with id.
func (s *Service) Get(id string) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

// Run processes queued jobs until ctx is done.
func (s *Service) Run(ctx context.Context) {
	for {
		id, ok := s.next()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		s.process(ctx, id)
	}
}

func (s *Service) next() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.queue) == 0 {
		return "", false
	}
	id := s.queue[0]
	s.queue = s.queue[1:]
	s.jobs[id].Status = StatusRunning
	return id, true
}

func (s *Service) process(ctx context.Context, id string) {
	s.mu.Lock()
	path := s.jobs[id].Path
	s.mu.Unlock()
	s.log.Info("translation started", "id", id, "path", path)

	res := s.runner.Run(ctx, path, func(done, total int) {
		s.mu.Lock()
		s.jobs[id].TranslatedCues, s.jobs[id].TotalCues = done, total
		s.mu.Unlock()
	})

	s.mu.Lock()
	j := s.jobs[id]
	j.Status, j.Reason, j.Output, j.Source = res.Status, res.Reason, res.Output, res.Source
	j.FinishedAt = time.Now().UTC()
	delete(s.active, path)
	var trigger *Trigger
	if res.Status == StatusDone && j.Trigger != nil && s.rescan != nil {
		trigger = j.Trigger
		j.Rescan = &Rescan{Status: RescanPending}
	}
	s.mu.Unlock()

	level := slog.LevelInfo
	if res.Status == StatusFailed {
		level = slog.LevelWarn
	}
	s.log.Log(ctx, level, "translation finished", "id", id, "path", path, "status", res.Status, "reason", res.Reason, "output", res.Output)

	if trigger != nil {
		// Shutdown does not cut a rescan short; the adapter's timeout does.
		s.requestRescan(context.WithoutCancel(ctx), id, *trigger)
	}
}

// requestRescan runs in the worker: the adapter's timeout bounds the wait.
// A failure is recorded on the job, which stays done (R10).
func (s *Service) requestRescan(ctx context.Context, id string, t Trigger) {
	r, detail := Rescan{Status: RescanOK}, ""
	if t.ItemID == 0 {
		r = Rescan{Status: RescanFailed, Reason: ReasonMissingID}
	} else if err := s.rescan.Rescan(ctx, t.Instance, t.ItemID); err != nil {
		r, detail = Rescan{Status: RescanFailed, Reason: err.Error()}, err.Error()
		if re, ok := errors.AsType[interface {
			error
			Reason() string
		}](err); ok {
			r.Reason = re.Reason()
		}
	}
	s.mu.Lock()
	s.jobs[id].Rescan = &r
	s.mu.Unlock()

	if r.Status == RescanFailed {
		s.log.Warn("rescan failed", "id", id, "instance", t.Instance, "item_id", t.ItemID, "reason", r.Reason, "err", detail)
		return
	}
	s.log.Info("rescan requested", "id", id, "instance", t.Instance, "item_id", t.ItemID)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return hex.EncodeToString(b)
}
