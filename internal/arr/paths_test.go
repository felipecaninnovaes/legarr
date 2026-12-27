package arr

import "testing"

func TestMapPath(t *testing.T) {
	mappings := []PathMapping{{From: "/data", To: "/mnt"}, {From: "/data/tv", To: "/tv"}}
	tests := []struct {
		name     string
		mappings []PathMapping
		in, want string
	}{
		// CA11: the longest prefix wins, on directory boundaries only.
		{"longest prefix", mappings, "/data/tv/Show/S01E01.mkv", "/tv/Show/S01E01.mkv"},
		{"not a directory boundary", mappings, "/data/tv2/x.mkv", "/mnt/tv2/x.mkv"},
		// CA12
		{"no match", mappings, "/media/x.mkv", "/media/x.mkv"},
		{"no mappings", nil, "/data/tv/x.mkv", "/data/tv/x.mkv"},
		{"to with trailing slash", []PathMapping{{From: "/data/tv/", To: "/tv/"}}, "/data/tv/x.mkv", "/tv/x.mkv"},
		{"from is the whole path", []PathMapping{{From: "/data/tv/x.mkv", To: "/tv"}}, "/data/tv/x.mkv", "/data/tv/x.mkv"},
		{"root from", []PathMapping{{From: "/", To: "/media"}}, "/tv/x.mkv", "/media/tv/x.mkv"},
		{"dot-dot is kept for validation", mappings, "/data/tv/../movies/x.mkv", "/tv/../movies/x.mkv"},
		{"windows path", mappings, `C:\tv\x.mkv`, `C:\tv\x.mkv`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MapPath(tt.mappings, tt.in); got != tt.want {
				t.Errorf("MapPath(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
