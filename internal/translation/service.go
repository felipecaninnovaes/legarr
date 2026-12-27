package translation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
}

// JobRunner processes one video; *Runner implements it.
type JobRunner interface {
	Run(ctx context.Context, video string, progress func(done, total int)) Result
}

// Service queues translation jobs in memory and runs them one at a time
// (R13). Jobs are lost on restart.
type Service struct {
	runner JobRunner
	roots  []string
	log    *slog.Logger

	mu     sync.Mutex
	jobs   map[string]*Job
	active map[string]string // resolved path → id of a queued or running job
	queue  []string
	wake   chan struct{}
}

// NewService returns a service that accepts videos under roots. Call Run to
// start processing.
func NewService(r JobRunner, roots []string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{
		runner: r,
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
	resolved, err := ResolveVideoPath(s.roots, path)
	if err != nil {
		return Job{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if id, ok := s.active[resolved]; ok {
		return *s.jobs[id], false, nil
	}
	j := &Job{ID: newID(), Path: resolved, Status: StatusQueued, CreatedAt: time.Now().UTC()}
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
	s.mu.Unlock()

	level := slog.LevelInfo
	if res.Status == StatusFailed {
		level = slog.LevelWarn
	}
	s.log.Log(ctx, level, "translation finished", "id", id, "path", path, "status", res.Status, "reason", res.Reason, "output", res.Output)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (crypto/rand)
	return hex.EncodeToString(b)
}
