// Package subtitle parses SRT and ASS/SSA subtitles into translatable cues and
// renders them back with new texts, keeping timings, styles and override tags.
//
// Only the dialogue text is exposed: tags at the start and end of a cue are
// kept aside, and tags in the middle become numbered markers (<1>, <2>, ...)
// that the translation must keep. Everything else is rendered back unchanged.
package subtitle

import (
	"fmt"
	"strings"
	"time"
)

// Format is a text subtitle format.
type Format string

// Supported formats.
const (
	FormatSRT Format = "srt"
	FormatASS Format = "ass"
)

// Cue is a translatable dialogue line.
type Cue struct {
	Start, End time.Duration
	// Text is the dialogue without leading/trailing tags, with inner tags
	// replaced by <N> markers and line breaks as "\n".
	Text string
	tpl  template
}

// Document is a parsed subtitle file.
type Document struct {
	Format Format
	// Cues are the translatable lines, in file order. Lines without text
	// (empty, tag-only, ASS comments and drawings) are kept but not listed.
	Cues  []Cue
	parts []part
	crlf  bool
}

// part is a verbatim chunk of the output, or the text of Cues[cue].
type part struct {
	raw string
	cue int
}

func rawPart(s string) part { return part{raw: s, cue: -1} }

// ParseError reports malformed input with its 1-based line number.
type ParseError struct {
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// Parse decodes data (see Decode) and parses it in the given format.
func Parse(format Format, data []byte) (*Document, error) {
	text := strings.TrimPrefix(Decode(data), "\uFEFF")
	crlf := strings.Contains(text, "\r\n")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var (
		doc *Document
		err error
	)
	switch format {
	case FormatSRT:
		doc, err = parseSRT(text)
	case FormatASS:
		doc, err = parseASS(text)
	default:
		return nil, fmt.Errorf("unsupported subtitle format %q", format)
	}
	if err != nil {
		return nil, err
	}
	doc.Format = format
	doc.crlf = crlf
	return doc, nil
}

// Render returns the document as UTF-8 (without BOM), with texts[i] as the
// translation of Cues[i]. Line endings follow the original file.
func (d *Document) Render(texts []string) ([]byte, error) {
	if len(texts) != len(d.Cues) {
		return nil, fmt.Errorf("render: got %d texts for %d cues", len(texts), len(d.Cues))
	}
	var b strings.Builder
	for _, p := range d.parts {
		if p.cue < 0 {
			b.WriteString(p.raw)
			continue
		}
		b.WriteString(d.Cues[p.cue].tpl.render(texts[p.cue]))
	}
	out := b.String()
	if d.crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return []byte(out), nil
}

// addCue appends raw as a cue part if it has text, or verbatim otherwise.
func (d *Document) addCue(start, end time.Duration, raw string) {
	plain, tpl := segment(d.Format, raw)
	if !hasText(plain) {
		d.parts = append(d.parts, rawPart(raw))
		return
	}
	d.parts = append(d.parts, part{cue: len(d.Cues)})
	d.Cues = append(d.Cues, Cue{Start: start, End: end, Text: plain, tpl: tpl})
}
