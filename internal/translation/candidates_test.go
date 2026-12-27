package translation

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

func ext(lang string, opts ...func(*Candidate)) Candidate {
	c := Candidate{Language: lang, Kind: KindExternal, Format: subtitle.FormatSRT, File: "/m/video." + lang + ".srt"}
	for _, o := range opts {
		o(&c)
	}
	return c
}

func emb(lang, codec string, opts ...func(*Track)) Candidate {
	tr := Track{Index: 2, Codec: codec, Language: lang}
	for _, o := range opts {
		o(&tr)
	}
	return trackCandidate(tr)
}

func forced(t *Track)                   { t.Forced = true }
func sdh(t *Track)                      { t.HearingImpaired = true }
func title(s string) func(*Track)       { return func(t *Track) { t.Title = s } }
func index(i int) func(*Track)          { return func(t *Track) { t.Index = i } }
func empty(c *Candidate)                { c.Empty = true }
func extFlag(f string) func(*Candidate) { return func(c *Candidate) { applyFlag(c, f) } }

func TestHasPortuguese(t *testing.T) {
	tests := []struct {
		name  string
		cands []Candidate
		want  bool
	}{
		{"external pt-BR", []Candidate{ext("pt-BR")}, true},
		{"CA3 external pt-PT only", []Candidate{ext("pt-PT")}, false},
		{"CA2 embedded por forced", []Candidate{emb("por", "subrip", forced)}, false},
		{"CA4 embedded pob", []Candidate{emb("pob", "ass")}, true},
		{"CA4 embedded pt", []Candidate{emb("pt", "subrip")}, true},
		{"embedded por mov_text", []Candidate{emb("por", "mov_text")}, true},
		{"embedded por signs & songs", []Candidate{emb("por", "ass", title("Signs & Songs"))}, false},
		{"embedded por image", []Candidate{emb("por", "hdmv_pgs_subtitle")}, false},
		{"CA18 empty external pt-BR", []Candidate{ext("pt-BR", empty)}, false},
		{"external pt-BR forced", []Candidate{ext("pt-BR", extFlag("forced"))}, false},
		{"und", []Candidate{emb("und", "subrip"), emb("", "subrip")}, false},
		{"none", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HasPortuguese(tt.cands); got != tt.want {
				t.Errorf("HasPortuguese() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSelectSource(t *testing.T) {
	full := emb("eng", "subrip", index(3))
	tests := []struct {
		name  string
		langs []string
		cands []Candidate
		want  int // index into cands, -1 for none
	}{
		{"CA5 language beats kind", []string{"en", "es"}, []Candidate{emb("spa", "subrip"), ext("en")}, 1},
		{"language order", []string{"es", "en"}, []Candidate{ext("en"), emb("spa", "ass")}, 1},
		{"CA6 external before embedded", []string{"en"}, []Candidate{emb("eng", "ass"), ext("en")}, 1},
		{"CA7 full before signs & songs", []string{"en"}, []Candidate{emb("eng", "ass", title("Signs & Songs")), full}, 1},
		{"CA7 full before forced", []string{"en"}, []Candidate{emb("eng", "ass", forced), full}, 1},
		{"CA8 regular before SDH", []string{"en"}, []Candidate{emb("eng", "subrip", sdh), full}, 1},
		{"CA8 SDH by title", []string{"en"}, []Candidate{emb("eng", "subrip", title("English [SDH]")), full}, 1},
		{"CA8 SDH when alone", []string{"en"}, []Candidate{emb("eng", "subrip", sdh)}, 0},
		{"SDH external loses to full embedded", []string{"en"}, []Candidate{ext("en", extFlag("sdh")), full}, 1},
		{"forced when alone", []string{"en"}, []Candidate{emb("eng", "ass", forced)}, 0},
		{"CA9 image only", []string{"en"}, []Candidate{emb("eng", "hdmv_pgs_subtitle")}, -1},
		{"mov_text not eligible", []string{"en"}, []Candidate{emb("eng", "mov_text")}, -1},
		{"und not eligible", []string{"en"}, []Candidate{emb("und", "subrip")}, -1},
		{"empty external not eligible", []string{"en"}, []Candidate{ext("en", empty)}, -1},
		{"CA10 nothing", []string{"en"}, nil, -1},
		{"language not wanted", []string{"en"}, []Candidate{emb("fre", "subrip")}, -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := SelectSource(tt.cands, tt.langs)
			if tt.want < 0 {
				if ok {
					t.Fatalf("SelectSource() = %+v, want none", got)
				}
				return
			}
			if !ok || got != tt.cands[tt.want] {
				t.Errorf("SelectSource() = %+v, %v; want %+v", got, ok, tt.cands[tt.want])
			}
		})
	}
}

func TestDiscoverExternal(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"Show S01E01.mkv":            "video",
		"Show S01E01.en.srt":         "1",
		"Show S01E01.en.forced.srt":  "1",
		"Show S01E01.eng.sdh.ass":    "1",
		"Show S01E01.pt-BR.ASS":      "",
		"Show S01E01.srt":            "1",
		"Show S01E01.en.vtt":         "1",
		"Show S01E02.en.srt":         "1",
		"Show S01E01.legarr-123.tmp": "1",
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "Show S01E01.es.srt"), 0o750); err != nil {
		t.Fatal(err)
	}

	got, err := DiscoverExternal(filepath.Join(dir, "Show S01E01.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	p := func(n string) string { return filepath.Join(dir, n) }
	want := []Candidate{
		{Language: "en", Kind: KindExternal, Format: subtitle.FormatSRT, File: p("Show S01E01.en.srt")},
		{Language: "en", Kind: KindExternal, Format: subtitle.FormatSRT, File: p("Show S01E01.en.forced.srt"), Forced: true},
		{Language: "eng", Kind: KindExternal, Format: subtitle.FormatASS, File: p("Show S01E01.eng.sdh.ass"), SDH: true},
		{Language: "pt-BR", Kind: KindExternal, Format: subtitle.FormatASS, File: p("Show S01E01.pt-BR.ASS"), Empty: true},
		{Language: "", Kind: KindExternal, Format: subtitle.FormatSRT, File: p("Show S01E01.srt")},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d candidates: %+v", len(got), got)
	}
	byFile := map[string]Candidate{}
	for _, c := range got {
		byFile[c.File] = c
	}
	for _, w := range want {
		if byFile[w.File] != w {
			t.Errorf("candidate %s = %+v, want %+v", filepath.Base(w.File), byFile[w.File], w)
		}
	}
}
