package translation

import (
	"context"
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
