package arr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type command struct {
	Method, Path, APIKey string
	Body                 map[string]any
}

// fakeArr records POST /api/v3/command calls and answers with status.
func fakeArr(t *testing.T, status int, reply string) (*httptest.Server, chan command) {
	t.Helper()
	calls := make(chan command, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		c := command{Method: r.Method, Path: r.URL.Path, APIKey: r.Header.Get("X-Api-Key")}
		_ = json.Unmarshal(data, &c.Body)
		calls <- c
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv, calls
}

// CA16: the rescan command for each type, with the instance's API key.
func TestRescan(t *testing.T) {
	tests := []struct {
		kind, base string
		want       map[string]any
	}{
		{Sonarr, "", map[string]any{"name": "RescanSeries", "seriesId": float64(42)}},
		{Radarr, "/radarr/", map[string]any{"name": "RescanMovie", "movieId": float64(42)}},
	}
	for _, tt := range tests {
		t.Run(tt.kind, func(t *testing.T) {
			srv, calls := fakeArr(t, http.StatusCreated, `{"id": 1, "name": "x"}`)
			c := New(tt.kind, srv.URL+tt.base, "key-123", time.Second)
			if err := c.Rescan(context.Background(), 42); err != nil {
				t.Fatal(err)
			}
			got := <-calls
			wantPath := strings.TrimSuffix(tt.base, "/") + "/api/v3/command"
			if got.Method != http.MethodPost || got.Path != wantPath || got.APIKey != "key-123" {
				t.Errorf("call = %+v, want POST %s with the key", got, wantPath)
			}
			if len(got.Body) != len(tt.want) || got.Body["name"] != tt.want["name"] ||
				got.Body["seriesId"] != tt.want["seriesId"] || got.Body["movieId"] != tt.want["movieId"] {
				t.Errorf("body = %v, want %v", got.Body, tt.want)
			}
		})
	}
}

// CA18 and CA21: failures are errors with a stable code and no API key.
func TestRescanFailures(t *testing.T) {
	const key = "key-secret-123"
	echo, _ := fakeArr(t, http.StatusUnauthorized, `{"error": "bad key key-secret-123"}`)
	broken, _ := fakeArr(t, http.StatusInternalServerError, "boom")
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); slow.Close() })
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	tests := []struct {
		name, url, want string
	}{
		{"401 echoing the key", echo.URL, "http_status: 401 Unauthorized"},
		{"500", broken.URL, "http_status: 500 Internal Server Error"},
		{"timeout", slow.URL, "request_failed: "},
		{"connection refused", closed.URL, "request_failed: "},
		{"key in the url", closed.URL + "/" + key, "request_failed: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := New(Sonarr, tt.url, key, 50*time.Millisecond).Rescan(context.Background(), 1)
			if err == nil || !strings.HasPrefix(err.Error(), tt.want) {
				t.Fatalf("err = %v, want prefix %q", err, tt.want)
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("err leaks the key: %v", err)
			}
		})
	}
}

func TestRescanners(t *testing.T) {
	srv, calls := fakeArr(t, http.StatusCreated, "{}")
	r := Rescanners{"tv": New(Sonarr, srv.URL, "k", time.Second)}
	if err := r.Rescan(context.Background(), "tv", 5); err != nil {
		t.Fatal(err)
	}
	if got := <-calls; got.Body["seriesId"] != float64(5) {
		t.Errorf("body = %v", got.Body)
	}
	if err := r.Rescan(context.Background(), "anime", 5); err == nil || !strings.Contains(err.Error(), "anime") {
		t.Errorf("unknown instance: err = %v", err)
	}
}
