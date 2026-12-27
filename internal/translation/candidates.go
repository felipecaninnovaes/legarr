package translation

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/felipecaninnovaes/legarr/internal/subtitle"
)

// Kind tells where a subtitle comes from.
type Kind string

// Subtitle kinds.
const (
	KindExternal Kind = "external"
	KindEmbedded Kind = "embedded"
)

// Candidate is a subtitle that could already be Portuguese or serve as the
// translation source.
type Candidate struct {
	Language   string
	Kind       Kind
	Format     subtitle.Format // empty when not SRT or ASS
	Image      bool            // bitmap subtitle (PGS, VobSub, DVB)
	Forced     bool
	SignsSongs bool
	SDH        bool
	Empty      bool   // external file with no bytes
	File       string // external only
	Track      int    // embedded only: stream index
}

var (
	textCodecs = map[string]subtitle.Format{
		"subrip": subtitle.FormatSRT, "srt": subtitle.FormatSRT,
		"ass": subtitle.FormatASS, "ssa": subtitle.FormatASS,
	}
	imageCodecs = map[string]bool{
		"hdmv_pgs_subtitle": true, "dvd_subtitle": true, "dvb_subtitle": true, "xsub": true,
	}
	externalFormats = map[string]subtitle.Format{
		".srt": subtitle.FormatSRT, ".ass": subtitle.FormatASS, ".ssa": subtitle.FormatASS,
	}
)

func trackCandidate(t Track) Candidate {
	codec := strings.ToLower(t.Codec)
	c := Candidate{
		Language: t.Language,
		Kind:     KindEmbedded,
		Format:   textCodecs[codec],
		Image:    imageCodecs[codec],
		Forced:   t.Forced,
		SDH:      t.HearingImpaired,
		Track:    t.Index,
	}
	title := strings.ToLower(t.Title)
	if strings.Contains(title, "sign") || strings.Contains(title, "song") {
		c.SignsSongs = true
	}
	if strings.Contains(title, "forced") {
		c.Forced = true
	}
	for _, w := range strings.FieldsFunc(title, func(r rune) bool { return r < 'a' || r > 'z' }) {
		if w == "sdh" || w == "cc" || w == "hi" {
			c.SDH = true
		}
	}
	return c
}

// applyFlag sets c's flag for an external file name tag; it reports false if
// tag is not a flag (and so may be the language).
func applyFlag(c *Candidate, tag string) bool {
	switch strings.ToLower(tag) {
	case "forced":
		c.Forced = true
	case "sdh", "cc", "hi":
		c.SDH = true
	case "default", "full":
	default:
		return false
	}
	return true
}

// DiscoverExternal lists subtitle files next to video named
// "<video name>.<tags>.<srt|ass|ssa>", e.g. "Show S01E01.en.forced.srt".
func DiscoverExternal(video string) ([]Candidate, error) {
	dir := filepath.Dir(video)
	base := strings.TrimSuffix(filepath.Base(video), filepath.Ext(video))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list subtitles: %w", err)
	}
	var cands []Candidate
	for _, e := range entries {
		name := e.Name()
		ext := filepath.Ext(name)
		format, ok := externalFormats[strings.ToLower(ext)]
		if !ok || !e.Type().IsRegular() || !strings.HasPrefix(name, base+".") && name != base+ext {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // removed while listing
		}
		c := Candidate{Kind: KindExternal, Format: format, File: filepath.Join(dir, name), Empty: info.Size() == 0}
		middle := strings.TrimSuffix(strings.TrimPrefix(name, base), ext)
		for _, tag := range strings.Split(strings.Trim(middle, "."), ".") {
			if tag != "" && !applyFlag(&c, tag) && c.Language == "" {
				c.Language = tag
			}
		}
		cands = append(cands, c)
	}
	return cands, nil
}

// HasPortuguese reports whether any usable, full text subtitle is in
// Brazilian or unspecified Portuguese (R1). Forced and signs & songs tracks
// only cover part of the dialogue, so they do not count.
func HasPortuguese(cands []Candidate) bool {
	return slices.ContainsFunc(cands, func(c Candidate) bool {
		return isPortuguese(c.Language) && !c.Forced && !c.SignsSongs && !c.Image && !c.Empty
	})
}

// SelectSource picks the translation source (R3): the first language in
// langs that has an eligible SRT/ASS subtitle wins. Within a language, full
// subtitles beat forced/signs, regular beats SDH, and external beats embedded.
func SelectSource(cands []Candidate, langs []string) (Candidate, bool) {
	rank := func(c Candidate) (partial, sdh, embedded int) {
		if c.Forced || c.SignsSongs {
			partial = 1
		}
		if c.SDH {
			sdh = 1
		}
		if c.Kind == KindEmbedded {
			embedded = 1
		}
		return
	}
	for _, lang := range langs {
		var eligible []Candidate
		for _, c := range cands {
			if c.Format != "" && !c.Empty && sameLanguage(c.Language, lang) {
				eligible = append(eligible, c)
			}
		}
		if len(eligible) == 0 {
			continue
		}
		slices.SortStableFunc(eligible, func(a, b Candidate) int {
			ap, as, ae := rank(a)
			bp, bs, be := rank(b)
			return cmp.Or(cmp.Compare(ap, bp), cmp.Compare(as, bs), cmp.Compare(ae, be))
		})
		return eligible[0], true
	}
	return Candidate{}, false
}
