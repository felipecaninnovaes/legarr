package subtitle

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const sampleSRT = `1
00:00:01,000 --> 00:00:02,500
Hello there.

2
00:00:03,000 --> 00:00:04,000
<i>Two</i>
lines

3
00:00:05,000 --> 00:00:06,000 X1:10 X2:20 Y1:30 Y2:40
I <i>really</i> mean it.
`

func TestSRTParse(t *testing.T) {
	doc, err := Parse(FormatSRT, []byte(sampleSRT))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Cues) != 3 {
		t.Fatalf("cues = %d, want 3", len(doc.Cues))
	}
	want := []struct {
		start, end time.Duration
		text       string
	}{
		{time.Second, 2500 * time.Millisecond, "Hello there."},
		{3 * time.Second, 4 * time.Second, "Two<1>\nlines"},
		{5 * time.Second, 6 * time.Second, "I <1>really<2> mean it."},
	}
	for i, w := range want {
		c := doc.Cues[i]
		if c.Start != w.start || c.End != w.end || c.Text != w.text {
			t.Errorf("cue %d = {%v %v %q}, want {%v %v %q}", i, c.Start, c.End, c.Text, w.start, w.end, w.text)
		}
	}
}

func TestSRTRender(t *testing.T) {
	doc, err := Parse(FormatSRT, []byte(sampleSRT))
	if err != nil {
		t.Fatal(err)
	}
	out, err := doc.Render([]string{"Olá.", "Duas<1>\nlinhas", "Eu <1>realmente<2> falo sério."})
	if err != nil {
		t.Fatal(err)
	}
	want := `1
00:00:01,000 --> 00:00:02,500
Olá.

2
00:00:03,000 --> 00:00:04,000
<i>Duas</i>
linhas

3
00:00:05,000 --> 00:00:06,000 X1:10 X2:20 Y1:30 Y2:40
Eu <i>realmente</i> falo sério.
`
	if string(out) != want {
		t.Errorf("Render() =\n%s\nwant\n%s", out, want)
	}
}

// CA13: rendering keeps the cue count and every start/end time.
func TestSRTRoundTripKeepsTimes(t *testing.T) {
	var b strings.Builder
	for i := range 120 {
		start := time.Duration(i) * 2 * time.Second
		fmt.Fprintf(&b, "%d\r\n%s --> %s\r\nline %d\r\n\r\n", i+1, srtTime(start), srtTime(start+1500*time.Millisecond), i)
	}
	doc, err := Parse(FormatSRT, []byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(doc.Cues))
	for i := range texts {
		texts[i] = fmt.Sprintf("linha %d", i)
	}
	out, err := doc.Render(texts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "\r\n") {
		t.Error("CRLF line endings not preserved")
	}
	again, err := Parse(FormatSRT, out)
	if err != nil {
		t.Fatal(err)
	}
	assertSameTimes(t, doc, again)
	if got := again.Cues[7].Text; got != "linha 7" {
		t.Errorf("cue 7 = %q", got)
	}
}

func TestSRTLenient(t *testing.T) {
	// No index line, '.' as millisecond separator, blank line inside a cue,
	// trailing whitespace and no final newline.
	in := "00:00:01.000 --> 00:00:02.000\nfirst\n\ncontinued  \n\n2\n00:00:03,000 --> 00:00:04,000\nsecond"
	doc, err := Parse(FormatSRT, []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Cues) != 2 {
		t.Fatalf("cues = %d, want 2", len(doc.Cues))
	}
	if doc.Cues[0].Text != "first\ncontinued" || doc.Cues[1].Text != "second" {
		t.Errorf("texts = %q, %q", doc.Cues[0].Text, doc.Cues[1].Text)
	}
}

func TestSRTUntranslatableCuesKept(t *testing.T) {
	in := "1\n00:00:01,000 --> 00:00:02,000\n<i></i>\n\n2\n00:00:03,000 --> 00:00:04,000\nhi\n"
	doc, err := Parse(FormatSRT, []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Cues) != 1 || doc.Cues[0].Text != "hi" {
		t.Fatalf("cues = %+v", doc.Cues)
	}
	out, err := doc.Render([]string{"oi"})
	if err != nil {
		t.Fatal(err)
	}
	want := "1\n00:00:01,000 --> 00:00:02,000\n<i></i>\n\n2\n00:00:03,000 --> 00:00:04,000\noi\n"
	if string(out) != want {
		t.Errorf("Render() = %q, want %q", out, want)
	}
}

func TestSRTEmpty(t *testing.T) {
	for _, in := range []string{"", "\n\n", "\xEF\xBB\xBF"} {
		doc, err := Parse(FormatSRT, []byte(in))
		if err != nil {
			t.Fatalf("Parse(%q): %v", in, err)
		}
		if len(doc.Cues) != 0 {
			t.Errorf("Parse(%q) cues = %d", in, len(doc.Cues))
		}
	}
}

func TestSRTParseError(t *testing.T) {
	tests := []struct {
		name, in string
		line     int
	}{
		{"text before any cue", "hello\nworld\n", 1},
		{"index without timing", "1\n00:00:01,000 --> 00:00:02,000\nok\n\n2\nnot a timing\n", 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(FormatSRT, []byte(tt.in))
			var pe *ParseError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want *ParseError", err)
			}
			if pe.Line != tt.line {
				t.Errorf("line = %d, want %d", pe.Line, tt.line)
			}
		})
	}
}

func TestRenderWrongCount(t *testing.T) {
	doc, err := Parse(FormatSRT, []byte(sampleSRT))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Render([]string{"one"}); err == nil {
		t.Error("Render with wrong count: want error")
	}
}

func srtTime(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func assertSameTimes(t *testing.T, a, b *Document) {
	t.Helper()
	if len(a.Cues) != len(b.Cues) {
		t.Fatalf("cue count %d != %d", len(a.Cues), len(b.Cues))
	}
	for i := range a.Cues {
		if a.Cues[i].Start != b.Cues[i].Start || a.Cues[i].End != b.Cues[i].End {
			t.Errorf("cue %d times %v-%v != %v-%v", i, a.Cues[i].Start, a.Cues[i].End, b.Cues[i].Start, b.Cues[i].End)
		}
	}
}
