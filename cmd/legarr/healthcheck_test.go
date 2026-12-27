package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// CA1, CA2: exit 0 only for a 200 from /api/health; anything else is 1,
// and a server that never answers is cut off by the timeout.
func TestHealthcheck(t *testing.T) {
	healthTimeout = 100 * time.Millisecond
	t.Cleanup(func() { healthTimeout = 5 * time.Second })

	serve := func(h http.HandlerFunc) string {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		return strings.TrimPrefix(srv.URL, "http://")
	}
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/health" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(code)
		}
	}

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := closed.Addr().String()
	_ = closed.Close()

	tests := []struct {
		name string
		addr string
		want int
	}{
		{"ok", serve(status(http.StatusOK)), 0},
		{"server error", serve(status(http.StatusInternalServerError)), 1},
		{"no server", closedAddr, 1},
		{"never answers", serve(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }), 1},
		{"invalid addr", "not-an-addr", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			start := time.Now()
			if got := healthcheck(context.Background(), tt.addr, &stderr); got != tt.want {
				t.Errorf("healthcheck(%q) = %d, want %d", tt.addr, got, tt.want)
			}
			if elapsed := time.Since(start); elapsed > 2*time.Second {
				t.Errorf("took %v, want it bounded by the timeout", elapsed)
			}
			if tt.want != 0 && stderr.Len() == 0 {
				t.Error("failure printed nothing to stderr")
			}
		})
	}
}

// CA3: an empty host means loopback and a missing LEGARR_ADDR means :6868.
func TestHealthURL(t *testing.T) {
	tests := []struct {
		addr, want string
	}{
		{"", "http://127.0.0.1:6868/api/health"},
		{":7000", "http://127.0.0.1:7000/api/health"},
		{"localhost:7000", "http://localhost:7000/api/health"},
		{"[::1]:7000", "http://[::1]:7000/api/health"},
	}
	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			got, err := healthURL(tt.addr)
			if err != nil || got != tt.want {
				t.Errorf("healthURL(%q) = %q, %v; want %q", tt.addr, got, err, tt.want)
			}
		})
	}
	if _, err := healthURL("7000"); err == nil {
		t.Error(`healthURL("7000") returned no error`)
	}
}

// `legarr healthcheck` exits with the check's code instead of starting the
// server. main calls os.Exit, so it runs in a child process.
func TestHealthcheckSubcommand(t *testing.T) {
	if os.Getenv("LEGARR_TEST_MAIN") == "1" {
		os.Args = []string{"legarr", "healthcheck"}
		main()
		return
	}
	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := closed.Addr().String()
	_ = closed.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHealthcheckSubcommand$")
	cmd.Env = append(os.Environ(), "LEGARR_TEST_MAIN=1", "LEGARR_ADDR="+addr, "LEGARR_CONFIG_DIR="+t.TempDir())
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("exit = %v, want code 1; output:\n%s", err, out)
	}
	if strings.Contains(string(out), "legarr listening") {
		t.Errorf("the server started:\n%s", out)
	}
}
