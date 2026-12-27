package translation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

const (
	srtEN = "1\n00:00:01,000 --> 00:00:02,000\nHello\n\n2\n00:00:03,000 --> 00:00:04,500\n<i>Bye</i>\n"
	assEN = "[Script Info]\nScriptType: v4.00+\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n[Events]\n" +
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:01.00,0:00:02.50,Default,,0,0,0,,{\\an8}{\\i1}Hello{\\i0} there\\Nfriend\n"
	video = "Show S01E01.mkv"
)

type runCase struct {
	files     map[string]string // sidecar files next to the video
	prober    *fakeProber
	translate func(call int, b Batch) ([]Line, error)
}

// run executes a job in a fresh directory and returns its result, the
// directory and the fake translator.
func run(t *testing.T, c runCase) (Result, string, *fakeTranslator) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{video: "not really a video"}
	for k, v := range c.files {
		files[k] = v
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if c.prober == nil {
		c.prober = &fakeProber{}
	}
	tr := &fakeTranslator{respond: c.translate}
	r := &Runner{Prober: c.prober, Translator: tr, Languages: []string{"en", "es"}, Batch: BatchOptions{Size: 50}}
	return r.Run(context.Background(), filepath.Join(dir, video), nil), dir, tr
}

func embedded(index int, lang, codec string) Track {
	return Track{Index: index, Codec: codec, Language: lang}
}

func TestRunSkips(t *testing.T) {
	tests := []struct {
		name   string
		c      runCase
		reason string
	}{
		{"CA1 sidecar pt-BR", runCase{files: map[string]string{"Show S01E01.pt-BR.srt": srtEN, "Show S01E01.en.srt": srtEN}}, ReasonAlreadyHasPortuguese},
		{"CA4 embedded pob", runCase{prober: &fakeProber{tracks: []Track{embedded(2, "pob", "subrip"), embedded(3, "eng", "subrip")}}}, ReasonAlreadyHasPortuguese},
		{"CA4 embedded pt", runCase{prober: &fakeProber{tracks: []Track{embedded(2, "pt", "ass")}}}, ReasonAlreadyHasPortuguese},
		{"CA9 image only", runCase{prober: &fakeProber{tracks: []Track{embedded(2, "eng", "hdmv_pgs_subtitle")}}}, ReasonNoSource},
		{"CA10 no subtitles", runCase{}, ReasonNoSource},
		{"empty source", runCase{files: map[string]string{"Show S01E01.en.srt": "1\n00:00:01,000 --> 00:00:02,000\n<i></i>\n"}}, ReasonEmptySource},
		{"CA18 existing output", runCase{files: map[string]string{"Show S01E01.pt-BR.ass": "", "Show S01E01.en.ass": assEN}}, ReasonOutputExists},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, dir, tr := run(t, tt.c)
			if res.Status != StatusSkipped || res.Reason != tt.reason {
				t.Fatalf("result = %+v, want skipped/%s", res, tt.reason)
			}
			if n := tr.callCount(); n != 0 {
				t.Errorf("translator called %d times", n)
			}
			for name, data := range tt.c.files {
				got, _ := os.ReadFile(filepath.Join(dir, name))
				if string(got) != data {
					t.Errorf("%s changed", name)
				}
			}
			assertOnlyFiles(t, dir, append(keys(tt.c.files), video)...)
		})
	}
}

func TestRunSourceSelection(t *testing.T) {
	tests := []struct {
		name   string
		c      runCase
		source Candidate
		output string
	}{
		{
			"CA2 forced por does not count",
			runCase{prober: &fakeProber{
				tracks: []Track{{Index: 2, Codec: "subrip", Language: "por", Forced: true}, embedded(3, "eng", "subrip")},
				data:   map[int][]byte{3: []byte(srtEN)},
			}},
			Candidate{Language: "eng", Kind: KindEmbedded, Format: subtitle.FormatSRT, Track: 3},
			"Show S01E01.pt-BR.srt",
		},
		{
			"CA3 pt-PT does not count",
			runCase{files: map[string]string{"Show S01E01.pt-PT.srt": srtEN, "Show S01E01.en.srt": srtEN}},
			Candidate{Language: "en", Kind: KindExternal, Format: subtitle.FormatSRT},
			"Show S01E01.pt-BR.srt",
		},
		{
			"CA5 language beats kind",
			runCase{
				files:  map[string]string{"Show S01E01.en.srt": srtEN},
				prober: &fakeProber{tracks: []Track{embedded(2, "spa", "subrip")}, data: map[int][]byte{2: []byte(srtEN)}},
			},
			Candidate{Language: "en", Kind: KindExternal, Format: subtitle.FormatSRT},
			"Show S01E01.pt-BR.srt",
		},
		{
			"CA6 external before embedded",
			runCase{
				files:  map[string]string{"Show S01E01.en.srt": srtEN},
				prober: &fakeProber{tracks: []Track{embedded(2, "eng", "ass")}, data: map[int][]byte{2: []byte(assEN)}},
			},
			Candidate{Language: "en", Kind: KindExternal, Format: subtitle.FormatSRT},
			"Show S01E01.pt-BR.srt",
		},
		{
			"CA7 full before signs & songs",
			runCase{prober: &fakeProber{
				tracks: []Track{{Index: 2, Codec: "ass", Language: "eng", Title: "Signs & Songs", Forced: true}, embedded(3, "eng", "ass")},
				data:   map[int][]byte{2: []byte(assEN), 3: []byte(assEN)},
			}},
			Candidate{Language: "eng", Kind: KindEmbedded, Format: subtitle.FormatASS, Track: 3},
			"Show S01E01.pt-BR.ass",
		},
		{
			"CA8 regular before SDH",
			runCase{prober: &fakeProber{
				tracks: []Track{{Index: 2, Codec: "subrip", Language: "eng", HearingImpaired: true}, embedded(3, "eng", "subrip")},
				data:   map[int][]byte{2: []byte(srtEN), 3: []byte(srtEN)},
			}},
			Candidate{Language: "eng", Kind: KindEmbedded, Format: subtitle.FormatSRT, Track: 3},
			"Show S01E01.pt-BR.srt",
		},
		{
			"CA8 SDH when alone",
			runCase{prober: &fakeProber{
				tracks: []Track{{Index: 2, Codec: "subrip", Language: "eng", HearingImpaired: true}},
				data:   map[int][]byte{2: []byte(srtEN)},
			}},
			Candidate{Language: "eng", Kind: KindEmbedded, Format: subtitle.FormatSRT, Track: 2, SDH: true},
			"Show S01E01.pt-BR.srt",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, dir, _ := run(t, tt.c)
			if res.Status != StatusDone {
				t.Fatalf("result = %+v, want done", res)
			}
			want := tt.source
			if want.Kind == KindExternal {
				want.File = filepath.Join(dir, "Show S01E01."+want.Language+"."+string(want.Format))
			}
			if res.Source == nil || *res.Source != want {
				t.Errorf("source = %+v, want %+v", res.Source, want)
			}
			if res.Output != filepath.Join(dir, tt.output) {
				t.Errorf("output = %q, want %s", res.Output, tt.output)
			}
		})
	}
}

// CA12, CA13, CA17: ASS output keeps header, tags and timings.
func TestRunASSOutput(t *testing.T) {
	res, dir, tr := run(t, runCase{files: map[string]string{"Show S01E01.en.ass": assEN}})
	if res.Status != StatusDone {
		t.Fatalf("result = %+v", res)
	}
	for _, b := range tr.calls {
		for _, l := range b.Lines {
			if strings.Contains(l.Text, `{\`) {
				t.Errorf("translator received tags: %q", l.Text)
			}
		}
	}
	out, err := os.ReadFile(filepath.Join(dir, "Show S01E01.pt-BR.ass"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(assEN, `{\an8}{\i1}Hello{\i0} there\Nfriend`, `{\an8}{\i1}pt:Hello{\i0} there\Nfriend`, 1)
	if string(out) != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
	assertSameCues(t, assEN, string(out), subtitle.FormatASS)
}

// CA13, CA17 and the encoding edge case: a Latin-1 SRT becomes UTF-8.
func TestRunSRTOutput(t *testing.T) {
	latin1 := "1\n00:00:01,000 --> 00:00:02,000\nCora\xe7\xe3o\n\n2\n00:00:03,000 --> 00:00:04,500\n<i>Bye</i>\n"
	res, dir, _ := run(t, runCase{files: map[string]string{"Show S01E01.en.srt": latin1}})
	if res.Status != StatusDone {
		t.Fatalf("result = %+v", res)
	}
	out, err := os.ReadFile(filepath.Join(dir, "Show S01E01.pt-BR.srt"))
	if err != nil {
		t.Fatal(err)
	}
	if !utf8.Valid(out) || !strings.Contains(string(out), "pt:Coração") || !strings.Contains(string(out), "<i>pt:Bye</i>") {
		t.Errorf("output = %q", out)
	}
	assertSameCues(t, latin1, string(out), subtitle.FormatSRT)
	assertOnlyFiles(t, dir, video, "Show S01E01.en.srt", "Show S01E01.pt-BR.srt")
}

func TestRunFailures(t *testing.T) {
	extra := func(_ int, b Batch) ([]Line, error) { return append(echo(b), Line{ID: 99, Text: "x"}), nil }
	providerDown := func(int, Batch) ([]Line, error) { return nil, errors.New("HTTP 500") }
	tests := []struct {
		name   string
		c      runCase
		reason string
		calls  int
	}{
		{"CA15 invalid answers", runCase{files: map[string]string{"Show S01E01.en.srt": srtEN}, translate: extra}, ReasonTranslationFailed + ": batch 1 (cues 1-2): attempt 3: invalid translation: unexpected ids [99]", 3},
		{"CA16 provider errors", runCase{files: map[string]string{"Show S01E01.en.srt": srtEN}, translate: providerDown}, ReasonTranslationFailed + ": batch 1 (cues 1-2): attempt 3: HTTP 500", 3},
		{"parse error", runCase{files: map[string]string{"Show S01E01.en.srt": "garbage\n"}}, ReasonParseError + ": line 1: expected cue index or timing line", 0},
		{"probe error", runCase{prober: &fakeProber{tracksErr: errors.New("ffprobe not found")}}, ReasonProbeError + ": ffprobe not found", 0},
		{"extract error", runCase{prober: &fakeProber{tracks: []Track{embedded(2, "eng", "subrip")}, extractErr: errors.New("ffmpeg exited 1")}}, ReasonExtractError + ": ffmpeg exited 1", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, dir, tr := run(t, tt.c)
			if res.Status != StatusFailed || res.Reason != tt.reason {
				t.Fatalf("result = %+v\nwant failed/%s", res, tt.reason)
			}
			if n := tr.callCount(); n != tt.calls {
				t.Errorf("translator calls = %d, want %d", n, tt.calls)
			}
			assertOnlyFiles(t, dir, append(keys(tt.c.files), video)...)
		})
	}
}

func TestRunWriteError(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, video)
	for name, data := range map[string]string{video: "v", "Show S01E01.en.srt": srtEN} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	r := &Runner{Prober: &fakeProber{}, Translator: &fakeTranslator{}, Languages: []string{"en"}}
	res := r.Run(context.Background(), p, nil)
	if res.Status != StatusFailed || !strings.HasPrefix(res.Reason, ReasonWriteError+": ") {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunProgress(t *testing.T) {
	dir := t.TempDir()
	var b strings.Builder
	for i := range 120 {
		b.WriteString(srtTimingBlock(i))
	}
	for name, data := range map[string]string{video: "v", "Show S01E01.en.srt": b.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var got []int
	r := &Runner{Prober: &fakeProber{}, Translator: &fakeTranslator{}, Languages: []string{"en"}, Batch: BatchOptions{Size: 50}}
	res := r.Run(context.Background(), filepath.Join(dir, video), func(done, total int) {
		if total != 120 {
			t.Errorf("total = %d", total)
		}
		got = append(got, done)
	})
	if res.Status != StatusDone || len(got) != 4 || got[0] != 0 || got[1] != 50 {
		t.Errorf("result = %+v, progress = %v", res, got)
	}
}

func srtTimingBlock(i int) string {
	return fmt.Sprintf("%d\n00:00:%02d,000 --> 00:00:%02d,500\nline %d\n\n", i+1, i%60, i%60, i)
}

func assertSameCues(t *testing.T, src, out string, f subtitle.Format) {
	t.Helper()
	a, err := subtitle.Parse(f, []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	b, err := subtitle.Parse(f, []byte(out))
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Cues) != len(b.Cues) {
		t.Fatalf("cues %d != %d", len(a.Cues), len(b.Cues))
	}
	for i := range a.Cues {
		if a.Cues[i].Start != b.Cues[i].Start || a.Cues[i].End != b.Cues[i].End {
			t.Errorf("cue %d timing changed", i)
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// A huge source subtitle fails the job instead of exhausting memory.
func TestRunSourceTooLarge(t *testing.T) {
	old := maxSourceBytes
	maxSourceBytes = int64(len(srtEN)) - 1
	t.Cleanup(func() { maxSourceBytes = old })

	res, _, tr := run(t, runCase{files: map[string]string{"Show S01E01.en.srt": srtEN}})
	if res.Status != StatusFailed || !strings.HasPrefix(res.Reason, ReasonReadError+": ") || !strings.Contains(res.Reason, "larger than") {
		t.Errorf("result = %+v", res)
	}
	if tr.callCount() != 0 {
		t.Error("translator called")
	}
}
