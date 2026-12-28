package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// SessionLifetime is how long a session lasts without being used.
	SessionLifetime = 30 * 24 * time.Hour
	// touchInterval is how stale the stored last use may be, so that the
	// UI's polling does not write to the disk every few seconds.
	touchInterval = time.Hour
	// maxHashing bounds the password hashes computed at once, which are
	// slow on purpose, so that logins cannot take every CPU.
	maxHashing = 2

	maxUsername = 64
	minPassword = 8
	maxPassword = 128
)

var (
	// ErrInvalid is wrapped by errors that tell what is wrong with a new
	// username or password.
	ErrInvalid = errors.New("invalid account")
	// ErrBadCredentials does not tell whether the username or the password
	// was wrong.
	ErrBadCredentials = errors.New("wrong username or password")
)

// RateLimitError rejects an attempt after too many wrong passwords.
type RateLimitError struct{ Wait time.Duration }

func (e *RateLimitError) Error() string { return "too many wrong passwords: try again later" }

// Service holds the account rules. Tokens and keys are only returned, never
// logged.
type Service struct {
	store   Store
	log     *slog.Logger
	now     func() time.Time
	check   func(hash, password string) (bool, error)
	limiter limiter
	hashing chan struct{}
}

// New returns a Service. Failed logins go to log, with the IP.
func New(store Store, log *slog.Logger) *Service {
	return &Service{store: store, log: log, now: time.Now, check: checkPassword, hashing: make(chan struct{}, maxHashing)}
}

func hashToken(token string) TokenHash { return sha256.Sum256([]byte(token)) }

// newSession returns a random token and what to store of it.
func (s *Service) newSession() (string, Session) {
	token := rand.Text()
	return token, Session{Token: hashToken(token), LastUsed: s.now()}
}

func validUsername(name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > maxUsername || strings.TrimSpace(name) != name {
		return fmt.Errorf("%w: username must have 1 to %d characters and no spaces at the ends", ErrInvalid, maxUsername)
	}
	return nil
}

func validPassword(password string) error {
	if n := utf8.RuneCountInString(password); n < minPassword || n > maxPassword {
		return fmt.Errorf("%w: password must have %d to %d characters", ErrInvalid, minPassword, maxPassword)
	}
	return nil
}

// slowly runs f, which hashes a password, when there is room for it.
func (s *Service) slowly(ctx context.Context, f func() error) error {
	select {
	case s.hashing <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.hashing }()
	return f()
}

func (s *Service) hash(ctx context.Context, password string) (hash string, err error) {
	err = s.slowly(ctx, func() error {
		hash, err = hashPassword(password)
		return err
	})
	return hash, err
}

// Username returns the name of the account, and whether there is one.
func (s *Service) Username(ctx context.Context) (string, bool, error) {
	a, found, err := s.store.Account(ctx)
	return a.Username, found, err
}

// Setup creates the account and logs in. Only the first call succeeds; the
// others get ErrAccountExists.
func (s *Service) Setup(ctx context.Context, username, password string) (token string, err error) {
	if _, found, err := s.store.Account(ctx); err != nil {
		return "", err
	} else if found {
		return "", ErrAccountExists
	}
	if err := errors.Join(validUsername(username), validPassword(password)); err != nil {
		return "", err
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return "", err
	}
	token, session := s.newSession()
	if err := s.store.CreateAccount(ctx, Account{Username: username, PasswordHash: hash}, session, rand.Text()); err != nil {
		return "", err
	}
	return token, nil
}

// verify checks the password of the account, and the username unless it is
// nil. Wrong ones count against ip. event names the action in the log.
func (s *Service) verify(ctx context.Context, ip netip.Addr, event string, username *string, password string) (Account, error) {
	at := s.now()
	if wait := s.limiter.take(ip, at); wait > 0 {
		s.logFailure(event, ip, "rate_limited")
		return Account{}, &RateLimitError{Wait: wait}
	}
	a, found, err := s.store.Account(ctx)
	if err != nil {
		s.limiter.giveBack(ip, at)
		return Account{}, err
	}
	var ok bool
	if found {
		err := s.slowly(ctx, func() (err error) {
			ok, err = s.check(a.PasswordHash, password)
			return err
		})
		if err != nil {
			s.limiter.giveBack(ip, at)
			return Account{}, err
		}
	}
	// Compared only after the hash, so a wrong username takes as long.
	if username != nil && subtle.ConstantTimeCompare([]byte(*username), []byte(a.Username)) != 1 {
		ok = false
	}
	if !ok {
		s.logFailure(event, ip, "bad_credentials")
		return Account{}, ErrBadCredentials
	}
	s.limiter.giveBack(ip, at)
	return a, nil
}

// logFailure writes the line that the README documents for fail2ban. What
// was typed stays out: people type passwords in the wrong field.
func (s *Service) logFailure(event string, ip netip.Addr, reason string) {
	s.log.Warn(event, "ip", ip.String(), "reason", reason)
}

// Login opens a session. It returns ErrBadCredentials or a *RateLimitError
// if ip may not log in.
func (s *Service) Login(ctx context.Context, ip netip.Addr, username, password string) (token string, err error) {
	a, err := s.verify(ctx, ip, "login failed", &username, password)
	if err != nil {
		return "", err
	}
	token, session := s.newSession()
	created, err := s.store.CreateSession(ctx, session, a.PasswordHash, session.LastUsed.Add(-SessionLifetime))
	if err != nil {
		return "", err
	}
	if !created { // the password changed meanwhile
		return "", ErrBadCredentials
	}
	return token, nil
}

// Authenticate reports whether token is an open session, and whether it was
// renewed, in which case the cookie should be too.
func (s *Service) Authenticate(ctx context.Context, token string) (ok, renewed bool, err error) {
	if token == "" {
		return false, false, nil
	}
	session, found, err := s.store.Session(ctx, hashToken(token))
	if err != nil || !found {
		return false, false, err
	}
	now := s.now()
	idle := now.Sub(session.LastUsed)
	if idle > SessionLifetime {
		return false, false, nil
	}
	// A last use in the future means that the clock was set back.
	if idle < 0 || idle >= touchInterval {
		session.LastUsed = now
		if err := s.store.TouchSession(ctx, session); err != nil {
			// The session is valid; a full disk should not lock anyone out.
			s.log.Error("could not renew the session", "err", err)
			return true, false, nil
		}
		renewed = true
	}
	return true, renewed, nil
}

// Logout ends the session of token.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.DeleteSession(ctx, hashToken(token))
}

// LogoutAll ends every session.
func (s *Service) LogoutAll(ctx context.Context) error { return s.store.DeleteSessions(ctx) }

// Change is what to change in the account; nil keeps the current value.
type Change struct{ Username, Password *string }

// ChangeAccount changes the account if current is its password, and ends
// every session but the one of token. Errors are those of Login and
// ErrInvalid.
func (s *Service) ChangeAccount(ctx context.Context, ip netip.Addr, token, current string, c Change) error {
	var invalid []error
	if c.Username == nil && c.Password == nil {
		invalid = append(invalid, fmt.Errorf("%w: nothing to change", ErrInvalid))
	}
	if c.Username != nil {
		invalid = append(invalid, validUsername(*c.Username))
	}
	if c.Password != nil {
		invalid = append(invalid, validPassword(*c.Password))
	}
	if err := errors.Join(invalid...); err != nil {
		return err
	}
	old, err := s.verify(ctx, ip, "account change failed", nil, current)
	if err != nil {
		return err
	}
	username, password := old.Username, current
	if c.Username != nil {
		username = *c.Username
	}
	if c.Password != nil {
		password = *c.Password
	}
	hash, err := s.hash(ctx, password)
	if err != nil {
		return err
	}
	updated, err := s.store.UpdateAccount(ctx, Account{Username: username, PasswordHash: hash}, old.PasswordHash, hashToken(token))
	if err != nil {
		return err
	}
	if !updated { // another change came first
		return ErrBadCredentials
	}
	return nil
}

// CheckAPIKey reports whether key is the API key.
func (s *Service) CheckAPIKey(ctx context.Context, key string) (bool, error) {
	want, err := s.store.APIKey(ctx)
	if err != nil {
		return false, err
	}
	a, b := sha256.Sum256([]byte(key)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1 && want != "", nil
}

// APIKey returns the API key.
func (s *Service) APIKey(ctx context.Context) (string, error) { return s.store.APIKey(ctx) }

// RenewAPIKey replaces the API key and returns the new one.
func (s *Service) RenewAPIKey(ctx context.Context) (string, error) {
	key := rand.Text()
	if err := s.store.SetAPIKey(ctx, key); err != nil {
		return "", err
	}
	return key, nil
}
