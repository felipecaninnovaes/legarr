package translation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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

// maxInterruptions is how many crashes a job survives before it fails: one
// that keeps taking legarr down must not run forever.
const maxInterruptions = 3

// Service queues translation jobs and runs them one at a time (R13).
// Unfinished jobs live in memory and are mirrored in the Store on every
// state change, so they survive a restart; finished ones live only there.
type Service struct {
	store   Store
	runner  JobRunner
	rescan  Rescanner
	roots   []string
	log     *slog.Logger
	rescans []*Job // rescans a restart cut short; only Run uses it

	// mu is held while writing to the store, so both agree on every state.
	mu      sync.Mutex
	jobs    map[string]*Job   // unfinished or unsaved jobs
	active  map[string]string // resolved path → id of a queued or running job
	queue   []string
	unsaved map[string]*Job // jobs whose latest state the store refused
	wake    chan struct{}
}

// NewService returns a service that accepts videos under roots and resumes
// the unfinished jobs in store. rescan may be nil when no *arr instance is
// configured. Call Run to start processing.
func NewService(ctx context.Context, store Store, r JobRunner, rescan Rescanner, roots []string, log *slog.Logger) (*Service, error) {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{
		store:   store,
		runner:  r,
		rescan:  rescan,
		roots:   roots,
		log:     log,
		jobs:    map[string]*Job{},
		active:  map[string]string{},
		unsaved: map[string]*Job{},
		wake:    make(chan struct{}, 1),
	}
	if err := s.resume(ctx); err != nil {
		return nil, fmt.Errorf("resume jobs: %w", err)
	}
	return s, nil
}

// resume loads what the previous run left. A job still marked as running was
// interrupted by a crash; it was the first in line and stays there.
func (s *Service) resume(ctx context.Context) error {
	jobs, err := s.store.Unfinished(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.Status == StatusRunning {
			j.Interruptions++
			j.requeue()
			if j.Interruptions >= maxInterruptions {
				j.Status, j.Reason, j.FinishedAt = StatusFailed, ReasonInterrupted, time.Now().UTC()
			}
			if err := s.store.Update(ctx, j); err != nil {
				return err
			}
			s.log.Warn("translation was interrupted", "id", j.ID, "path", j.Path, "interruptions", j.Interruptions, "status", j.Status)
			if j.Status == StatusFailed {
				continue
			}
		}
		s.enqueue(&j)
	}
	pending, err := s.store.PendingRescans(ctx)
	if err != nil {
		return err
	}
	for _, j := range pending {
		s.rescans = append(s.rescans, &j)
	}
	if len(s.queue)+len(s.rescans) > 0 {
		s.log.Info("resuming", "translations", len(s.queue), "rescans", len(s.rescans))
	}
	return nil
}

// requeue makes a job that did not finish start over.
func (j *Job) requeue() {
	j.Status, j.TranslatedCues, j.TotalCues = StatusQueued, 0, 0
}

// Submit validates path and queues a job for it. If the video already has a
// queued or running job, that job is returned with created == false. Invalid
// paths return an error wrapping ErrInvalidPath. A nil error means the job
// is saved (R2).
func (s *Service) Submit(ctx context.Context, path string) (job Job, created bool, err error) {
	return s.submit(ctx, path, nil)
}

// SubmitTriggered is Submit for a webhook. Once the job ends done, the
// instance in t is asked to rescan. A queued or running job without a
// trigger adopts t (R13); one that already has a trigger keeps it.
func (s *Service) SubmitTriggered(ctx context.Context, path string, t Trigger) (job Job, created bool, err error) {
	return s.submit(ctx, path, &t)
}

func (s *Service) submit(ctx context.Context, path string, trigger *Trigger) (Job, bool, error) {
	resolved, err := ResolveVideoPath(s.roots, path)
	if err != nil {
		return Job{}, false, err
	}
	// A client that disconnects must not leave the store and memory apart.
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.active[resolved]; ok {
		j := s.jobs[id]
		if trigger != nil && j.Trigger == nil {
			adopted := *j
			adopted.Trigger = trigger
			if err := s.store.Update(ctx, adopted); err != nil {
				return Job{}, false, err
			}
			j.Trigger = trigger // only this: the worker reads Path without the lock
			delete(s.unsaved, id)
			s.log.Info("translation adopted by webhook", "id", id, "instance", trigger.Instance)
		}
		return *j, false, nil
	}
	s.flush(ctx) // the store takes one unfinished job per path
	j := &Job{ID: newID(), Path: resolved, Status: StatusQueued, CreatedAt: time.Now().UTC(), Trigger: trigger}
	if err := s.store.Insert(ctx, *j); err != nil {
		return Job{}, false, err
	}
	s.enqueue(j)
	select {
	case s.wake <- struct{}{}:
	default:
	}
	s.log.Info("translation queued", "id", j.ID, "path", j.Path)
	return *j, true, nil
}

// enqueue adds a saved job to the end of the queue. s.mu must be held.
func (s *Service) enqueue(j *Job) {
	s.jobs[j.ID] = j
	s.active[j.Path] = j.ID
	s.queue = append(s.queue, j.ID)
}

// save writes the job's state to the store. A failure goes to the log and
// the job stays in memory, for flush to try again. s.mu must be held.
func (s *Service) save(ctx context.Context, j *Job) {
	if err := s.store.Update(context.WithoutCancel(ctx), *j); err != nil {
		s.log.Error("could not save translation", "id", j.ID, "status", j.Status, "err", err)
		s.jobs[j.ID], s.unsaved[j.ID] = j, j
		return
	}
	delete(s.unsaved, j.ID)
	if !j.FinishedAt.IsZero() {
		delete(s.jobs, j.ID)
	}
}

// flush tries again to save what the store refused. s.mu must be held.
func (s *Service) flush(ctx context.Context) {
	for _, j := range s.unsaved {
		s.save(ctx, j)
	}
}

// Get returns a snapshot of the job with id.
func (s *Service) Get(ctx context.Context, id string) (Job, bool, error) {
	s.mu.Lock()
	if j, ok := s.jobs[id]; ok {
		defer s.mu.Unlock()
		return *j, true, nil
	}
	s.mu.Unlock()
	return s.store.Get(ctx, id)
}

// Run processes queued jobs until ctx is done. A job that ctx cuts short
// goes back to the front of the queue (R4).
func (s *Service) Run(ctx context.Context) {
	for _, j := range s.rescans {
		if ctx.Err() != nil {
			break
		}
		s.requestRescan(ctx, j)
	}
	s.rescans = nil
	for ctx.Err() == nil {
		if j, ok := s.next(ctx); ok {
			s.process(ctx, j)
			continue
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flush(ctx) // the last chance to save
}

// next marks the first queued job as running. Its Path never changes, so the
// worker may read it without the lock.
func (s *Service) next(ctx context.Context) (*Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flush(ctx)
	if len(s.queue) == 0 {
		return nil, false
	}
	j := s.jobs[s.queue[0]]
	s.queue = s.queue[1:]
	j.Status = StatusRunning
	s.save(ctx, j)
	return j, true
}

func (s *Service) process(ctx context.Context, j *Job) {
	s.log.Info("translation started", "id", j.ID, "path", j.Path)
	res := s.run(ctx, j)

	s.mu.Lock()
	if ctx.Err() != nil && res.Status == StatusFailed {
		j.requeue()
		s.queue = slices.Insert(s.queue, 0, j.ID)
		s.save(ctx, j)
		s.mu.Unlock()
		s.log.Info("translation goes back to the queue: legarr is stopping", "id", j.ID, "path", j.Path)
		return
	}
	j.Status, j.Reason, j.Output, j.Source = res.Status, res.Reason, res.Output, res.Source
	j.FinishedAt = time.Now().UTC()
	delete(s.active, j.Path)
	rescan := res.Status == StatusDone && j.Trigger != nil && s.rescan != nil
	if rescan {
		j.Rescan = &Rescan{Status: RescanPending}
	}
	s.save(ctx, j)
	s.mu.Unlock()

	level := slog.LevelInfo
	if res.Status == StatusFailed {
		level = slog.LevelWarn
	}
	s.log.Log(ctx, level, "translation finished", "id", j.ID, "path", j.Path, "status", res.Status, "reason", res.Reason, "output", res.Output)

	if rescan {
		s.requestRescan(ctx, j)
	}
}

// run validates the path again, since the job may have waited through a
// change of media_roots or of the file (R6), and runs the job.
func (s *Service) run(ctx context.Context, j *Job) Result {
	resolved, err := ResolveVideoPath(s.roots, j.Path)
	if err == nil && resolved != j.Path {
		err = fmt.Errorf("%w: path now leads to another file", ErrInvalidPath)
	}
	if err != nil {
		detail := strings.TrimPrefix(err.Error(), ErrInvalidPath.Error()+": ")
		return Result{Status: StatusFailed, Reason: ReasonInvalidPath + ": " + detail}
	}
	return s.runner.Run(ctx, j.Path, func(done, total int) {
		s.mu.Lock()
		j.TranslatedCues, j.TotalCues = done, total
		s.mu.Unlock()
	})
}

// requestRescan runs in the worker: the adapter's timeout bounds the wait,
// and shutdown does not cut it short. A failure is recorded on the job,
// which stays done (R10).
func (s *Service) requestRescan(ctx context.Context, j *Job) {
	t := *j.Trigger // no longer changes once the job finished
	r, detail := Rescan{Status: RescanOK}, ""
	switch {
	case t.ItemID == 0:
		r = Rescan{Status: RescanFailed, Reason: ReasonMissingID}
	case s.rescan == nil: // only for a job of a previous run
		r = Rescan{Status: RescanFailed, Reason: "request_failed: no instance is configured"}
	default:
		if err := s.rescan.Rescan(context.WithoutCancel(ctx), t.Instance, t.ItemID); err != nil {
			r, detail = Rescan{Status: RescanFailed, Reason: err.Error()}, err.Error()
			if re, ok := errors.AsType[interface {
				error
				Reason() string
			}](err); ok {
				r.Reason = re.Reason()
			}
		}
	}
	s.mu.Lock()
	j.Rescan = &r
	s.save(ctx, j)
	s.mu.Unlock()

	if r.Status == RescanFailed {
		s.log.Warn("rescan failed", "id", j.ID, "instance", t.Instance, "item_id", t.ItemID, "reason", r.Reason, "err", detail)
		return
	}
	s.log.Info("rescan requested", "id", j.ID, "instance", t.Instance, "item_id", t.ItemID)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return hex.EncodeToString(b)
}
