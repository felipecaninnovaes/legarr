// Package httpapi exposes the legarr HTTP API and serves the embedded web UI.
package httpapi

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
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
}

// NewHandler returns the root handler: JSON API under /api/ and the SPA for
// everything else. Unknown non-API paths fall back to index.html so the
// client-side router can handle them.
func NewHandler(o Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", handleHealth)
	t := translationsHandler{svc: o.Translations, missing: o.Missing}
	// legarr has no login yet, so a page on another site could make the
	// browser of someone on the local network call these routes (R15).
	sameOrigin := http.NewCrossOriginProtection()
	sameOrigin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "cross-origin request rejected")
	}))
	for pattern, handler := range map[string]http.HandlerFunc{
		"GET /api/translations":              t.list,
		"POST /api/translations":             t.create,
		"DELETE /api/translations":           t.clear,
		"GET /api/translations/{id}":         t.get,
		"DELETE /api/translations/{id}":      t.remove,
		"POST /api/translations/{id}/cancel": t.cancel,
		"POST /api/translations/{id}/retry":  t.retry,
	} {
		// sameOrigin lets GET through; requireKnownHost checks it too.
		mux.Handle(pattern, requireKnownHost(o.AllowedHosts, sameOrigin.Handler(handler)))
	}
	mux.HandleFunc("POST /api/webhooks/{name}", newWebhooksHandler(t, o.Instances).receive)
	mux.HandleFunc("/api/", http.NotFound)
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
