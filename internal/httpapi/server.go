// Package httpapi exposes the legarr HTTP API and serves the embedded web UI.
package httpapi

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
)

// Options configures the root handler.
type Options struct {
	Static fs.FS
	// Translations serves /api/translations; nil while unconfigured.
	Translations Translations
	// Missing lists settings that must be filled before translations run.
	// When non-empty, /api/translations answers 503.
	Missing []string
	// Instances may call POST /api/webhooks/{name}.
	Instances []Instance
	// AllowedHosts are the public names legarr is reached by, usually
	// through a reverse proxy. IP addresses and local names always work.
	AllowedHosts []string
	// Auth decides who may call the API. Without it, only what needs no
	// credential answers.
	Auth Auth
	// TrustedProxies tell who the client is in X-Forwarded-For. Without
	// them the client is whoever connects.
	TrustedProxies TrustedProxies
}

// access is the credential a route needs. The zero value is the strictest,
// so a route that forgets to choose is protected.
type access int

const (
	accessSession access = iota
	accessSessionOrKey
	accessPublic
)

type route struct {
	pattern string
	access  access
	handler http.HandlerFunc
}

// apiRoutes are the routes that browsers and scripts call.
func apiRoutes(t translationsHandler, a authHandler) []route {
	routes := []route{
		{"GET /api/translations", accessSessionOrKey, t.list},
		{"POST /api/translations", accessSessionOrKey, t.create},
		{"DELETE /api/translations", accessSessionOrKey, t.clear},
		{"GET /api/translations/{id}", accessSessionOrKey, t.get},
		{"DELETE /api/translations/{id}", accessSessionOrKey, t.remove},
		{"POST /api/translations/{id}/cancel", accessSessionOrKey, t.cancel},
		{"POST /api/translations/{id}/retry", accessSessionOrKey, t.retry},
	}
	if a.auth == nil {
		return routes
	}
	return append(routes,
		route{"GET /api/auth/status", accessPublic, a.status},
		route{"POST /api/auth/setup", accessPublic, a.setup},
		route{"POST /api/auth/login", accessPublic, a.login},
		route{"POST /api/auth/logout", accessSession, a.logout},
		route{"POST /api/auth/logout-all", accessSession, a.logoutAll},
		route{"PUT /api/auth/account", accessSession, a.changeAccount},
		route{"GET /api/auth/api-key", accessSession, a.apiKey},
		route{"POST /api/auth/api-key/renew", accessSession, a.renewAPIKey},
	)
}

// NewHandler returns the root handler: JSON API under /api/ and the SPA for
// everything else. Unknown non-API paths fall back to index.html so the
// client-side router can handle them.
func NewHandler(o Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", handleHealth)
	t := translationsHandler{svc: o.Translations, missing: o.Missing}
	a := authHandler{auth: o.Auth, proxies: o.TrustedProxies, warnOnce: &sync.Once{}}
	// The session cookie is SameSite, but that lets other ports and names of
	// the same site through, and login needs no cookie at all.
	sameOrigin := http.NewCrossOriginProtection()
	sameOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))
	// Anything else under /api/ is protected too, so that a mistake in a
	// pattern does not open a route.
	for _, rt := range append(apiRoutes(t, a), route{pattern: "/api/", handler: http.NotFound}) {
		// sameOrigin lets GET through; requireKnownHost checks it too.
		mux.Handle(rt.pattern, requireKnownHost(o.AllowedHosts, sameOrigin.Handler(a.require(rt.access, rt.handler))))
	}
	mux.HandleFunc("POST /api/webhooks/{name}", newWebhooksHandler(t, o.Instances).receive)
	mux.Handle("/", spaHandler(o.Static))
	return denyFraming(mux)
}

// denyFraming keeps other sites from showing legarr in a frame, where they
// could trick someone into clicking its buttons: the requests would come
// from legarr's own page and pass the origin check.
func denyFraming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		w.Header().Set("X-Frame-Options", "DENY") // older browsers
		next.ServeHTTP(w, r)
	})
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store") // private data, or about to change
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func spaHandler(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if _, err := fs.Stat(static, name); errors.Is(err, fs.ErrNotExist) {
			http.ServeFileFS(w, r, static, "index.html")
			return
		}
		files.ServeHTTP(w, r)
	})
}
