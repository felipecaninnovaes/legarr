package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"
)

// ErrAccountExists is returned when creating a second account.
var ErrAccountExists = errors.New("an account already exists")

// Account is the one person who may log in.
type Account struct {
	Username     string
	PasswordHash string
}

// TokenHash is the SHA-256 of a session token, all that is stored of it.
type TokenHash [sha256.Size]byte

// Session is an open login.
type Session struct {
	Token    TokenHash
	LastUsed time.Time
}

// Store keeps the account, the sessions and the API key. Each method is
// atomic. Every change of the account stores a new password hash, even for
// the same password, so the hash also tells whether the account changed.
type Store interface {
	Account(ctx context.Context) (a Account, found bool, err error)
	// CreateAccount adds the account and its first session, and stores
	// apiKey unless there is a key already. It returns ErrAccountExists if
	// there is an account.
	CreateAccount(ctx context.Context, a Account, s Session, apiKey string) error
	// UpdateAccount replaces the account and ends every session but keep. It
	// does nothing if the password hash is no longer currentHash.
	UpdateAccount(ctx context.Context, a Account, currentHash string, keep TokenHash) (updated bool, err error)

	Session(ctx context.Context, token TokenHash) (s Session, found bool, err error)
	// CreateSession adds s and deletes the sessions last used before expired.
	// It does nothing if the password hash is no longer currentHash.
	CreateSession(ctx context.Context, s Session, currentHash string, expired time.Time) (created bool, err error)
	// TouchSession updates LastUsed, if the session is still open.
	TouchSession(ctx context.Context, s Session) error
	DeleteSession(ctx context.Context, token TokenHash) error
	DeleteSessions(ctx context.Context) error

	// APIKey returns "" if there is no key.
	APIKey(ctx context.Context) (string, error)
	SetAPIKey(ctx context.Context, key string) error

	// ResetAuth deletes the account and every session, and keeps the API key.
	ResetAuth(ctx context.Context) error
}
