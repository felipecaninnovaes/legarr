package translation

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

// ErrOutputExists means the destination subtitle already exists.
var ErrOutputExists = errors.New("output already exists")

// outputPath is "<video without extension>.pt-BR.<srt|ass>" (R8).
func outputPath(video string, f subtitle.Format) string {
	return strings.TrimSuffix(video, filepath.Ext(video)) + "." + TargetLanguage + "." + string(f)
}

// writeAtomic creates path with data without ever overwriting it: the data
// goes to a temp file in the same directory (named so it is never taken for
// a subtitle), which is then hard-linked into place. Filesystems without hard
// links fall back to check-then-rename. The temp file is always removed. If ctx
// is done by then, nothing is put in place.
func writeAtomic(ctx context.Context, path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".legarr-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()

	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		// Media servers usually run as another user and must read it.
		err = os.Chmod(tmp.Name(), 0o644) //nolint:gosec // subtitles are meant to be world-readable
	}
	if err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	err = os.Link(tmp.Name(), path)
	if errors.Is(err, fs.ErrExist) {
		return ErrOutputExists
	}
	if err == nil {
		return nil
	}
	if _, serr := os.Lstat(path); serr == nil {
		return ErrOutputExists
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("move into place: %w", err)
	}
	return nil
}
