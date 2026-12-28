package httpapi

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/felipecaninnovaes/legarr/internal/arr"
	"github.com/felipecaninnovaes/legarr/internal/auth"
)

// loggedIn sends the API key with every request that has no credential, for
// the tests of what comes after the login.
func loggedIn(t *testing.T, o Options) http.Handler {
	t.Helper()
	o.Auth = keyAuth{}
	h := NewHandler(o)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Api-Key", testKey)
		h.ServeHTTP(w, r)
	})
}

// keyAuth only knows testKey.
type keyAuth struct{ Auth }

func (keyAuth) Authenticate(context.Context, string) (ok, renewed bool, err error) {
	return false, false, nil
}
func (keyAuth) CheckAPIKey(_ context.Context, key string) (bool, error) { return key == testKey, nil }

// jobRoutes are the routes of /api/translations, taken from the table.
func jobRoutes(t *testing.T) (routes [][2]string) {
	t.Helper()
	for _, rt := range apiRoutes(translationsHandler{}, authHandler{}) {
		if method, target, _ := strings.Cut(rt.pattern, " "); strings.HasPrefix(target, "/api/translations") {
			routes = append(routes, [2]string{method, strings.Replace(target, "{id}", "f1", 1)})
		}
	}
	if len(routes) != 7 {
		t.Fatalf("%d routes, want 7", len(routes))
	}
	return routes
}

// withJobs is withAccount over a history of two jobs.
func withJobs(t *testing.T, o Options) authAPI {
	t.Helper()
	a := withAccount(t)
	for _, j := range history(2) {
		if err := a.store.Insert(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
	if o.Missing == nil {
		o.Translations = newAPIWithStore(t, a.store, stubRunner{}, nil).svc
	}
	o.Static, o.AllowedHosts, o.Auth = testFS, testHosts, auth.New(a.store, slog.New(slog.DiscardHandler))
	a.handler = NewHandler(o)
	return a
}

// CA1, CA3 (the key in the query string)
func TestRequiresCredential(t *testing.T) {
	a := withJobs(t, Options{})
	for _, rt := range jobRoutes(t) {
		for _, headers := range [][]string{nil, cookie("x"), cookie(""), {"X-Api-Key", "x"}, {"X-Api-Key", ""}, {"Authorization", "Bearer " + testKey}} {
			rec := a.call(rt[0], rt[1]+"?state=finished&apikey="+testKey+"&api_key="+testKey, `{"path":"/m/a.mkv"}`, headers...)
			if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusUnauthorized || got != `{"error":"login required"}` {
				t.Errorf("%v with %q = %d %s", rt, headers, rec.Code, got)
			}
		}
	}
	finished, total, err := a.store.Finished(context.Background(), 10, 0)
	if err != nil || total != 2 {
		t.Errorf("history = %v, %v", finished, err)
	}
	if queue, err := a.store.Unfinished(context.Background()); err != nil || len(queue) != 0 {
		t.Errorf("queue = %v, %v", queue, err)
	}
}

// CA3, and either credential is enough.
func TestEitherCredential(t *testing.T) {
	a := withJobs(t, Options{})
	for _, headers := range [][]string{
		{"X-Api-Key", testKey},
		cookie(testToken),
		append(cookie("x"), "X-Api-Key", testKey),
		append(cookie(testToken), "X-Api-Key", "x"),
	} {
		rec := a.call(http.MethodGet, "/api/translations?state=finished", "", headers...)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":2`) {
			t.Errorf("%q = %d %s", headers, rec.Code, rec.Body)
		}
	}
	if rec := a.call(http.MethodDelete, "/api/translations/f1", "", "X-Api-Key", testKey); rec.Code != http.StatusNoContent {
		t.Errorf("DELETE = %d %s", rec.Code, rec.Body)
	}
}

// CA2
func TestUnconfiguredHidesMissing(t *testing.T) {
	missing := Options{Missing: []string{"media_roots"}}
	a := withJobs(t, missing)
	noAccount := newAuthAPI(t)
	for _, rt := range jobRoutes(t) {
		for name, h := range map[string]authAPI{"unconfigured": a, "no account": noAccount} {
			rec := h.call(rt[0], rt[1], `{"path":"/m/a.mkv"}`, "X-Api-Key", "")
			if rec.Code != http.StatusUnauthorized || strings.Contains(rec.Body.String(), "missing") {
				t.Errorf("%s: %v = %d %s", name, rt, rec.Code, rec.Body)
			}
		}
		if rec := a.call(rt[0], rt[1], "", "X-Api-Key", testKey); rec.Code != http.StatusServiceUnavailable {
			t.Errorf("with the key: %v = %d", rt, rec.Code)
		}
	}
}

// CA4: exactly these routes need no login. Adding one is a decision.
func TestPublicRoutes(t *testing.T) {
	a := withJobs(t, Options{Instances: []Instance{{Name: "tv", Type: arr.Sonarr, Token: "tv-token"}}})
	var public []string
	for _, rt := range apiRoutes(translationsHandler{}, authHandler{auth: keyAuth{}}) {
		if rt.access == accessPublic {
			public = append(public, rt.pattern)
		}
	}
	if want := []string{"GET /api/auth/status", "POST /api/auth/setup", "POST /api/auth/login"}; !slices.Equal(public, want) {
		t.Errorf("public routes = %q, want %q", public, want)
	}

	for _, target := range []string{"/", "/activity/history", "/assets/app.js", "/api/health"} {
		if rec := a.call(http.MethodGet, target, ""); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d", target, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/api/webhooks/tv", strings.NewReader(string(fixture(t, "sonarr-test.json"))))
	req.SetBasicAuth("sonarr", "tv-token")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	a.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("webhook = %d %s", rec.Code, rec.Body)
	}
}

// A route that nobody declared is protected too, whatever the method.
func TestUnknownRoutes(t *testing.T) {
	a := withAccount(t)
	for _, rt := range [][2]string{{"GET", "/api/nope"}, {"PUT", "/api/translations"}, {"GET", "/api/"}, {"GET", "/api/auth/login"}} {
		for want, headers := range map[int][]string{401: {"X-Api-Key", testKey}, 404: cookie(testToken)} {
			if rec := a.call(rt[0], rt[1], "", headers...); rec.Code != want {
				t.Errorf("%v with %v = %d, want %d", rt, headers, rec.Code, want)
			}
		}
	}
}

// If the credential cannot be checked, nobody gets in.
func TestStoreFailureDenies(t *testing.T) {
	a := withJobs(t, Options{Missing: []string{"x"}})
	if err := a.store.Close(); err != nil {
		t.Fatal(err)
	}
	for _, headers := range [][]string{cookie(testToken), {"X-Api-Key", testKey}} {
		if rec := a.call(http.MethodGet, "/api/translations?state=active", "", headers...); rec.Code != http.StatusInternalServerError {
			t.Errorf("%q = %d %s", headers, rec.Code, rec.Body)
		}
	}
	// Nor if there is no auth at all.
	h := NewHandler(Options{Static: testFS, AllowedHosts: testHosts})
	for _, rt := range jobRoutes(t) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(rt[0], rt[1], nil)
		req.Header.Set("X-Api-Key", testKey)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Error(fmt.Sprint(rt), rec.Code)
		}
	}
}
