package auth

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// resetFile in the configuration directory asks the next start to delete the
// account. A running legarr holds the only lock on the database, so nobody
// else can do it (ADR 0009).
const resetFile = "reset-auth.request"

// RequestReset asks the next start of legarr with configDir to delete the
// account and its sessions. Asking twice is the same as asking once.
func RequestReset(configDir string) error {
	f, err := os.OpenFile(filepath.Join(configDir, resetFile), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // configDir comes from LEGARR_CONFIG_DIR
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// ApplyReset deletes the account if RequestReset was called since the last
// start, and reports whether it did. After an error legarr must not run: the
// request would delete the next account too.
func ApplyReset(ctx context.Context, configDir string, store Store) (bool, error) {
	path := filepath.Join(configDir, resetFile)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if err := store.ResetAuth(ctx); err != nil {
		return false, err
	}
	if err := os.Remove(path); err != nil {
		return false, fmt.Errorf("the account was reset, but the request must be removed: %w", err)
	}
	// Without this a power cut could bring the file back.
	dir, err := os.Open(configDir) //nolint:gosec // see above
	if err != nil {
		return false, err
	}
	defer func() { _ = dir.Close() }()
	if err := dir.Sync(); err != nil {
		return false, fmt.Errorf("remove %s: %w", path, err)
	}
	return true, nil
}
