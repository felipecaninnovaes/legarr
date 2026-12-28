package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var testFS = fstest.MapFS{
	"index.html":    {Data: []byte("<html>legarr</html>")},
	"assets/app.js": {Data: []byte("console.log('legarr')")},
}

func get(t *testing.T, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	NewHandler(Options{AllowedHosts: testHosts, Static: testFS}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

func TestHealth(t *testing.T) {
	rec := get(t, "/api/health")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if got := strings.TrimSpace(rec.Body.String()); got != `{"status":"ok"}` {
		t.Errorf("body = %s", got)
	}
}

func TestUnknownAPIRouteIsNotFound(t *testing.T) {
	if rec := get(t, "/api/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestSPA(t *testing.T) {
	tests := []struct {
		target, want string
	}{
		{"/", "<html>legarr</html>"},
		{"/assets/app.js", "console.log('legarr')"},
		{"/series/42", "<html>legarr</html>"}, // client-side route
	}
	for _, tt := range tests {
		t.Run(tt.target, func(t *testing.T) {
			rec := get(t, tt.target)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			if got := rec.Body.String(); got != tt.want {
				t.Errorf("body = %q, want %q", got, tt.want)
			}
		})
	}
}

// CA32: no site can put legarr in a frame and lure clicks onto its buttons.
func TestNoFraming(t *testing.T) {
	h := NewHandler(Options{Static: testFS, AllowedHosts: testHosts})
	for _, target := range []string{"/", "/activity/history", "/api/health", "/api/translations?state=active", "/api/nope"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if csp, xfo := rec.Header().Get("Content-Security-Policy"), rec.Header().Get("X-Frame-Options"); csp != "frame-ancestors 'none'" || xfo != "DENY" {
			t.Errorf("GET %s: Content-Security-Policy = %q, X-Frame-Options = %q", target, csp, xfo)
		}
	}
}
