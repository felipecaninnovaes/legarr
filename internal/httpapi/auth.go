package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"

	"github.com/felipecaninnovaes/legarr/internal/auth"
)

// maxAuthBody bounds the bodies of /api/auth.
const maxAuthBody = 8 << 10

const sessionCookie = "legarr_session"

// Auth is the account service behind /api/auth.
type Auth interface {
	Username(ctx context.Context) (name string, found bool, err error)
	Setup(ctx context.Context, username, password string) (token string, err error)
	Login(ctx context.Context, ip netip.Addr, username, password string) (token string, err error)
	Authenticate(ctx context.Context, token string) (ok, renewed bool, err error)
	Logout(ctx context.Context, token string) error
	LogoutAll(ctx context.Context) error
	ChangeAccount(ctx context.Context, ip netip.Addr, token, current string, c auth.Change) error
	CheckAPIKey(ctx context.Context, key string) (bool, error)
	APIKey(ctx context.Context) (string, error)
	RenewAPIKey(ctx context.Context) (string, error)
}

type authHandler struct {
	auth    Auth
	proxies TrustedProxies
	// warnOnce is shared by the copies of the handler.
	warnOnce *sync.Once
}

// require lets a request through to next if it has the credential.
func (h authHandler) require(level access, next http.HandlerFunc) http.HandlerFunc {
	if level == accessPublic {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ok, err := h.hasSession(w, r)
		if key := r.Header.Get("X-Api-Key"); !ok && err == nil && key != "" && level == accessSessionOrKey && h.auth != nil {
			ok, err = h.auth.CheckAPIKey(r.Context(), key)
		}
		if err != nil {
			writeAuthError(w, "check the credential", err)
			return
		}
		if !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		next(w, r)
	}
}

// hasSession checks the session cookie, and sends it again if the session
// was renewed.
func (h authHandler) hasSession(w http.ResponseWriter, r *http.Request) (bool, error) {
	if h.auth == nil {
		return false, nil
	}
	token := sessionToken(r)
	ok, renewed, err := h.auth.Authenticate(r.Context(), token)
	if ok && renewed {
		setSession(w, r, token)
	}
	return ok, err
}

func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// setSession sends the cookie of token; "" makes the browser forget it.
func setSession(w http.ResponseWriter, r *http.Request, token string) {
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	c := http.Cookie{ //nolint:gosec // Secure depends on how legarr is reached: plain HTTP must work too
		Name: sessionCookie, Value: token, Path: "/",
		MaxAge:   int(auth.SessionLifetime.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil || strings.EqualFold(strings.TrimSpace(proto), "https"),
	}
	if token == "" {
		c.MaxAge = -1
	}
	// Set, not Add: a logout replaces a renewal in the same response.
	w.Header().Set("Set-Cookie", c.String())
}

// readJSON decodes the body into v, or answers the error and returns false.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBody))
	err := dec.Decode(v)
	if err == nil {
		if _, err = dec.Token(); errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
	} else {
		writeError(w, http.StatusBadRequest, "body must be a JSON object") // err could quote the password
	}
	return false
}

// writeAuthError answers an error of the service. Unexpected ones go to the
// log, and the client only learns that it could not do action.
func writeAuthError(w http.ResponseWriter, action string, err error) {
	var limited *auth.RateLimitError
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, auth.ErrAccountExists):
		writeError(w, http.StatusConflict, auth.ErrAccountExists.Error())
	case errors.Is(err, auth.ErrBadCredentials):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.As(err, &limited):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limited.Wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		slog.Error("could not "+action, "err", err)
		writeError(w, http.StatusInternalServerError, "could not "+action)
	}
}

type statusResponse struct {
	State    string `json:"state"` // setup, login or authenticated
	Username string `json:"username,omitempty"`
}

// status handles GET /api/auth/status: what the UI has to show.
func (h authHandler) status(w http.ResponseWriter, r *http.Request) {
	username, found, err := h.auth.Username(r.Context())
	if err != nil {
		writeAuthError(w, "read the account", err)
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, statusResponse{State: "setup"})
		return
	}
	ok, err := h.hasSession(w, r)
	switch {
	case err != nil:
		writeAuthError(w, "check the credential", err)
	case ok:
		writeJSON(w, http.StatusOK, statusResponse{State: "authenticated", Username: username})
	default:
		writeJSON(w, http.StatusOK, statusResponse{State: "login"})
	}
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// setup handles POST /api/auth/setup, which creates the account.
func (h authHandler) setup(w http.ResponseWriter, r *http.Request) {
	// A trusted proxy that does not say who called it could be hiding
	// someone from the internet.
	hidden := h.proxies.contains(remoteIP(r)) && len(r.Header.Values("X-Forwarded-For")) == 0
	if hidden || !fromLocalNetwork(r) {
		writeError(w, http.StatusForbidden, "the account can only be created from the local network")
		return
	}
	var req credentials
	if !readJSON(w, r, &req) {
		return
	}
	token, err := h.auth.Setup(r.Context(), req.Username, req.Password)
	if err != nil {
		writeAuthError(w, "create the account", err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, http.StatusCreated, statusResponse{State: "authenticated", Username: req.Username})
}

// warnUntrusted tells the operator, once, that X-Forwarded-For is being
// ignored. Any client can send the header, so the warning must not suggest
// trusting the address blindly.
func (h authHandler) warnUntrusted(r *http.Request) {
	ip := remoteIP(r)
	if !ip.IsValid() || h.proxies.contains(ip) || len(r.Header.Values("X-Forwarded-For")) == 0 {
		return
	}
	h.warnOnce.Do(func() {
		slog.Warn("ignoring X-Forwarded-For from an address that is not a trusted proxy; "+
			"add it to LEGARR_TRUSTED_PROXIES only if it is your own reverse proxy", "ip", ip.String())
	})
}

// login handles POST /api/auth/login.
func (h authHandler) login(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if !readJSON(w, r, &req) {
		return
	}
	h.warnUntrusted(r)
	token, err := h.auth.Login(r.Context(), h.proxies.clientIP(r), req.Username, req.Password)
	if err != nil {
		writeAuthError(w, "log in", err)
		return
	}
	setSession(w, r, token)
	writeJSON(w, http.StatusOK, statusResponse{State: "authenticated", Username: req.Username})
}

// logout handles POST /api/auth/logout.
func (h authHandler) logout(w http.ResponseWriter, r *http.Request) {
	h.end(w, r, h.auth.Logout(r.Context(), sessionToken(r)))
}

// logoutAll handles POST /api/auth/logout-all.
func (h authHandler) logoutAll(w http.ResponseWriter, r *http.Request) {
	h.end(w, r, h.auth.LogoutAll(r.Context()))
}

func (h authHandler) end(w http.ResponseWriter, r *http.Request, err error) {
	if err != nil {
		writeAuthError(w, "log out", err)
		return
	}
	setSession(w, r, "")
	w.WriteHeader(http.StatusNoContent)
}

// changeAccount handles PUT /api/auth/account. A missing username or
// password stays as it is.
func (h authHandler) changeAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string  `json:"current_password"`
		Username        *string `json:"username"`
		Password        *string `json:"password"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	err := h.auth.ChangeAccount(r.Context(), h.proxies.clientIP(r), sessionToken(r), req.CurrentPassword,
		auth.Change{Username: req.Username, Password: req.Password})
	if errors.Is(err, auth.ErrBadCredentials) {
		// Not 401, which tells the UI that the session is over.
		writeError(w, http.StatusForbidden, "wrong current password")
		return
	}
	if err != nil {
		writeAuthError(w, "change the account", err)
		return
	}
	h.status(w, r)
}

type apiKeyResponse struct {
	APIKey string `json:"api_key"`
}

// apiKey handles GET /api/auth/api-key.
func (h authHandler) apiKey(w http.ResponseWriter, r *http.Request) {
	writeKey(w, "read the API key")(h.auth.APIKey(r.Context()))
}

// renewAPIKey handles POST /api/auth/api-key/renew.
func (h authHandler) renewAPIKey(w http.ResponseWriter, r *http.Request) {
	writeKey(w, "renew the API key")(h.auth.RenewAPIKey(r.Context()))
}

func writeKey(w http.ResponseWriter, action string) func(string, error) {
	return func(key string, err error) {
		if err != nil {
			writeAuthError(w, action, err)
			return
		}
		writeJSON(w, http.StatusOK, apiKeyResponse{APIKey: key})
	}
}
