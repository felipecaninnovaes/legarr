package translation

import (
	"context"
	"errors"
	"slices"
	"sync"
)

// fakeTranslator records batches and answers with respond, or by prefixing
// every line with "pt:" when respond is nil.
type fakeTranslator struct {
	mu      sync.Mutex
	calls   []Batch
	respond func(call int, b Batch) ([]Line, error)
}

func (f *fakeTranslator) Translate(_ context.Context, b Batch) ([]Line, error) {
	f.mu.Lock()
	f.calls = append(f.calls, b)
	call := len(f.calls)
	respond := f.respond
	f.mu.Unlock()
	if respond != nil {
		return respond(call, b)
	}
	return echo(b), nil
}

func (f *fakeTranslator) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func echo(b Batch) []Line {
	out := make([]Line, len(b.Lines))
	for i, l := range b.Lines {
		out[i] = Line{ID: l.ID, Text: "pt:" + l.Text}
	}
	return out
}

// fakeProber serves fixed tracks; data maps a track index to its content.
type fakeProber struct {
	tracks     []Track
	data       map[int][]byte
	tracksErr  error
	extractErr error
}

func (f *fakeProber) Tracks(context.Context, string) ([]Track, error) {
	return f.tracks, f.tracksErr
}

func (f *fakeProber) Extract(_ context.Context, _ string, t Track) ([]byte, error) {
	if f.extractErr != nil {
		return nil, f.extractErr
	}
	return f.data[t.Index], nil
}

var errStore = errors.New("disk full")

// memStore is a Store in memory. It outlives a Service, so a second one over
// the same memStore is a restart.
type memStore struct {
	mu         sync.Mutex
	jobs       []Job
	failInsert bool
	failUpdate func(Job) bool
}

func (m *memStore) setFailUpdate(f func(Job) bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failUpdate = f
}

func (m *memStore) filter(keep func(Job) bool) []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Job
	for _, j := range m.jobs {
		if keep(j) {
			out = append(out, j)
		}
	}
	return out
}

func (m *memStore) Unfinished(context.Context) ([]Job, error) {
	return m.filter(func(j Job) bool { return !finished(j) }), nil
}

func (m *memStore) PendingRescans(context.Context) ([]Job, error) {
	return m.filter(func(j Job) bool { return finished(j) && j.Rescan != nil && j.Rescan.Status == RescanPending }), nil
}

func (m *memStore) Insert(_ context.Context, j Job) error {
	if len(m.filter(func(o Job) bool { return !finished(o) && o.Path == j.Path })) > 0 {
		return errors.New("path already has an unfinished job")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failInsert {
		return errStore
	}
	m.jobs = append(m.jobs, j)
	return nil
}

func (m *memStore) Update(_ context.Context, j Job) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failUpdate != nil && m.failUpdate(j) {
		return errStore
	}
	for i := range m.jobs {
		if m.jobs[i].ID == j.ID {
			m.jobs[i] = j
		}
	}
	return nil
}

func (m *memStore) Get(_ context.Context, id string) (Job, bool, error) {
	found := m.filter(func(j Job) bool { return j.ID == id })
	if len(found) == 0 {
		return Job{}, false, nil
	}
	return found[0], true, nil
}

func (m *memStore) Finished(_ context.Context, limit, offset int) ([]Job, int, error) {
	all := m.filter(finished)
	slices.SortStableFunc(all, func(a, b Job) int { return b.FinishedAt.Compare(a.FinishedAt) })
	start := min(offset, len(all))
	return all[start:min(start+limit, len(all))], len(all), nil
}

func (m *memStore) DeleteFinished(_ context.Context, id string) (bool, error) {
	return m.delete(func(j Job) bool { return finished(j) && j.ID == id }) > 0, nil
}

func (m *memStore) DeleteAllFinished(context.Context) (int, error) {
	return m.delete(finished), nil
}

func (m *memStore) delete(match func(Job) bool) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	before := len(m.jobs)
	m.jobs = slices.DeleteFunc(m.jobs, match)
	return before - len(m.jobs)
}
