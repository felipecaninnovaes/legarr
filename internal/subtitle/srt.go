package subtitle

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	srtTimingRe = regexp.MustCompile(`^\s*(\d+):(\d{1,2}):(\d{1,2})[,.](\d{1,3})\s*-->\s*(\d+):(\d{1,2}):(\d{1,2})[,.](\d{1,3})`)
	srtIndexRe  = regexp.MustCompile(`^\d+$`)
)

type srtBlock struct {
	timing     string
	start, end time.Duration
	lines      []string
}

// parseSRT is lenient with real-world files: the index line is optional,
// '.' is accepted as millisecond separator and text after a stray blank line
// continues the previous cue. Cues are renumbered on render.
func parseSRT(text string) (*Document, error) {
	const (
		idle = iota
		afterIndex
		inText
	)
	var blocks []*srtBlock
	state := idle
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t")
		lineNo := i + 1
		timing := srtTimingRe.MatchString(line)
		switch {
		case timing && state == inText:
			// Missing blank line between cues: the index ended up as text.
			cur := blocks[len(blocks)-1]
			if n := len(cur.lines); n > 0 && srtIndexRe.MatchString(cur.lines[n-1]) {
				cur.lines = cur.lines[:n-1]
			}
			fallthrough
		case timing:
			b, err := newSRTBlock(line, lineNo)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, b)
			state = inText
		case state == afterIndex:
			return nil, &ParseError{Line: lineNo, Msg: "expected timing line after cue index"}
		case line == "":
			state = idle
		case state == idle && srtIndexRe.MatchString(line):
			state = afterIndex
		case len(blocks) == 0:
			return nil, &ParseError{Line: lineNo, Msg: "expected cue index or timing line"}
		default:
			cur := blocks[len(blocks)-1]
			cur.lines = append(cur.lines, line)
			state = inText
		}
	}

	doc := &Document{Format: FormatSRT}
	for i, b := range blocks {
		doc.parts = append(doc.parts, rawPart(fmt.Sprintf("%d\n%s\n", i+1, b.timing)))
		raw := strings.Join(b.lines, "\n")
		doc.addCue(b.start, b.end, raw)
		trailer := "\n"
		if raw == "" {
			trailer = ""
		}
		if i < len(blocks)-1 {
			trailer += "\n"
		}
		doc.parts = append(doc.parts, rawPart(trailer))
	}
	return doc, nil
}

func newSRTBlock(line string, lineNo int) (*srtBlock, error) {
	m := srtTimingRe.FindStringSubmatch(line)
	start, err1 := srtDuration(m[1:5])
	end, err2 := srtDuration(m[5:9])
	if err1 != nil || err2 != nil {
		return nil, &ParseError{Line: lineNo, Msg: "invalid timing"}
	}
	return &srtBlock{timing: strings.TrimSpace(line), start: start, end: end}, nil
}

// srtDuration converts [h, m, s, ms] captures; short ms are right-padded.
func srtDuration(f []string) (time.Duration, error) {
	ms := f[3] + strings.Repeat("0", 3-len(f[3]))
	var total time.Duration
	units := []time.Duration{time.Hour, time.Minute, time.Second, time.Millisecond}
	for i, s := range []string{f[0], f[1], f[2], ms} {
		n, err := strconv.Atoi(s)
		if err != nil {
			return 0, err
		}
		total += time.Duration(n) * units[i]
	}
	return total, nil
}
