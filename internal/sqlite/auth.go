package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/auth"
)

var _ auth.Store = (*Store)(nil)

// inTx runs f in a transaction, committed only if f returns nil.
func (s *Store) inTx(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	if err := f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// changed runs a statement and reports whether it changed any row.
func changed(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Account implements auth.Store.
func (s *Store) Account(ctx context.Context) (auth.Account, bool, error) {
	var a auth.Account
	err := s.db.QueryRowContext(ctx, "SELECT username, password_hash FROM account").Scan(&a.Username, &a.PasswordHash)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Account{}, false, nil
	}
	if err != nil {
		return auth.Account{}, false, fmt.Errorf("read account: %w", err)
	}
	return a, true, nil
}

// CreateAccount implements auth.Store.
func (s *Store) CreateAccount(ctx context.Context, a auth.Account, first auth.Session, apiKey string) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		created, err := changed(ctx, tx,
			"INSERT INTO account (id, username, password_hash) VALUES (1, ?, ?) ON CONFLICT DO NOTHING", a.Username, a.PasswordHash)
		if err != nil {
			return err
		}
		if !created {
			return auth.ErrAccountExists
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO api_key (id, value) VALUES (1, ?) ON CONFLICT DO NOTHING", apiKey); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO sessions (token_hash, last_used) VALUES (?, ?)", first.Token[:], first.LastUsed.UnixNano())
		return err
	})
	if err != nil {
		return fmt.Errorf("create account: %w", err)
	}
	return nil
}

// UpdateAccount implements auth.Store.
func (s *Store) UpdateAccount(ctx context.Context, a auth.Account, currentHash string, keep auth.TokenHash) (updated bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		updated, err = changed(ctx, tx,
			"UPDATE account SET username = ?, password_hash = ? WHERE password_hash = ?", a.Username, a.PasswordHash, currentHash)
		if err != nil || !updated {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash <> ?", keep[:])
		return err
	})
	if err != nil {
		return false, fmt.Errorf("update account: %w", err)
	}
	return updated, nil
}

// Session implements auth.Store.
func (s *Store) Session(ctx context.Context, token auth.TokenHash) (auth.Session, bool, error) {
	var lastUsed int64
	err := s.db.QueryRowContext(ctx, "SELECT last_used FROM sessions WHERE token_hash = ?", token[:]).Scan(&lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.Session{}, false, nil
	}
	if err != nil {
		return auth.Session{}, false, fmt.Errorf("read session: %w", err)
	}
	return auth.Session{Token: token, LastUsed: time.Unix(0, lastUsed).UTC()}, true, nil
}

// CreateSession implements auth.Store.
func (s *Store) CreateSession(ctx context.Context, n auth.Session, currentHash string, expired time.Time) (created bool, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) error {
		created, err = changed(ctx, tx,
			"INSERT INTO sessions (token_hash, last_used) SELECT ?, ? FROM account WHERE password_hash = ?",
			n.Token[:], n.LastUsed.UnixNano(), currentHash)
		if err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE last_used < ?", expired.UnixNano())
		return err
	})
	if err != nil {
		return false, fmt.Errorf("create session: %w", err)
	}
	return created, nil
}

// exec runs a statement whose result does not matter; action names it in
// the error.
func (s *Store) exec(ctx context.Context, action, query string, args ...any) error {
	if _, err := s.db.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	return nil
}

// TouchSession implements auth.Store.
func (s *Store) TouchSession(ctx context.Context, n auth.Session) error {
	return s.exec(ctx, "renew session", "UPDATE sessions SET last_used = ? WHERE token_hash = ?", n.LastUsed.UnixNano(), n.Token[:])
}

// DeleteSession implements auth.Store.
func (s *Store) DeleteSession(ctx context.Context, token auth.TokenHash) error {
	return s.exec(ctx, "delete session", "DELETE FROM sessions WHERE token_hash = ?", token[:])
}

// DeleteSessions implements auth.Store.
func (s *Store) DeleteSessions(ctx context.Context) error {
	return s.exec(ctx, "delete sessions", "DELETE FROM sessions")
}

// APIKey implements auth.Store.
func (s *Store) APIKey(ctx context.Context) (string, error) {
	var key string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM api_key").Scan(&key)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("read API key: %w", err)
	}
	return key, nil
}

// SetAPIKey implements auth.Store.
func (s *Store) SetAPIKey(ctx context.Context, key string) error {
	return s.exec(ctx, "store API key", "INSERT INTO api_key (id, value) VALUES (1, ?) ON CONFLICT DO UPDATE SET value = excluded.value", key)
}

// ResetAuth implements auth.Store.
func (s *Store) ResetAuth(ctx context.Context) error {
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM sessions; DELETE FROM account")
		return err
	})
	if err != nil {
		return fmt.Errorf("reset the account: %w", err)
	}
	return nil
}
