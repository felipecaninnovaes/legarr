package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const accountBody = `{"username":"ana","password":"correct horse"}`

// client calls an app from the local network, keeping the session cookie.
type client struct {
	t      *testing.T
	app    *app
	cookie *http.Cookie
}

func (c *client) call(method, target, body string) (int, string) {
	c.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host, req.RemoteAddr = "localhost", "127.0.0.1:5000"
	req.Header.Set("Content-Type", "application/json")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.app.handler.ServeHTTP(rec, req)
	if cookies := rec.Result().Cookies(); len(cookies) > 0 {
		c.cookie = cookies[0]
	}
	return rec.Code, rec.Body.String()
}

func (c *client) want(status int, method, target, body string) string {
	c.t.Helper()
	code, got := c.call(method, target, body)
	if code != status {
		c.t.Fatalf("%s %s = %d %s, want %d", method, target, code, got, status)
	}
	return got
}

func (c *client) wantState(want string) {
	c.t.Helper()
	if got := c.want(http.StatusOK, http.MethodGet, "/api/auth/status", ""); !strings.Contains(got, `"state":"`+want+`"`) {
		c.t.Errorf("status = %s, want %s", got, want)
	}
}

func (c *client) apiKey() string {
	c.t.Helper()
	var b struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal([]byte(c.want(http.StatusOK, http.MethodGet, "/api/auth/api-key", "")), &b); err != nil || b.APIKey == "" {
		c.t.Fatalf("key = %q, %v", b.APIKey, err)
	}
	return b.APIKey
}

func startWithLogs(t *testing.T, dir string, logs *bytes.Buffer) *app {
	t.Helper()
	a, err := newApp(context.Background(), dir, static, slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// CA10 (the warning), CA12 (a restart keeps the session)
func TestNoAccountWarning(t *testing.T) {
	const warning = "legarr has no account yet"
	dir := t.TempDir()
	c := &client{t: t}
	for i, want := range []bool{true, true, false} {
		var logs bytes.Buffer
		c.app = startWithLogs(t, dir, &logs)
		if got := strings.Contains(logs.String(), warning); got != want {
			t.Errorf("start %d: warning = %v, want %v:\n%s", i+1, got, want, logs.String())
		}
		if i == 1 {
			c.want(http.StatusCreated, http.MethodPost, "/api/auth/setup", accountBody)
		}
		if i == 2 {
			c.wantState("authenticated")
		}
		if err := c.app.close(); err != nil {
			t.Fatal(err)
		}
	}
}

// CA24, CA25
func TestResetAuth(t *testing.T) {
	dir, media := configured(t, "http://translator.invalid")
	path := filepath.Join(media, "a.mkv")
	seed(t, dir, queuedJob("q1", path))
	reset := func() {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := resetAuth(dir, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "restart") || stderr.Len() > 0 {
			t.Fatalf("reset-auth = %d, %q, %q", code, stdout.String(), stderr.String())
		}
	}
	restart := func(c *client) {
		t.Helper()
		if err := c.app.close(); err != nil {
			t.Fatal(err)
		}
		c.app = startApp(t, dir)
	}

	reset() // without an account it does nothing
	c := &client{t: t, app: startApp(t, dir)}
	c.want(http.StatusCreated, http.MethodPost, "/api/auth/setup", accountBody)
	key := c.apiKey()

	reset()
	reset()
	c.wantState("authenticated") // the running server goes on
	restart(c)
	c.wantState("setup")
	c.want(http.StatusUnauthorized, http.MethodGet, "/api/auth/api-key", "")
	c.want(http.StatusCreated, http.MethodPost, "/api/auth/setup", `{"username":"bia","password":"battery staple"}`)
	if got := c.apiKey(); got != key {
		t.Errorf("API key = %q, want the old one, %q", got, key)
	}
	restart(c) // the request was used up
	c.wantState("authenticated")
	if err := c.app.close(); err != nil {
		t.Fatal(err)
	}
	if j := storedJob(t, dir, "q1"); j.Path != path {
		t.Errorf("job = %+v", j)
	}
}

func TestResetAuthWithoutDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	var stdout, stderr bytes.Buffer
	if code := resetAuth(dir, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), dir) || stdout.Len() > 0 {
		t.Errorf("reset-auth = %d, %q, %q", code, stdout.String(), stderr.String())
	}
}

func TestResetAuthWithoutPermission(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	var stdout, stderr bytes.Buffer
	if code := resetAuth(dir, &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), dir) {
		t.Errorf("reset-auth = %d, %q", code, stderr.String())
	}
}

// A request that stays behind would delete the next account as well.
func TestResetRequestNotRemoved(t *testing.T) {
	dir := t.TempDir()
	request := filepath.Join(dir, "reset-auth.request")
	if err := os.MkdirAll(filepath.Join(request, "x"), 0o700); err != nil { // not empty: cannot be removed
		t.Fatal(err)
	}
	if _, err := newApp(context.Background(), dir, static, slog.New(slog.DiscardHandler)); err == nil || !strings.Contains(err.Error(), request) {
		t.Errorf("err = %v, want it to name %s", err, request)
	}
}

// CA26
func TestAuthSecretsNeverLeak(t *testing.T) {
	const newPassword = "battery staple"
	dir := t.TempDir()
	var logs bytes.Buffer
	defer swapLogger(&logs)()
	c := &client{t: t, app: startWithLogs(t, dir, &logs)}
	var tokens, keys []string
	c.want(http.StatusCreated, http.MethodPost, "/api/auth/setup", accountBody)
	tokens, keys = append(tokens, c.cookie.Value), append(keys, c.apiKey())
	c.want(http.StatusUnauthorized, http.MethodPost, "/api/auth/login", `{"username":"correct horse","password":"battery staple"}`)
	c.want(http.StatusOK, http.MethodPost, "/api/auth/login", accountBody)
	tokens = append(tokens, c.cookie.Value)
	c.want(http.StatusOK, http.MethodPut, "/api/auth/account", `{"current_password":"correct horse","password":"`+newPassword+`"}`)
	c.want(http.StatusOK, http.MethodPost, "/api/auth/api-key/renew", "")
	keys = append(keys, c.apiKey())
	if err := c.app.close(); err != nil {
		t.Fatal(err)
	}

	database := readDatabase(t, dir)
	for _, secret := range append(tokens, "correct horse", newPassword) {
		if strings.Contains(database, secret) {
			t.Errorf("%q is in the database", secret)
		}
	}
	for _, secret := range append(append(tokens, keys...), "correct horse", newPassword) {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("%q is in the log:\n%s", secret, logs.String())
		}
	}
}

// swapLogger sends the default logger, which internal/httpapi uses, to w.
func swapLogger(w *bytes.Buffer) (restore func()) {
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(w, nil)))
	return func() { slog.SetDefault(old) }
}
