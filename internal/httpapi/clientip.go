package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"unicode"
)

// TrustedProxies are the addresses whose X-Forwarded-For legarr believes.
type TrustedProxies []netip.Prefix

// ParseTrustedProxies reads IPs and CIDR blocks separated by commas or
// spaces. The error quotes the item that is wrong.
func ParseTrustedProxies(s string) (TrustedProxies, error) {
	var proxies TrustedProxies
	for item := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		p, err := parseProxy(item)
		if err != nil {
			return nil, fmt.Errorf("%q %w", item, err)
		}
		proxies = append(proxies, p)
	}
	return proxies, nil
}

func parseProxy(item string) (netip.Prefix, error) {
	errInvalid := errors.New("is not an IP address or a CIDR block")
	p, err := netip.ParsePrefix(item)
	if err != nil {
		ip, err := netip.ParseAddr(item)
		if err != nil || ip.Zone() != "" {
			return netip.Prefix{}, errInvalid
		}
		p = netip.PrefixFrom(ip, ip.BitLen())
	}
	// Addresses are compared unmapped, so blocks must be too.
	if ip := p.Addr(); ip.Is4In6() {
		if p.Bits() < 96 {
			return netip.Prefix{}, errInvalid
		}
		p = netip.PrefixFrom(ip.Unmap(), p.Bits()-96)
	}
	if p.Bits() == 0 {
		return netip.Prefix{}, errors.New("would trust every address")
	}
	return p, nil
}

func (t TrustedProxies) contains(ip netip.Addr) bool {
	return slices.ContainsFunc(t, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// clientIP is the address of who made the request. Each proxy appends to
// X-Forwarded-For the address that called it, so only what trusted proxies
// wrote counts: reading from the end, the client is the first address that
// is not one of them. It is the address of the connection if that is not a
// trusted proxy, or if the header is missing or unreadable up to the client.
func (t TrustedProxies) clientIP(r *http.Request) netip.Addr {
	remote := remoteIP(r)
	if !t.contains(remote) {
		return remote
	}
	client := remote
	for _, value := range slices.Backward(r.Header.Values("X-Forwarded-For")) {
		for _, node := range slices.Backward(strings.Split(value, ",")) {
			ip, ok := parseNode(node)
			if !ok {
				return remote
			}
			if client = ip; !t.contains(ip) {
				return client
			}
		}
	}
	return client
}

// remoteIP is the address of the connection. Behind a reverse proxy it is
// the proxy's; see clientIP. It is the zero Addr if unknown.
func remoteIP(r *http.Request) netip.Addr {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap().WithZone("")
}

func isLocalIP(ip netip.Addr) bool {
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

func isLocalNode(node string) bool {
	ip, ok := parseNode(node)
	return ok && isLocalIP(ip)
}

// parseNode reads an address of a forwarding header, with or without port,
// brackets and quotes. It drops the zone.
func parseNode(node string) (netip.Addr, bool) {
	node = strings.Trim(strings.TrimSpace(node), `"`)
	if ap, err := netip.ParseAddrPort(node); err == nil {
		return ap.Addr().Unmap().WithZone(""), true
	}
	ip, err := netip.ParseAddr(strings.TrimSuffix(strings.TrimPrefix(node, "["), "]"))
	return ip.Unmap().WithZone(""), err == nil
}
