package httpapi

import (
	"bytes"
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/auth"
	"github.com/felipecaninnovaes/legarr/internal/sqlite"
)

const (
	testPassword = "correct horse"
	testKey      = "test-api-key"
	testToken    = "test-token"
	loginBody    = `{"username":"ana","password":"correct horse"}`
)

// authAPI serves a handler with the real auth service.
type authAPI struct {
	handler http.Handler
	svc     *auth.Service
	store   *sqlite.Store
	logs    *bytes.Buffer
}

func newAuthAPI(t *testing.T) authAPI {
	t.Helper()
	a := authAPI{store: newStore(t), logs: &bytes.Buffer{}}
	a.svc = auth.New(a.store, slog.New(slog.NewTextHandler(a.logs, nil)))
	a.handler = NewHandler(Options{Static: testFS, AllowedHosts: testHosts, Auth: a.svc})
	return a
}

// trusting is a with a new handler that trusts proxies.
func (a authAPI) trusting(t *testing.T, proxies string) authAPI {
	t.Helper()
	trusted, err := ParseTrustedProxies(proxies)
	if err != nil {
		t.Fatal(err)
	}
	a.handler = NewHandler(Options{Static: testFS, AllowedHosts: testHosts, Auth: a.svc, TrustedProxies: trusted})
	return a
}

// withAccount is newAuthAPI with the account ana, a session with testToken
// and the API key testKey. Its password hash is cheap, unlike real ones.
func withAccount(t *testing.T) authAPI {
	t.Helper()
	a := newAuthAPI(t)
	salt := []byte("salt")
	key, err := pbkdf2.Key(sha256.New, testPassword, salt, 1, sha256.Size)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.RawStdEncoding.EncodeToString
	err = a.store.CreateAccount(context.Background(),
		auth.Account{Username: "ana", PasswordHash: "$pbkdf2-sha256$i=1$" + b64(salt) + "$" + b64(key)},
		auth.Session{Token: sha256.Sum256([]byte(testToken)), LastUsed: time.Now()}, testKey)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// call sends body as JSON from 192.168.0.10, with headers "Name", "value".
// "Remote" sets the address of the connection and "Host" the host.
func (a authAPI) call(method, target, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.RemoteAddr = "192.168.0.10:5000"
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(headers); i += 2 {
		switch name, value := headers[i], headers[i+1]; name {
		case "Remote":
			req.RemoteAddr = value
		case "Host":
			req.Host = value
		default:
			req.Header.Set(name, value)
		}
	}
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	return rec
}

func cookie(token string) []string { return []string{"Cookie", sessionCookie + "=" + token} }

// sessionOf returns the cookie that rec sets, nil if none.
func sessionOf(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return c
		}
	}
	return nil
}

func (a authAPI) wantState(t *testing.T, token, want string) {
	t.Helper()
	rec := a.call(http.MethodGet, "/api/auth/status", "", cookie(token)...)
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Errorf("status = %d %s, want %s", rec.Code, got, want)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q", got)
	}
}

const authenticated = `{"state":"authenticated","username":"ana"}`

// CA6, CA7, CA8
func TestSetup(t *testing.T) {
	a := newAuthAPI(t)
	a.wantState(t, "", `{"state":"setup"}`)
	for _, tt := range []struct {
		name, body string
		headers    []string
		want       int
	}{
		{"short password", `{"username":"ana","password":"1234567"}`, nil, 400},
		{"no username", `{"password":"correct horse"}`, nil, 400},
		{"public IP", loginBody, []string{"Remote", "203.0.113.5:5000"}, 403},
		{"public IP behind a proxy", loginBody, []string{"X-Forwarded-For", "203.0.113.5"}, 403},
	} {
		rec := a.call(http.MethodPost, "/api/auth/setup", tt.body, tt.headers...)
		if rec.Code != tt.want || sessionOf(rec) != nil || !strings.Contains(rec.Body.String(), `"error"`) {
			t.Errorf("%s = %d %s", tt.name, rec.Code, rec.Body)
		}
	}
	a.wantState(t, "", `{"state":"setup"}`)

	rec := a.call(http.MethodPost, "/api/auth/setup", loginBody)
	c := sessionOf(rec)
	if rec.Code != http.StatusCreated || c == nil {
		t.Fatalf("setup = %d %s", rec.Code, rec.Body)
	}
	a.wantState(t, c.Value, authenticated)
	a.wantState(t, "", `{"state":"login"}`)
	if rec := a.call(http.MethodPost, "/api/auth/setup", loginBody); rec.Code != http.StatusConflict || sessionOf(rec) != nil {
		t.Errorf("second setup = %d %s", rec.Code, rec.Body)
	}
}

// CA5
func TestAuthOrigin(t *testing.T) {
	a := withAccount(t)
	for _, rt := range apiRoutes(translationsHandler{}, authHandler{auth: auth.New(a.store, nil)}) {
		method, target, _ := strings.Cut(rt.pattern, " ")
		if rec := a.call(method, target, loginBody, append(cookie(testToken), "Host", "evil.example")...); rec.Code != http.StatusForbidden {
			t.Errorf("unknown Host: %s = %d", rt.pattern, rec.Code)
		}
		if method == http.MethodGet {
			continue
		}
		if rec := a.call(method, target, loginBody, append(cookie(testToken), "Origin", "http://evil.example")...); rec.Code != http.StatusForbidden {
			t.Errorf("other origin: %s = %d", rt.pattern, rec.Code)
		}
	}
	a.wantState(t, testToken, authenticated)
}

// CA13
func TestCookie(t *testing.T) {
	a := withAccount(t)
	for _, tt := range []struct {
		headers []string
		secure  bool
	}{{nil, false}, {[]string{"X-Forwarded-Proto", "http"}, false}, {[]string{"X-Forwarded-Proto", "https"}, true}, {[]string{"X-Forwarded-Proto", "HTTPS, http"}, true}} {
		rec := a.call(http.MethodPost, "/api/auth/login", loginBody, tt.headers...)
		c := sessionOf(rec)
		if rec.Code != http.StatusOK || c == nil {
			t.Fatalf("login = %d %s", rec.Code, rec.Body)
		}
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure != tt.secure || c.Path != "/" || c.MaxAge != 30*24*60*60 {
			t.Errorf("%v: cookie = %s", tt.headers, c.Raw)
		}
		a.wantState(t, c.Value, authenticated)
	}
}

// A session in use gets its cookie extended too.
func TestCookieRenewal(t *testing.T) {
	a := withAccount(t)
	if rec := a.call(http.MethodGet, "/api/auth/api-key", "", cookie(testToken)...); rec.Code != http.StatusOK || sessionOf(rec) != nil {
		t.Errorf("fresh session: %d, cookie %v", rec.Code, sessionOf(rec))
	}
	old := auth.Session{Token: sha256.Sum256([]byte(testToken)), LastUsed: time.Now().Add(-2 * time.Hour)}
	if err := a.store.TouchSession(context.Background(), old); err != nil {
		t.Fatal(err)
	}
	rec := a.call(http.MethodGet, "/api/auth/api-key", "", cookie(testToken)...)
	if c := sessionOf(rec); rec.Code != http.StatusOK || c == nil || c.Value != testToken || c.MaxAge <= 0 {
		t.Errorf("older session: %d, cookie %v", rec.Code, c)
	}
}

// CA14
func TestLogout(t *testing.T) {
	a := withAccount(t)
	other := sessionOf(a.call(http.MethodPost, "/api/auth/login", loginBody)).Value
	rec := a.call(http.MethodPost, "/api/auth/logout", "", cookie(testToken)...)
	if c := sessionOf(rec); rec.Code != http.StatusNoContent || c == nil || c.MaxAge >= 0 || c.Value != "" {
		t.Errorf("logout = %d, cookie %v", rec.Code, c)
	}
	a.wantState(t, testToken, `{"state":"login"}`)
	a.wantState(t, other, authenticated)
	if rec := a.call(http.MethodPost, "/api/auth/logout-all", "", cookie(other)...); rec.Code != http.StatusNoContent {
		t.Errorf("logout-all = %d", rec.Code)
	}
	a.wantState(t, other, `{"state":"login"}`)
}

// CA11, CA15, CA16
func TestLoginFailure(t *testing.T) {
	a := withAccount(t)
	var first string
	for i, body := range []string{`{"username":"typed-name","password":"correct horse"}`, `{"username":"ana","password":"typed-password"}`, `{}`, `{"username":"Ana","password":"correct horse"}`, `{"username":"ana"}`} {
		rec := a.call(http.MethodPost, "/api/auth/login", body, "X-Forwarded-For", "10.0.0."+string(rune('1'+i)))
		if rec.Code != http.StatusUnauthorized || sessionOf(rec) != nil {
			t.Fatalf("%s = %d %s", body, rec.Code, rec.Body)
		}
		if first == "" {
			first = rec.Body.String()
		} else if rec.Body.String() != first {
			t.Errorf("%s: %q differs from %q", body, rec.Body, first)
		}
	}
	rec := a.call(http.MethodPost, "/api/auth/login", loginBody, "X-Forwarded-For", "10.0.0.9")
	if wait := rec.Header().Get("Retry-After"); rec.Code != http.StatusTooManyRequests || (wait != "60" && wait != "59") {
		t.Errorf("sixth = %d, Retry-After %q", rec.Code, wait)
	}
	if rec := a.call(http.MethodPost, "/api/auth/login", loginBody, "Remote", "192.168.0.11:5000"); rec.Code != http.StatusOK {
		t.Errorf("another IP = %d", rec.Code)
	}
	logs := a.logs.String()
	if n := strings.Count(logs, `msg="login failed" ip=192.168.0.10 reason=`); n != 6 || strings.Count(logs, "\n") != 6 || strings.Contains(logs, "typed") {
		t.Errorf("logs:\n%s", logs)
	}
}

const (
	proxyBlock = "10.1.0.0/16"
	proxyConn  = "10.1.0.2:5000"
	wrongBody  = `{"username":"ana","password":"wrong"}`
)

// CA6, CA7, CA8, CA9 of spec 0006: five failures from the clients in turns,
// then who is blocked and who is not.
func TestLoginLimitByClient(t *testing.T) {
	direct := func(ip string) []string {
		return []string{"Remote", netip.AddrPortFrom(netip.MustParseAddr(ip), 5000).String()}
	}
	proxied := func(ip string) []string { return []string{"Remote", proxyConn, "X-Forwarded-For", ip} }
	untrusted := func(ip string) []string { return []string{"Remote", "192.168.0.10:5000", "X-Forwarded-For", ip} }
	block := []string{"2001:db8:0:1::1", "2001:db8:0:1::2", "2001:db8:0:1::3", "2001:db8:0:1:ffff::4", "2001:db8:0:1::5"}
	for _, tt := range []struct {
		name     string
		from     func(ip string) []string
		failures []string
		blocked  string
		free     string // "" if nobody else can get in this way
	}{
		{"proxied", proxied, []string{"203.0.113.5"}, "203.0.113.5", "203.0.113.6"},
		{"forged header", untrusted, []string{"203.0.113.1", "203.0.113.2", "203.0.113.3", "203.0.113.4", "203.0.113.5"}, "203.0.113.6", ""},
		{"forged first item", proxied, []string{"198.51.100.1, 203.0.113.5", "198.51.100.2, 203.0.113.5"}, "198.51.100.3, 203.0.113.5", "198.51.100.1, 203.0.113.6"},
		{"IPv6", direct, block, "2001:db8:0:1::9", "2001:db8:0:2::1"},
		{"IPv6 proxied", proxied, block, "2001:db8:0:1::9", "2001:db8:0:2::1"},
		{"mapped IPv4", direct, []string{"::ffff:203.0.113.5"}, "203.0.113.5", "203.0.113.6"},
		{"mapped IPv4 proxied", proxied, []string{"::ffff:203.0.113.5"}, "203.0.113.5", "203.0.113.6"},
	} {
		for _, action := range []struct{ method, target, wrong, right string }{
			{http.MethodPost, "/api/auth/login", wrongBody, loginBody},
			{http.MethodPut, "/api/auth/account", `{"current_password":"wrong","username":"ana"}`, `{"current_password":"correct horse","username":"ana"}`},
		} {
			a := withAccount(t).trusting(t, proxyBlock)
			call := func(body, ip string) *httptest.ResponseRecorder {
				return a.call(action.method, action.target, body, append(tt.from(ip), cookie(testToken)...)...)
			}
			for i := range 5 {
				if rec := call(action.wrong, tt.failures[i%len(tt.failures)]); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
					t.Fatalf("%s: %s: failure %d = %d %s", tt.name, action.target, i+1, rec.Code, rec.Body)
				}
			}
			if rec := call(action.right, tt.blocked); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
				t.Errorf("%s: %s: blocked client = %d %s", tt.name, action.target, rec.Code, rec.Body)
			}
			if tt.free == "" {
				continue
			}
			if rec := call(action.right, tt.free); rec.Code != http.StatusOK {
				t.Errorf("%s: %s: another client = %d %s", tt.name, action.target, rec.Code, rec.Body)
			}
		}
	}
}

// CA10 of spec 0006: the whole address, not its block.
func TestLoginFailureClientIP(t *testing.T) {
	a := withAccount(t).trusting(t, proxyBlock)
	a.call(http.MethodPost, "/api/auth/login", `{"username":"typed-name","password":"typed-password"}`,
		"Remote", proxyConn, "X-Forwarded-For", "2001:db8:0:1::7")
	logs := a.logs.String()
	if !strings.HasSuffix(logs, `msg="login failed" ip=2001:db8:0:1::7 reason=bad_credentials`+"\n") || strings.Count(logs, "\n") != 1 || strings.Contains(logs, "typed") {
		t.Errorf("logs:\n%s", logs)
	}
}

// CA11 of spec 0006. CA12 is TestSetup and TestFromLocalNetwork.
func TestSetupBehindTrustedProxy(t *testing.T) {
	a := newAuthAPI(t).trusting(t, proxyBlock+" 203.0.113.9")
	for _, headers := range [][]string{
		nil,
		{"X-Real-IP", "192.168.0.20"},
		{"Forwarded", "for=192.168.0.20"},
		{"X-Forwarded-For", ""},
		{"X-Forwarded-For", "203.0.113.5"},
		{"X-Forwarded-For", "203.0.113.5, 192.168.0.20"},
		{"X-Forwarded-For", "192.168.0.20, 203.0.113.5"},
		{"X-Forwarded-For", "192.168.0.20", "X-Real-IP", "203.0.113.5"},
		{"X-Forwarded-For", "192.168.0.20", "Forwarded", "for=203.0.113.5"},
		{"X-Forwarded-For", "192.168.0.20", "Remote", "203.0.113.9:5000"}, // trusted, but public
	} {
		rec := a.call(http.MethodPost, "/api/auth/setup", loginBody, append([]string{"Remote", proxyConn}, headers...)...)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "local network") {
			t.Errorf("%q = %d %s", headers, rec.Code, rec.Body)
		}
	}
	a.wantState(t, "", `{"state":"setup"}`)
	if rec := a.call(http.MethodPost, "/api/auth/setup", loginBody, "Remote", proxyConn, "X-Forwarded-For", "192.168.0.20"); rec.Code != http.StatusCreated {
		t.Errorf("local client = %d %s", rec.Code, rec.Body)
	}
}

// CA13 of spec 0006
func TestUntrustedProxyWarning(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(old)

	login := func(a authAPI, headers ...string) {
		t.Helper()
		if rec := a.call(http.MethodPost, "/api/auth/login", loginBody, headers...); rec.Code != http.StatusOK {
			t.Fatalf("login = %d %s", rec.Code, rec.Body)
		}
	}
	a := withAccount(t).trusting(t, proxyBlock)
	login(a)
	login(a, "Remote", proxyConn, "X-Forwarded-For", "203.0.113.5")
	login(a, "Remote", "@", "X-Forwarded-For", "203.0.113.5")
	a.call(http.MethodGet, "/api/auth/status", "", "X-Forwarded-For", "203.0.113.5")
	if logs.Len() > 0 {
		t.Errorf("unexpected warning:\n%s", logs.String())
	}

	for _, proxies := range []string{proxyBlock, ""} {
		logs.Reset()
		a := a.trusting(t, proxies)
		for _, remote := range []string{"192.168.0.10:5000", "192.168.0.10:5001", "192.168.0.11:5000"} {
			login(a, "Remote", remote, "X-Forwarded-For", "203.0.113.5")
		}
		got := logs.String()
		if strings.Count(got, "\n") != 1 || !strings.Contains(got, "level=WARN") || !strings.Contains(got, "ip=192.168.0.10") ||
			!strings.Contains(got, "LEGARR_TRUSTED_PROXIES") || strings.Contains(got, "203.0.113.5") || strings.Contains(got, "login failed") {
			t.Errorf("trusting %q, logs:\n%s", proxies, got)
		}
	}
}

// CA17
func TestChangeAccount(t *testing.T) {
	a := withAccount(t)
	change := func(body string) *httptest.ResponseRecorder {
		return a.call(http.MethodPut, "/api/auth/account", body, cookie(testToken)...)
	}
	if rec := change(`{"current_password":"wrong","username":"bia"}`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "current password") {
		t.Errorf("wrong password = %d %s", rec.Code, rec.Body)
	}
	for _, body := range []string{`{"current_password":"correct horse"}`, `{"current_password":"correct horse","password":""}`} {
		if rec := change(body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
	a.wantState(t, testToken, authenticated)
	rec := change(`{"current_password":"correct horse","username":"bia","password":"battery staple"}`)
	if want := `{"state":"authenticated","username":"bia"}`; rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != want {
		t.Errorf("change = %d %s", rec.Code, rec.Body)
	}
	if rec := a.call(http.MethodPost, "/api/auth/login", `{"username":"bia","password":"battery staple"}`); rec.Code != http.StatusOK {
		t.Errorf("login = %d %s", rec.Code, rec.Body)
	}
}

// CA18, CA19: only a session reaches the account routes.
func TestSessionRoutes(t *testing.T) {
	a := withAccount(t)
	body := `{"current_password":"correct horse","username":"bia"}`
	n := 0
	for _, rt := range apiRoutes(translationsHandler{}, authHandler{auth: auth.New(a.store, nil)}) {
		if rt.access != accessSession {
			continue
		}
		n++
		method, target, _ := strings.Cut(rt.pattern, " ")
		for _, headers := range [][]string{nil, cookie("x"), {"X-Api-Key", testKey}} {
			if rec := a.call(method, target, body, headers...); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s with %v = %d %s", rt.pattern, headers, rec.Code, rec.Body)
			}
		}
	}
	if n != 5 {
		t.Errorf("%d session routes, want 5", n)
	}
	a.wantState(t, testToken, authenticated)

	key := func(method, target string) string {
		rec := a.call(method, target, "", cookie(testToken)...)
		var b apiKeyResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", target, rec.Code, rec.Body)
		}
		return b.APIKey
	}
	if got := key(http.MethodGet, "/api/auth/api-key"); got != testKey {
		t.Errorf("key = %q", got)
	}
	renewed := key(http.MethodPost, "/api/auth/api-key/renew")
	if got := key(http.MethodGet, "/api/auth/api-key"); got != renewed || got == testKey {
		t.Errorf("key after renewing = %q, want %q", got, renewed)
	}
}

func TestAuthInvalidBody(t *testing.T) {
	a := withAccount(t)
	for _, tt := range []struct {
		name, body, contentType string
		want                    int
	}{
		{"not JSON", "username=ana", "application/json", 400},
		{"list", "[]", "application/json", 400},
		{"two objects", loginBody + loginBody, "application/json", 400},
		{"empty", "", "application/json", 400},
		{"form", loginBody, "text/plain", 415},
		{"huge", `{"username":"` + strings.Repeat("a", maxAuthBody) + `"}`, "application/json", 413},
		{"huge tail", loginBody + strings.Repeat(" ", maxAuthBody), "application/json", 413},
	} {
		for _, rt := range [][2]string{{"POST", "/api/auth/setup"}, {"POST", "/api/auth/login"}, {"PUT", "/api/auth/account"}} {
			rec := a.call(rt[0], rt[1], tt.body, append(cookie(testToken), "Content-Type", tt.contentType)...)
			if rec.Code != tt.want {
				t.Errorf("%s: %s = %d %s", tt.name, rt[1], rec.Code, rec.Body)
			}
		}
	}
}

// Without a readable database nobody gets in, and the error stays in the log.
func TestAuthStoreFailure(t *testing.T) {
	a := withAccount(t)
	if err := a.store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, rt := range [][2]string{{"GET", "/api/auth/status"}, {"GET", "/api/auth/api-key"}, {"POST", "/api/auth/login"}, {"POST", "/api/auth/setup"}} {
		rec := a.call(rt[0], rt[1], loginBody, cookie(testToken)...)
		if rec.Code != http.StatusInternalServerError || sessionOf(rec) != nil || strings.Contains(rec.Body.String(), "sql") {
			t.Errorf("%s = %d %s", rt[1], rec.Code, rec.Body)
		}
	}
}
