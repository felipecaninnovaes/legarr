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
