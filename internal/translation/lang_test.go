package translation

import "testing"

func TestIsPortuguese(t *testing.T) {
	tests := []struct {
		tag  string
		want bool
	}{
		{"pt", true}, {"por", true}, {"POB", true}, {"pt-BR", true}, {"pt_br", true}, {"PT-br", true},
		{"pt-PT", false}, {"pt_PT", false}, {"en", false}, {"und", false}, {"", false}, {"spa", false},
	}
	for _, tt := range tests {
		if got := isPortuguese(tt.tag); got != tt.want {
			t.Errorf("isPortuguese(%q) = %v, want %v", tt.tag, got, tt.want)
		}
	}
}

func TestSameLanguage(t *testing.T) {
	tests := []struct {
		tag, want string
		ok        bool
	}{
		{"eng", "en", true}, {"en-US", "en", true}, {"EN", "en", true},
		{"spa", "es", true}, {"es-419", "es", true}, {"jpn", "ja", true},
		{"fre", "fr", true}, {"fra", "fr", true}, {"ger", "de", true},
		{"eng", "es", false}, {"und", "en", false}, {"", "en", false}, {"und", "und", false},
	}
	for _, tt := range tests {
		if got := sameLanguage(tt.tag, tt.want); got != tt.ok {
			t.Errorf("sameLanguage(%q, %q) = %v, want %v", tt.tag, tt.want, got, tt.ok)
		}
	}
}
