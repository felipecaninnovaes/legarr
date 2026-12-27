package translation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// TargetLanguage is the only translation target in this version.
const TargetLanguage = "pt-BR"

const (
	maxAttempts  = 3
	contextLines = 5
)

// Line is one cue's text, numbered from 1 within a job.
type Line struct {
	ID   int
	Text string
}

// Batch is a group of lines translated in one provider call. Context holds
// the translations of the lines right before it, for continuity.
type Batch struct {
	SourceLanguage string
	TargetLanguage string
	Context        []string
	Lines          []Line
}

// Translator translates a batch, returning one line per ID sent. Line texts
// may contain <N> tag markers and "\n" line breaks, which must be kept.
type Translator interface {
	Translate(ctx context.Context, b Batch) ([]Line, error)
}

// BatchOptions controls how a job is split into provider calls.
type BatchOptions struct {
	Size           int
	SourceLanguage string
	RetryDelay     time.Duration // wait before each retry
}

// translateAll translates texts in batches (R6), validating and retrying
// each one (R7). progress, if set, is called after every batch.
func translateAll(ctx context.Context, tr Translator, texts []string, o BatchOptions, progress func(done, total int)) ([]string, error) {
	size := max(o.Size, 1)
	out := make([]string, 0, len(texts))
	for start := 0; start < len(texts); start += size {
		end := min(start+size, len(texts))
		b := Batch{
			SourceLanguage: o.SourceLanguage,
			TargetLanguage: TargetLanguage,
			Context:        slices.Clone(out[max(0, len(out)-contextLines):]),
		}
		for i := start; i < end; i++ {
			b.Lines = append(b.Lines, Line{ID: i + 1, Text: texts[i]})
		}
		got, err := translateBatch(ctx, tr, b, o.RetryDelay)
		if err != nil {
			return nil, fmt.Errorf("batch %d (cues %d-%d): %w", start/size+1, start+1, end, err)
		}
		out = append(out, got...)
		if progress != nil {
			progress(len(out), len(texts))
		}
	}
	return out, nil
}

func translateBatch(ctx context.Context, tr Translator, b Batch, delay time.Duration) ([]string, error) {
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			if werr := sleep(ctx, delay); werr != nil {
				return nil, werr
			}
		}
		var lines []Line
		lines, err = tr.Translate(ctx, b)
		if err == nil {
			var texts []string
			if texts, err = validate(b, lines); err == nil {
				return texts, nil
			}
		}
		if ctx.Err() != nil {
			return nil, errors.Join(err, ctx.Err())
		}
		err = fmt.Errorf("attempt %d: %w", attempt, err)
	}
	return nil, err
}

// validate checks that got has exactly one non-empty text per ID in b and
// returns the texts in ID order.
func validate(b Batch, got []Line) ([]string, error) {
	want := make(map[int]int, len(b.Lines)) // id → position
	for i, l := range b.Lines {
		want[l.ID] = i
	}
	texts := make([]string, len(b.Lines))
	seen := make(map[int]bool, len(got))
	var extra, repeated, blank []int
	for _, l := range got {
		pos, ok := want[l.ID]
		switch {
		case !ok:
			extra = append(extra, l.ID)
		case seen[l.ID]:
			repeated = append(repeated, l.ID)
		case strings.TrimSpace(l.Text) == "":
			blank = append(blank, l.ID)
		default:
			texts[pos] = l.Text
		}
		seen[l.ID] = true
	}
	var missing []int
	for _, l := range b.Lines {
		if !seen[l.ID] {
			missing = append(missing, l.ID)
		}
	}
	var problems []string
	for _, p := range []struct {
		label string
		ids   []int
	}{{"missing ids", missing}, {"unexpected ids", extra}, {"repeated ids", repeated}, {"empty text for ids", blank}} {
		if len(p.ids) > 0 {
			problems = append(problems, fmt.Sprintf("%s %v", p.label, p.ids))
		}
	}
	if len(problems) > 0 {
		return nil, fmt.Errorf("invalid translation: %s", strings.Join(problems, ", "))
	}
	return texts, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
