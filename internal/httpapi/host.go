package httpapi

import (
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
)

// localSuffixes are reserved for, or in practice only used in, local
// networks: nobody can register a public name under them.
var localSuffixes = []string{".localhost", ".local", ".lan", ".home", ".internal", ".localdomain", ".home.arpa"}

// requireKnownHost rejects requests whose Host is a public name that is not
// in allowed. A site can point its own name at legarr's address (DNS
// rebinding); the browser then takes the site and legarr for the same
// origin, and only Host tells them apart.
func requireKnownHost(allowed []string, next http.Handler) http.Handler {
	names := make([]string, len(allowed))
	for i, a := range allowed {
		names[i] = hostname(a)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostname(r.Host)
		if !isLocal(host) && !slices.Contains(names, host) {
			writeError(w, http.StatusForbidden, "unknown Host: add the name you use to reach legarr to LEGARR_ALLOWED_HOSTS")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLocal reports whether host cannot be a name in public DNS: an IP
// address, a name without dots (such as a container's) or a local suffix.
func isLocal(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil || !strings.Contains(host, ".") {
		return true
	}
	return slices.ContainsFunc(localSuffixes, func(s string) bool { return strings.HasSuffix(host, s) })
}

// hostname is a Host header in lower case, without port, brackets and the
// final dot.
func hostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return strings.ToLower(strings.TrimSuffix(host, "."))
}
