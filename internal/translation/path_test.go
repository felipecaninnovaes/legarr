package translation

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveVideoPath(t *testing.T) {
	media := t.TempDir()
	outside := t.TempDir()
	for _, f := range []string{filepath.Join(media, "a.mkv"), filepath.Join(media, "B.MP4"), filepath.Join(media, "notes.txt"), filepath.Join(outside, "x.mkv")} {
		if err := os.WriteFile(f, []byte("v"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(media, "dir.mkv"), 0o750); err != nil {
		t.Fatal(err)
	}
	mustSymlink(t, filepath.Join(outside, "x.mkv"), filepath.Join(media, "escape.mkv"))
	mustSymlink(t, filepath.Join(media, "a.mkv"), filepath.Join(media, "alias.mkv"))
	// A media root that is itself a symlink.
	linkedRoot := filepath.Join(t.TempDir(), "library")
	mustSymlink(t, media, linkedRoot)

	realMedia, err := filepath.EvalSymlinks(media)
	if err != nil {
		t.Fatal(err)
	}
	roots := []string{linkedRoot, "/does/not/exist"}

	ok := []struct{ in, want string }{
		{filepath.Join(linkedRoot, "a.mkv"), filepath.Join(realMedia, "a.mkv")},
		{filepath.Join(media, "a.mkv"), filepath.Join(realMedia, "a.mkv")},
		{filepath.Join(media, "alias.mkv"), filepath.Join(realMedia, "a.mkv")},
		{filepath.Join(media, "B.MP4"), filepath.Join(realMedia, "B.MP4")},
	}
	for _, tt := range ok {
		got, err := ResolveVideoPath(roots, tt.in)
		if err != nil || got != tt.want {
			t.Errorf("ResolveVideoPath(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}

	// CA21, CA22: everything else is rejected.
	bad := []string{
		"/etc/passwd",
		media + "/../etc/passwd",
		media + "/sub/../a.mkv",
		filepath.Join(media, "escape.mkv"),
		filepath.Join(media, "dir.mkv"),
		filepath.Join(media, "missing.mkv"),
		filepath.Join(media, "notes.txt"),
		filepath.Join(outside, "x.mkv"),
		"a.mkv",
		"",
		media + "/\xff.mkv",
	}
	for _, in := range bad {
		if got, err := ResolveVideoPath(roots, in); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("ResolveVideoPath(%q) = %q, %v; want ErrInvalidPath", in, got, err)
		}
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
