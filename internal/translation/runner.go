package translation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

// Status is the state of a translation job.
type Status string

// Job statuses.
const (
	StatusQueued   Status = "queued"
	StatusRunning  Status = "running"
	StatusDone     Status = "done"
	StatusSkipped  Status = "skipped"
	StatusFailed   Status = "failed"
	StatusCanceled Status = "canceled"
)

// Reason codes that start Result.Reason, optionally followed by ": detail".
const (
	ReasonAlreadyHasPortuguese = "already_has_portuguese"
	ReasonNoSource             = "no_source"
	ReasonEmptySource          = "empty_source"
	ReasonOutputExists         = "output_exists"
	ReasonProbeError           = "probe_error"
	ReasonExtractError         = "extract_error"
	ReasonReadError            = "read_error"
	ReasonParseError           = "parse_error"
	ReasonTranslationFailed    = "translation_failed"
	ReasonWriteError           = "write_error"
	ReasonInvalidPath          = "invalid_path"
	ReasonInterrupted          = "interrupted"
)

// MaxSourceBytes bounds a source subtitle; real ones are well under 5 MB.
const MaxSourceBytes = 50 << 20

var maxSourceBytes int64 = MaxSourceBytes // lowered in tests

// Result is how a job ended.
type Result struct {
	Status Status
	Reason string
	Output string     // done only
	Source *Candidate // once a source was chosen
}

// Runner translates the subtitle of one video at a time.
type Runner struct {
	Prober     Prober
	Translator Translator
	Languages  []string // source languages, in order of preference
	Batch      BatchOptions
}

// Run processes video, which must be an already validated path. progress,
// if set, gets the number of translated cues once the source is parsed and
// after every batch. Run never modifies existing files.
func (r *Runner) Run(ctx context.Context, video string, progress func(done, total int)) Result {
	cands, err := DiscoverExternal(video)
	if err != nil {
		return failed(ReasonProbeError, err)
	}
	tracks, err := r.Prober.Tracks(ctx, video)
	if err != nil {
		return failed(ReasonProbeError, err)
	}
	for _, t := range tracks {
		cands = append(cands, trackCandidate(t))
	}
	if HasPortuguese(cands) {
		return Result{Status: StatusSkipped, Reason: ReasonAlreadyHasPortuguese}
	}
	src, ok := SelectSource(cands, r.Languages)
	if !ok {
		return Result{Status: StatusSkipped, Reason: ReasonNoSource}
	}
	res := r.translate(ctx, video, src, progress)
	res.Source = &src
	return res
}

func (r *Runner) translate(ctx context.Context, video string, src Candidate, progress func(done, total int)) Result {
	out := outputPath(video, src.Format)
	// Checked again atomically on write; this avoids paying for a translation.
	if _, err := os.Lstat(out); err == nil {
		return Result{Status: StatusSkipped, Reason: ReasonOutputExists}
	}

	var data []byte
	var err error
	if src.Kind == KindExternal {
		data, err = readLimited(src.File, maxSourceBytes)
		if err != nil {
			return failed(ReasonReadError, err)
		}
	} else {
		data, err = r.Prober.Extract(ctx, video, Track{Index: src.Track, Codec: string(src.Format), Language: src.Language})
		if err != nil {
			return failed(ReasonExtractError, err)
		}
	}

	doc, err := subtitle.Parse(src.Format, data)
	if err != nil {
		return failed(ReasonParseError, err)
	}
	if len(doc.Cues) == 0 {
		return Result{Status: StatusSkipped, Reason: ReasonEmptySource}
	}
	texts := make([]string, len(doc.Cues))
	for i, c := range doc.Cues {
		texts[i] = c.Text
	}
	if progress != nil {
		progress(0, len(texts))
	}

	opts := r.Batch
	opts.SourceLanguage, _ = parseLang(src.Language)
	translated, err := translateAll(ctx, r.Translator, texts, opts, progress)
	if err != nil {
		return failed(ReasonTranslationFailed, err)
	}
	rendered, err := doc.Render(translated)
	if err != nil {
		return failed(ReasonTranslationFailed, err)
	}
	if err := writeAtomic(ctx, out, rendered); err != nil {
		if errors.Is(err, ErrOutputExists) {
			return Result{Status: StatusSkipped, Reason: ReasonOutputExists}
		}
		return failed(ReasonWriteError, err)
	}
	return Result{Status: StatusDone, Output: out}
}

// readLimited reads a file, failing if it is larger than limit bytes.
func readLimited(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // a sidecar of a validated video path
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d MB", path, limit>>20)
	}
	return data, nil
}

func failed(reason string, err error) Result {
	return Result{Status: StatusFailed, Reason: fmt.Sprintf("%s: %v", reason, err)}
}
