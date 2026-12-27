package subtitle

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	// SRT formatting tags, plus ASS-style override blocks some SRT files carry.
	srtTagRe = regexp.MustCompile(`(?i)</?(?:i|b|u|s|font)(?:\s[^>]*)?>|\{\\[^}]*\}`)
	// ASS override blocks (and brace comments).
	assTagRe      = regexp.MustCompile(`\{[^}]*\}`)
	markerRe      = regexp.MustCompile(`<(\d+)>`)
	blankLinesRe  = regexp.MustCompile(`\n\s*\n`)
	assLineBreaks = strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ")
	assEscapes    = strings.NewReplacer("\n", `\N`, " ", `\h`)
)

// template remembers the tags of a cue so a translation can be wrapped back.
type template struct {
	format         Format
	prefix, suffix string
	inner          []string
}

// segment splits raw cue text into the plain text sent for translation and
// the template that restores its tags.
func segment(f Format, raw string) (string, template) {
	re := srtTagRe
	if f == FormatASS {
		re = assTagRe
	}
	type token struct {
		s   string
		tag bool
	}
	var tokens []token
	last := 0
	for _, loc := range re.FindAllStringIndex(raw, -1) {
		if loc[0] > last {
			tokens = append(tokens, token{s: raw[last:loc[0]]})
		}
		tokens = append(tokens, token{s: raw[loc[0]:loc[1]], tag: true})
		last = loc[1]
	}
	if last < len(raw) {
		tokens = append(tokens, token{s: raw[last:]})
	}

	tpl := template{format: f}
	for len(tokens) > 0 && tokens[0].tag {
		tpl.prefix += tokens[0].s
		tokens = tokens[1:]
	}
	var suffix []string
	for len(tokens) > 0 && tokens[len(tokens)-1].tag {
		suffix = append([]string{tokens[len(tokens)-1].s}, suffix...)
		tokens = tokens[:len(tokens)-1]
	}
	tpl.suffix = strings.Join(suffix, "")

	var plain strings.Builder
	for _, t := range tokens {
		if t.tag {
			tpl.inner = append(tpl.inner, t.s)
			fmt.Fprintf(&plain, "<%d>", len(tpl.inner))
			continue
		}
		if f == FormatASS {
			plain.WriteString(assLineBreaks.Replace(t.s))
		} else {
			plain.WriteString(t.s)
		}
	}
	return plain.String(), tpl
}

// render wraps a translation with the cue's tags. Markers that do not match
// an inner tag, or repeat one, are dropped; inner tags whose marker is missing
// are appended at the end so no style is lost.
func (t template) render(translated string) string {
	text := strings.TrimSpace(strings.ReplaceAll(translated, "\r", ""))
	text = blankLinesRe.ReplaceAllString(text, "\n")

	var b strings.Builder
	b.WriteString(t.prefix)
	used := make([]bool, len(t.inner))
	last := 0
	for _, m := range markerRe.FindAllStringSubmatchIndex(text, -1) {
		b.WriteString(t.escape(text[last:m[0]]))
		last = m[1]
		n, err := strconv.Atoi(text[m[2]:m[3]])
		if err != nil || n < 1 || n > len(t.inner) || used[n-1] {
			continue
		}
		used[n-1] = true
		b.WriteString(t.inner[n-1])
	}
	b.WriteString(t.escape(text[last:]))
	for i, tag := range t.inner {
		if !used[i] {
			b.WriteString(tag)
		}
	}
	b.WriteString(t.suffix)
	return b.String()
}

func (t template) escape(s string) string {
	if t.format == FormatASS {
		return assEscapes.Replace(s)
	}
	return s
}

// hasText reports whether plain has anything besides markers and spaces.
func hasText(plain string) bool {
	return strings.TrimSpace(markerRe.ReplaceAllString(plain, "")) != ""
}
