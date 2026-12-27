package translation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func texts(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("line %d", i+1)
	}
	return out
}

func opts() BatchOptions { return BatchOptions{Size: 50, SourceLanguage: "en"} }

// CA11: 120 cues in batches of 50 → 50, 50, 20 with sequential IDs and the
// previous batch's last lines as context.
func TestBatches(t *testing.T) {
	tr := &fakeTranslator{}
	got, err := translateAll(context.Background(), tr, texts(120), opts(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tr.calls) != 3 {
		t.Fatalf("calls = %d, want 3", len(tr.calls))
	}
	for i, size := range []int{50, 50, 20} {
		b := tr.calls[i]
		if len(b.Lines) != size {
			t.Errorf("batch %d size = %d, want %d", i, len(b.Lines), size)
		}
		for j, l := range b.Lines {
			if want := i*50 + j + 1; l.ID != want || l.Text != fmt.Sprintf("line %d", want) {
				t.Errorf("batch %d line %d = %+v, want id %d", i, j, l, want)
			}
		}
		if b.SourceLanguage != "en" || b.TargetLanguage != "pt-BR" {
			t.Errorf("batch %d languages = %s→%s", i, b.SourceLanguage, b.TargetLanguage)
		}
	}
	if len(tr.calls[0].Context) != 0 {
		t.Errorf("first batch context = %q, want none", tr.calls[0].Context)
	}
	wantCtx := []string{"pt:line 46", "pt:line 47", "pt:line 48", "pt:line 49", "pt:line 50"}
	if fmt.Sprint(tr.calls[1].Context) != fmt.Sprint(wantCtx) {
		t.Errorf("second batch context = %q, want %q", tr.calls[1].Context, wantCtx)
	}
	if len(got) != 120 || got[0] != "pt:line 1" || got[119] != "pt:line 120" {
		t.Errorf("result = %d texts, first %q, last %q", len(got), got[0], got[len(got)-1])
	}
}

// CA14: an invalid first answer is retried.
func TestRetryThenSuccess(t *testing.T) {
	tr := &fakeTranslator{respond: func(call int, b Batch) ([]Line, error) {
		if call == 1 {
			return echo(b)[1:], nil // drops the first ID
		}
		return echo(b), nil
	}}
	got, err := translateAll(context.Background(), tr, texts(3), opts(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if tr.callCount() != 2 || got[0] != "pt:line 1" {
		t.Errorf("calls = %d, got = %q", tr.callCount(), got)
	}
}

func TestValidation(t *testing.T) {
	tests := []struct {
		name   string
		mangle func([]Line) []Line
		want   string
	}{
		{"missing", func(l []Line) []Line { return l[:2] }, "missing ids [3]"},
		{"extra", func(l []Line) []Line { return append(l, Line{ID: 9, Text: "x"}) }, "unexpected ids [9]"},
		{"repeated", func(l []Line) []Line { return append(l, l[0]) }, "repeated ids [1]"},
		{"empty text", func(l []Line) []Line { l[1].Text = "  "; return l }, "empty text for ids [2]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := &fakeTranslator{respond: func(_ int, b Batch) ([]Line, error) { return tt.mangle(echo(b)), nil }}
			_, err := translateAll(context.Background(), tr, texts(3), opts(), nil)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

// CA15: an always-invalid answer is tried exactly three times.
func TestExhaustedRetries(t *testing.T) {
	tr := &fakeTranslator{respond: func(_ int, b Batch) ([]Line, error) {
		return append(echo(b), Line{ID: 99, Text: "extra"}), nil
	}}
	_, err := translateAll(context.Background(), tr, texts(10), opts(), nil)
	if err == nil || !strings.Contains(err.Error(), "unexpected ids [99]") {
		t.Fatalf("err = %v", err)
	}
	if tr.callCount() != 3 {
		t.Errorf("calls = %d, want 3", tr.callCount())
	}
}

// CA16: provider errors are retried and then fail the translation.
func TestTranslatorError(t *testing.T) {
	boom := errors.New("provider returned 500")
	tr := &fakeTranslator{respond: func(int, Batch) ([]Line, error) { return nil, boom }}
	_, err := translateAll(context.Background(), tr, texts(10), opts(), nil)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if tr.callCount() != 3 {
		t.Errorf("calls = %d, want 3", tr.callCount())
	}
}

func TestCanceledContextStopsRetries(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	tr := &fakeTranslator{respond: func(int, Batch) ([]Line, error) {
		cancel()
		return nil, context.Canceled
	}}
	_, err := translateAll(ctx, tr, texts(10), opts(), nil)
	if !errors.Is(err, context.Canceled) || tr.callCount() != 1 {
		t.Errorf("err = %v, calls = %d", err, tr.callCount())
	}
}

func TestProgressCallback(t *testing.T) {
	var got []string
	progress := func(done, total int) { got = append(got, fmt.Sprintf("%d/%d", done, total)) }
	if _, err := translateAll(context.Background(), &fakeTranslator{}, texts(120), opts(), progress); err != nil {
		t.Fatal(err)
	}
	if want := "[50/120 100/120 120/120]"; fmt.Sprint(got) != want {
		t.Errorf("progress = %v, want %s", got, want)
	}
}
