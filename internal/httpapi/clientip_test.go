package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// CA8
func TestFromLocalNetwork(t *testing.T) {
	const lan = "192.168.0.10:5000"
	for _, tt := range []struct {
		remote  string
		headers []string
		want    bool
	}{
		{"127.0.0.1:5000", nil, true},
		{lan, nil, true},
		{"172.17.0.1:5000", nil, true},
		{"[::1]:5000", nil, true},
		{"[fd00::1]:5000", nil, true},
		{"[fe80::1%eth0]:5000", nil, true},
		{"[::ffff:192.168.0.10]:5000", nil, true},
		{"203.0.113.5:5000", nil, false},
		{"100.64.0.1:5000", nil, false}, // CGNAT and Tailscale
		{"[2001:db8::1]:5000", nil, false},
		{"[::ffff:203.0.113.5]:5000", nil, false},
		{"@", nil, false},
		{"", nil, false},

		{"203.0.113.5:5000", []string{"X-Forwarded-For", "192.168.0.10"}, false},
		{lan, []string{"X-Forwarded-For", "192.168.0.20"}, true},
		{lan, []string{"X-Forwarded-For", "192.168.0.20, 10.0.0.1:4711"}, true},
		{lan, []string{"X-Forwarded-For", "203.0.113.5"}, false},
		{lan, []string{"X-Forwarded-For", "192.168.0.20, 203.0.113.5"}, false},
		{lan, []string{"X-Forwarded-For", "203.0.113.5, 192.168.0.20"}, false},
		{lan, []string{"X-Forwarded-For", "192.168.0.20", "X-Forwarded-For", "203.0.113.5"}, false},
		{lan, []string{"X-Forwarded-For", ""}, false},
		{lan, []string{"X-Forwarded-For", "192.168.0.20,"}, false},
		{lan, []string{"X-Forwarded-For", "unknown"}, false},
		{lan, []string{"X-Real-IP", "192.168.0.20"}, true},
		{lan, []string{"X-Real-IP", "2001:db8::1"}, false},
		{lan, []string{"X-Forwarded-For", "192.168.0.20", "X-Real-IP", "203.0.113.5"}, false},
		{lan, []string{"Forwarded", "for=192.168.0.20;proto=https;by=10.0.0.1"}, true},
		{lan, []string{"Forwarded", `proto=https; For="[fd00::2]:4711", for=10.0.0.1`}, true},
		{lan, []string{"Forwarded", `for="[2001:db8::1]"`}, false},
		{lan, []string{"Forwarded", "for=10.0.0.1, for=203.0.113.5"}, false},
		{lan, []string{"Forwarded", "for=203.0.113.5;for=10.0.0.1"}, false},
		{lan, []string{"Forwarded", "for=unknown"}, false},
		{lan, []string{"Forwarded", "for=_hidden"}, false},
		{lan, []string{"Forwarded", "proto=https"}, false},
		{lan, []string{"Forwarded", ""}, false},
	} {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/setup", nil)
		r.RemoteAddr = tt.remote
		for i := 0; i < len(tt.headers); i += 2 {
			r.Header.Add(tt.headers[i], tt.headers[i+1])
		}
		if got := fromLocalNetwork(r); got != tt.want {
			t.Errorf("%s %q = %v, want %v", tt.remote, tt.headers, got, tt.want)
		}
	}
}

// CA1 of spec 0006
func TestParseTrustedProxies(t *testing.T) {
	for _, tt := range []struct {
		value   string
		in, out []string
	}{
		{"", nil, []string{"127.0.0.1", "::1", "10.0.0.1"}},
		{" , ,", nil, []string{"127.0.0.1", "10.0.0.1"}},
		{
			"172.18.0.5, 10.1.0.0/16 fd00::/8",
			[]string{"172.18.0.5", "10.1.2.3", "::ffff:10.1.2.3", "fd00::2"},
			[]string{"172.18.0.6", "10.2.0.1", "::ffff:172.18.0.6", "2001:db8::1"},
		},
		{"172.18.0.5/16", []string{"172.18.0.1", "172.18.255.1"}, []string{"172.19.0.1"}},
		{"10.0.0.1,,10.0.0.1\n\t2001:db8::1", []string{"10.0.0.1", "2001:db8::1"}, []string{"10.0.0.2", "2001:db8::2"}},
		{"::ffff:10.0.0.1 ::ffff:10.1.0.0/112", []string{"10.0.0.1", "10.1.2.3"}, []string{"10.0.0.2", "10.2.0.1"}},
	} {
		proxies, err := ParseTrustedProxies(tt.value)
		if err != nil {
			t.Errorf("%q: %v", tt.value, err)
			continue
		}
		for i, ip := range append(tt.in, tt.out...) {
			r := &http.Request{RemoteAddr: netip.AddrPortFrom(netip.MustParseAddr(ip), 5000).String()}
			if got, want := proxies.contains(remoteIP(r)), i < len(tt.in); got != want {
				t.Errorf("%q: %s trusted = %v, want %v", tt.value, ip, got, want)
			}
		}
		if proxies.contains(netip.Addr{}) {
			t.Errorf("%q: an unknown address is trusted", tt.value)
		}
	}
}

// CA2 of spec 0006
func TestParseTrustedProxiesInvalid(t *testing.T) {
	for _, item := range []string{
		"traefik", "10.0.0.0/33", "10.0.0.0/", "10.0.0", "10.0.0.1:80", "private", "fe80::1%eth0", "fe80::%eth0/64",
		"0.0.0.0/0", "::/0", "10.0.0.1/0", "::ffff:0:0/96", "::ffff:0:0/90",
	} {
		proxies, err := ParseTrustedProxies("10.0.0.1, " + item)
		if err == nil || proxies != nil || !strings.Contains(err.Error(), `"`+item+`"`) {
			t.Errorf("%s = %v, %v", item, proxies, err)
		}
	}
}

// CA3, CA4, CA5 of spec 0006
func TestClientIP(t *testing.T) {
	const (
		trusted = "10.1.0.0/16"
		proxy   = "10.1.0.2:5000"
	)
	for _, tt := range []struct {
		trusted, remote string
		forwarded       []string // one header each
		want            string
	}{
		{trusted, proxy, []string{"203.0.113.5"}, "203.0.113.5"},
		{trusted, proxy, []string{"198.51.100.9, 203.0.113.5"}, "203.0.113.5"},
		{trusted, proxy, []string{"203.0.113.5, 10.1.0.3"}, "203.0.113.5"},
		{trusted, proxy, []string{"198.51.100.9", "203.0.113.5"}, "203.0.113.5"},
		{trusted, proxy, []string{"203.0.113.5", "10.1.0.4, 10.1.0.3"}, "203.0.113.5"},
		{trusted, proxy, []string{"10.1.0.4, 10.1.0.3"}, "10.1.0.4"},
		{trusted, proxy, []string{"10.1.0.4", "10.1.0.3"}, "10.1.0.4"},
		{trusted, proxy, []string{"203.0.113.5:4711"}, "203.0.113.5"},
		{trusted, proxy, []string{"[2001:db8::1]:4711"}, "2001:db8::1"},
		{trusted, proxy, []string{"::ffff:203.0.113.5"}, "203.0.113.5"},
		{trusted, proxy, []string{"203.0.113.5, ::ffff:10.1.0.3"}, "203.0.113.5"},
		{trusted, proxy, []string{"fe80::1%eth0"}, "fe80::1"},
		{trusted, "[::ffff:10.1.0.2]:5000", []string{"203.0.113.5"}, "203.0.113.5"},
		{"fe80::/64", "[fe80::2%eth0]:5000", []string{"203.0.113.5"}, "203.0.113.5"},

		{trusted, "192.168.0.10:5000", []string{"203.0.113.5"}, "192.168.0.10"},
		{"", proxy, []string{"203.0.113.5"}, "10.1.0.2"},
		{"", "[fe80::1%eth0]:5000", nil, "fe80::1"},

		{trusted, proxy, nil, "10.1.0.2"},
		{trusted, proxy, []string{"unknown"}, "10.1.0.2"},
		{trusted, proxy, []string{""}, "10.1.0.2"},
		{trusted, proxy, []string{"203.0.113.5, unknown"}, "10.1.0.2"},
		{trusted, proxy, []string{"203.0.113.5, unknown, 10.1.0.3"}, "10.1.0.2"},
		{trusted, proxy, []string{"203.0.113.5", ""}, "10.1.0.2"},
		{trusted, proxy, []string{"unknown, 203.0.113.5"}, "203.0.113.5"},

		{trusted, "@", []string{"203.0.113.5"}, "invalid IP"},
	} {
		proxies, err := ParseTrustedProxies(tt.trusted)
		if err != nil {
			t.Fatal(err)
		}
		r := &http.Request{RemoteAddr: tt.remote, Header: http.Header{"X-Forwarded-For": tt.forwarded}}
		if got := proxies.clientIP(r).String(); got != tt.want {
			t.Errorf("%s %q with %q trusted = %s, want %s", tt.remote, tt.forwarded, tt.trusted, got, tt.want)
		}
	}
}
