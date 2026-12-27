package translation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrInvalidPath is wrapped by every ResolveVideoPath rejection.
var ErrInvalidPath = errors.New("invalid path")

var videoExts = []string{".mkv", ".mp4", ".m4v", ".avi", ".webm", ".mov", ".ts"}

// ResolveVideoPath validates a user-supplied video path (R12) and returns it
// with symlinks resolved. The path must be absolute, without "..", inside one
// of roots once resolved, and an existing regular file with a video extension.
func ResolveVideoPath(roots []string, p string) (string, error) {
	invalid := func(msg string) (string, error) { return "", fmt.Errorf("%w: %s", ErrInvalidPath, msg) }
	switch {
	case !utf8.ValidString(p):
		return invalid("path must be valid UTF-8")
	case !filepath.IsAbs(p):
		return invalid("path must be absolute")
	case slices.Contains(strings.Split(filepath.ToSlash(p), "/"), ".."):
		return invalid(`path must not contain ".."`)
	}

	resolvedRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		if rr, err := filepath.EvalSymlinks(r); err == nil {
			resolvedRoots = append(resolvedRoots, rr)
		}
	}
	resolved, err := filepath.EvalSymlinks(p)
	if err != nil {
		// Do not reveal whether files outside the media roots exist.
		if !within(roots, filepath.Clean(p)) && !within(resolvedRoots, filepath.Clean(p)) {
			return invalid("path is outside the media roots")
		}
		return invalid("file not found")
	}
	if !within(resolvedRoots, resolved) {
		return invalid("path is outside the media roots")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return invalid("not a regular file")
	}
	if !slices.Contains(videoExts, strings.ToLower(filepath.Ext(resolved))) {
		return invalid("not a video file (expected one of " + strings.Join(videoExts, ", ") + ")")
	}
	return resolved, nil
}

func within(roots []string, p string) bool {
	for _, r := range roots {
		rel, err := filepath.Rel(r, p)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}
