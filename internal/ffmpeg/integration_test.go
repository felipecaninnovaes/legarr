package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
	"github.com/felipecaninnovaes/legarr/internal/translation"
)

const (
	srtEN = "1\n00:00:00,500 --> 00:00:01,200\nHello there.\n\n2\n00:00:01,500 --> 00:00:02,750\n<i>Goodbye.</i>\n"
	assJA = "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\n" +
		"Format: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n" +
		"Style: Default,Arial,20,&H00FFFFFF,&H000000FF,&H00000000,&H00000000,0,0,0,0,100,100,0,0,1,2,0,2,10,10,10,1\n\n" +
		"[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:00.50,0:00:01.20,Default,,0,0,0,,{\\i1}Konnichiwa{\\i0}\n"
)

// makeMKV builds a 3-second MKV with an English SRT track and a Japanese ASS
// track, or skips the test when ffmpeg is unavailable.
func makeMKV(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed; run inside devbox shell (CI has it)")
	}
	dir := t.TempDir()
	for name, data := range map[string]string{"en.srt": srtEN, "ja.ass": assJA} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	video := filepath.Join(dir, "Show S01E01.mkv")
	cmd := exec.Command("ffmpeg", "-nostdin", "-v", "error",
		"-f", "lavfi", "-i", "color=c=black:s=64x64:d=3",
		"-i", filepath.Join(dir, "en.srt"), "-i", filepath.Join(dir, "ja.ass"),
		"-map", "0", "-map", "1", "-map", "2", "-c:v", "mpeg4", "-c:s", "copy",
		"-metadata:s:s:0", "language=eng", "-metadata:s:s:1", "language=jpn", "-disposition:s:1", "forced",
		video)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	for _, name := range []string{"en.srt", "ja.ass"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	return video
}

func TestProbeAndExtract(t *testing.T) {
	video := makeMKV(t)
	p := New()
	tracks, err := p.Tracks(context.Background(), video)
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].Codec != "subrip" || tracks[0].Language != "eng" ||
		tracks[1].Codec != "ass" || tracks[1].Language != "jpn" || !tracks[1].Forced {
		t.Fatalf("tracks = %+v", tracks)
	}
	for _, tr := range tracks {
		data, err := p.Extract(context.Background(), video, tr)
		if err != nil {
			t.Fatalf("extract %d: %v", tr.Index, err)
		}
		format := subtitle.FormatSRT
		if tr.Codec == "ass" {
			format = subtitle.FormatASS
		}
		doc, err := subtitle.Parse(format, data)
		if err != nil || len(doc.Cues) == 0 {
			t.Errorf("extracted %s track: %d cues, %v\n%s", tr.Codec, len(doc.Cues), err, data)
		}
	}
}

type prefixTranslator struct{}

func (prefixTranslator) Translate(_ context.Context, b translation.Batch) ([]translation.Line, error) {
	out := make([]translation.Line, len(b.Lines))
	for i, l := range b.Lines {
		out[i] = translation.Line{ID: l.ID, Text: "pt:" + l.Text}
	}
	return out, nil
}

// CA30: the full flow with real ffprobe/ffmpeg and a fake translator.
func TestEndToEndMKV(t *testing.T) {
	video := makeMKV(t)
	r := &translation.Runner{
		Prober:     New(),
		Translator: prefixTranslator{},
		Languages:  []string{"en"},
		Batch:      translation.BatchOptions{Size: 50},
	}
	res := r.Run(context.Background(), video, nil)
	if res.Status != translation.StatusDone {
		t.Fatalf("result = %+v", res)
	}
	want := filepath.Join(filepath.Dir(video), "Show S01E01.pt-BR.srt")
	if res.Output != want || res.Source == nil || res.Source.Kind != translation.KindEmbedded {
		t.Errorf("result = %+v", res)
	}
	out, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"pt:Hello there.", "<i>pt:Goodbye.</i>", "00:00:00,500 --> 00:00:01,200", "00:00:01,500 --> 00:00:02,750"} {
		if !strings.Contains(string(out), s) {
			t.Errorf("output lacks %q:\n%s", s, out)
		}
	}
}

func TestExtractTooLarge(t *testing.T) {
	video := makeMKV(t)
	p := New()
	p.MaxOutput = 10
	tracks, err := p.Tracks(context.Background(), video)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Extract(context.Background(), video, tracks[0]); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("err = %v, want size limit error", err)
	}
}
