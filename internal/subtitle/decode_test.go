package subtitle

import (
	"testing"
)

func TestDecode(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"utf8", []byte("Olá, ação"), "Olá, ação"},
		{"utf8 bom", append([]byte{0xEF, 0xBB, 0xBF}, "Olá"...), "Olá"},
		{"utf16le bom", []byte{0xFF, 0xFE, 'O', 0, 'l', 0, 0xE1, 0}, "Olá"},
		{"utf16be bom", []byte{0xFE, 0xFF, 0, 'O', 0, 'l', 0, 0xE1}, "Olá"},
		{"latin1", []byte{'a', 0xE7, 0xE3, 'o'}, "ação"},
		{"windows-1252 quotes", []byte{0x93, 'h', 'i', 0x94, ' ', 0x85}, "“hi” …"},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Decode(tt.in); got != tt.want {
				t.Errorf("Decode() = %q, want %q", got, tt.want)
			}
		})
	}
}
