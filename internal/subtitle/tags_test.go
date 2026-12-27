package subtitle

import "testing"

func TestSegmentRender(t *testing.T) {
	tests := []struct {
		name       string
		format     Format
		raw        string
		plain      string
		translated string
		want       string
	}{
		{"srt no tags", FormatSRT, "Hello", "Hello", "Olá", "Olá"},
		{"srt wrapping tags", FormatSRT, "<i>Hello</i>", "Hello", "Olá", "<i>Olá</i>"},
		{"srt inner tags", FormatSRT, "I <b>do</b> it", "I <1>do<2> it", "Eu <1>faço<2> isso", "Eu <b>faço</b> isso"},
		{"srt font tag", FormatSRT, `<font color="#fff">Hi</font>`, "Hi", "Oi", `<font color="#fff">Oi</font>`},
		{"srt ass-style position", FormatSRT, `{\an8}Top`, "Top", "Topo", `{\an8}Topo`},
		{"srt literal angle bracket", FormatSRT, "a < b", "a < b", "a < b", "a < b"},
		{"missing marker appended", FormatSRT, "I <b>do</b> it", "I <1>do<2> it", "Eu faço isso", "Eu faço isso<b></b>"},
		{"unknown marker dropped", FormatSRT, "I <b>do</b> it", "I <1>do<2> it", "Eu <1>faço<2><3> isso<1>", "Eu <b>faço</b> isso"},
		{"srt blank lines collapsed", FormatSRT, "a\nb", "a\nb", "\nx\n\n\ny\n", "x\ny"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plain, tpl := segment(tt.format, tt.raw)
			if plain != tt.plain {
				t.Errorf("plain = %q, want %q", plain, tt.plain)
			}
			if got := tpl.render(tt.translated); got != tt.want {
				t.Errorf("render = %q, want %q", got, tt.want)
			}
		})
	}
}
