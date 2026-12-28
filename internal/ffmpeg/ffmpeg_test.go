package ffmpeg

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/translation"
)

func TestParseStreams(t *testing.T) {
	data, err := os.ReadFile("testdata/ffprobe-streams.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseStreams(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []translation.Track{
		{Index: 2, Codec: "ass", Language: "eng", Title: "Full Subtitles"},
		{Index: 3, Codec: "ass", Language: "eng", Title: "Signs & Songs", Forced: true},
		{Index: 4, Codec: "subrip", Language: "por", HearingImpaired: true},
		{Index: 5, Codec: "hdmv_pgs_subtitle"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d tracks: %+v", len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("track %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if _, err := parseStreams([]byte("not json")); err == nil {
		t.Error("parseStreams(garbage): want error")
	}
}

func TestExtractArgs(t *testing.T) {
	args, err := extractArgs("/media/-weird name.mkv", translation.Track{Index: 3, Codec: "subrip"})
	if err != nil {
		t.Fatal(err)
	}
	want := "-nostdin -v error -i file:/media/-weird name.mkv -map 0:3 -c:s copy -f srt pipe:1"
	if got := strings.Join(args, " "); got != want {
		t.Errorf("args = %s\nwant   %s", got, want)
	}
	if _, err := extractArgs("/m.mkv", translation.Track{Index: 1, Codec: "hdmv_pgs_subtitle"}); err == nil {
		t.Error("image track: want error")
	}
}

func TestMissingBinary(t *testing.T) {
	p := &Prober{FFprobe: "legarr-no-such-ffprobe", FFmpeg: "legarr-no-such-ffmpeg"}
	_, err := p.Tracks(context.Background(), "/media/a.mkv")
	if !errors.Is(err, ErrNotInstalled) || !strings.Contains(err.Error(), "legarr-no-such-ffprobe") {
		t.Errorf("Tracks err = %v", err)
	}
	_, err = p.Extract(context.Background(), "/media/a.mkv", translation.Track{Index: 2, Codec: "subrip"})
	if !errors.Is(err, ErrNotInstalled) {
		t.Errorf("Extract err = %v", err)
	}
}

// A command that is still writing when the limit cuts it off dies of a broken
// pipe. The error must be the cause, not that consequence.
func TestRunTooLarge(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := run(ctx, "yes", 10); err == nil || !strings.Contains(err.Error(), "larger than 10 bytes") {
		t.Errorf("err = %v, want size limit error", err)
	}
}
