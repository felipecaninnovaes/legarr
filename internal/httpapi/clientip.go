package httpapi

import (
	"net/http"
	"net/netip"
	"strings"
)

// remoteIP is the address of the connection. Behind a reverse proxy it is
// the proxy's: forwarding headers can be forged. It is the zero Addr if
// unknown.
func remoteIP(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap().WithZone("")
}

func isLocalIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

// fromLocalNetwork reports whether the connection and every address in the
// forwarding headers are local. The headers can only take the permission
// away, so forging them gains nothing. What cannot be read counts as public.
func fromLocalNetwork(r *http.Request) bool {
	if !isLocalIP(remoteIP(r)) {
		return false
	}
	for _, name := range []string{"X-Forwarded-For", "X-Real-Ip"} {
		for _, value := range r.Header.Values(name) {
			for node := range strings.SplitSeq(value, ",") {
				if !isLocalNode(node) {
					return false
				}
			}
		}
	}
	for _, value := range r.Header.Values("Forwarded") {
		// Quoted strings are not parsed: a comma or semicolon in one leaves
		// an element without a readable "for", which is refused.
		for element := range strings.SplitSeq(value, ",") {
			found := false
			for pair := range strings.SplitSeq(element, ";") {
				key, node, _ := strings.Cut(pair, "=")
				if !strings.EqualFold(strings.TrimSpace(key), "for") {
					continue
				}
				if found = isLocalNode(node); !found {
					return false
				}
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// isLocalNode reads an address with or without port, brackets and quotes.
func isLocalNode(node string) bool {
	node = strings.Trim(strings.TrimSpace(node), `"`)
	if ap, err := netip.ParseAddrPort(node); err == nil {
		return isLocalIP(ap.Addr())
	}
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(node, "["), "]"))
	return err == nil && isLocalIP(ip)
}
