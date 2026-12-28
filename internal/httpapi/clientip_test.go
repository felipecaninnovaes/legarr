package httpapi

import (
	"net/http"
	"net/http/httptest"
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
