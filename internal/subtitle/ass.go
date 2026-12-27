package subtitle

import (
	"regexp"
	"strings"
	"time"
)

var (
	assTimeRe    = regexp.MustCompile(`^(\d+):(\d{1,2}):(\d{1,2})\.(\d{1,3})$`)
	assDrawingRe = regexp.MustCompile(`\{[^}]*\\p[1-9]`)
	// Used when [Events] has no Format line (same column count for ASS and SSA).
	assDefaultFormat = []string{"layer", "start", "end", "style", "name", "marginl", "marginr", "marginv", "effect", "text"}
)

// parseASS keeps every line verbatim except the Text field of Dialogue lines.
// Comment lines and drawings ({\p1}) are not translated.
func parseASS(text string) (*Document, error) {
	doc := &Document{Format: FormatASS}
	lines := strings.Split(text, "\n")
	section := ""
	format := assDefaultFormat
	for i, line := range lines {
		lineNo := i + 1
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]"):
			section = strings.ToLower(trimmed)
		case trimmed == "" || strings.HasPrefix(trimmed, ";"):
		case section == "":
			return nil, &ParseError{Line: lineNo, Msg: "expected a section header such as [Script Info]"}
		case section == "[events]" && hasKey(trimmed, "Format"):
			format = assFields(trimmed)
			if format[len(format)-1] != "text" {
				return nil, &ParseError{Line: lineNo, Msg: "Text must be the last field of the [Events] Format line"}
			}
		case section == "[events]" && hasKey(trimmed, "Dialogue"):
			if err := addDialogue(doc, line, format, lineNo); err != nil {
				return nil, err
			}
			if i < len(lines)-1 {
				doc.parts = append(doc.parts, rawPart("\n"))
			}
			continue
		}
		doc.parts = append(doc.parts, rawPart(line))
		if i < len(lines)-1 {
			doc.parts = append(doc.parts, rawPart("\n"))
		}
	}
	return doc, nil
}

func addDialogue(doc *Document, line string, format []string, lineNo int) error {
	colon := strings.IndexByte(line, ':')
	values := strings.SplitN(line[colon+1:], ",", len(format))
	if len(values) != len(format) {
		return &ParseError{Line: lineNo, Msg: "Dialogue has fewer fields than the Format line"}
	}
	var start, end time.Duration
	for i, name := range format {
		var dst *time.Duration
		switch name {
		case "start":
			dst = &start
		case "end":
			dst = &end
		default:
			continue
		}
		m := assTimeRe.FindStringSubmatch(strings.TrimSpace(values[i]))
		if m == nil {
			return &ParseError{Line: lineNo, Msg: "invalid " + name + " time"}
		}
		d, err := srtDuration(m[1:5])
		if err != nil {
			return &ParseError{Line: lineNo, Msg: "invalid " + name + " time"}
		}
		*dst = d
	}

	raw := values[len(values)-1]
	prefix := line[:len(line)-len(raw)]
	if assDrawingRe.MatchString(raw) {
		doc.parts = append(doc.parts, rawPart(line))
		return nil
	}
	doc.parts = append(doc.parts, rawPart(prefix))
	doc.addCue(start, end, raw)
	return nil
}

// hasKey reports whether line is "key: ..." (case-insensitive).
func hasKey(line, key string) bool {
	k, _, ok := strings.Cut(line, ":")
	return ok && strings.EqualFold(strings.TrimSpace(k), key)
}

func assFields(line string) []string {
	_, list, _ := strings.Cut(line, ":")
	fields := strings.Split(list, ",")
	for i, f := range fields {
		fields[i] = strings.ToLower(strings.TrimSpace(f))
	}
	return fields
}
