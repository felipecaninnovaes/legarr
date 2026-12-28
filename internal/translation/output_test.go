package translation

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

// CA17: the output sits next to the video, named after it.
func TestOutputPath(t *testing.T) {
	tests := []struct {
		video  string
		format subtitle.Format
		want   string
	}{
		{"/tv/Show/Show S01E01.mkv", subtitle.FormatSRT, "/tv/Show/Show S01E01.pt-BR.srt"},
		{"/tv/Show/Show S01E01.mkv", subtitle.FormatASS, "/tv/Show/Show S01E01.pt-BR.ass"},
		{"/movies/Film (2020).v2.mp4", subtitle.FormatSRT, "/movies/Film (2020).v2.pt-BR.srt"},
	}
	for _, tt := range tests {
		if got := outputPath(tt.video, tt.format); got != tt.want {
			t.Errorf("outputPath(%q, %s) = %q, want %q", tt.video, tt.format, got, tt.want)
		}
	}
}

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "v.pt-BR.srt")
	if err := writeAtomic(context.Background(), dst, []byte("olá")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dst)
	if err != nil || string(data) != "olá" {
		t.Fatalf("content = %q, %v", data, err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Errorf("perm = %o, want 644 (media servers must read it)", perm)
	}
	assertOnlyFiles(t, dir, "v.pt-BR.srt")
}

// CA18: an existing file is never overwritten.
func TestWriteAtomicExisting(t *testing.T) {
	dir := t.TempDir()
	dst := filepath.Join(dir, "v.pt-BR.ass")
	if err := os.WriteFile(dst, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := writeAtomic(context.Background(), dst, []byte("new"))
	if !errors.Is(err, ErrOutputExists) {
		t.Fatalf("err = %v, want ErrOutputExists", err)
	}
	if data, _ := os.ReadFile(dst); len(data) != 0 {
		t.Errorf("existing file changed to %q", data)
	}
	assertOnlyFiles(t, dir, "v.pt-BR.ass")
}

func TestWriteAtomicReadOnlyDir(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := writeAtomic(context.Background(), filepath.Join(dir, "v.pt-BR.srt"), []byte("x")); err == nil {
		t.Fatal("want error writing to a read-only directory")
	}
	assertOnlyFiles(t, dir)
}

// assertOnlyFiles fails if dir holds anything besides names (e.g. temp files).
func assertOnlyFiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	for _, e := range entries {
		if !want[e.Name()] {
			t.Errorf("unexpected file %q in %s", e.Name(), dir)
		}
	}
}
