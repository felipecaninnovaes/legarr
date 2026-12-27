package arr

import (
	"path/filepath"
	"strings"
)

// PathMapping rewrites a directory as the *arr sees it (From) into the same
// directory as legarr sees it (To).
type PathMapping struct {
	From, To string
}

// MapPath applies the mapping whose From is the longest directory prefix of
// p (R6): /data/tv matches /data/tv/x.mkv but not /data/tv2/x.mkv. Without a
// match p is returned as is. The rest of p is kept verbatim, so ".." still
// reaches the path validation instead of being cleaned away.
func MapPath(mappings []PathMapping, p string) string {
	best := -1
	var prefix string
	for i, m := range mappings {
		dir := dirPrefix(m.From)
		if strings.HasPrefix(p, dir) && len(dir) > len(prefix) {
			best, prefix = i, dir
		}
	}
	if best < 0 {
		return p
	}
	return dirPrefix(mappings[best].To) + p[len(prefix):]
}

// dirPrefix returns dir cleaned and with one trailing slash.
func dirPrefix(dir string) string {
	return strings.TrimSuffix(filepath.Clean(dir), "/") + "/"
}
