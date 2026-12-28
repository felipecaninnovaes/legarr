// Package sqlite implements the translation.Store port on a SQLite file. It
// is the only package that knows the driver and the SQL (ADR 0008).
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// FileName is the database file inside the configuration directory.
const FileName = "legarr.db"

// headerSize is the length of the header every SQLite database starts with.
const headerSize = 100

//go:embed migrations/*.sql
var embedded embed.FS

// Store keeps translation jobs in a SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens the database at path, creating it with mode 0600 if needed, and
// applies pending migrations. The database stays locked until Close: a second
// Open fails. A file that is damaged or has a newer schema is an error and is
// left as it is.
func Open(ctx context.Context, path string) (*Store, error) {
	migrations, err := fs.Sub(embedded, "migrations")
	if err != nil {
		return nil, err
	}
	return open(ctx, path, migrations)
}

func open(ctx context.Context, path string, migrations fs.FS) (*Store, error) {
	fail := func(err error) (*Store, error) { return nil, fmt.Errorf("database %s: %w", path, err) }

	abs, err := filepath.Abs(path)
	if err != nil {
		return fail(err)
	}
	// SQLite would create the file with the umask's mode and report a missing
	// permission only as "unable to open database file".
	f, err := os.OpenFile(abs, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // path comes from LEGARR_CONFIG_DIR
	if err != nil {
		return fail(err)
	}
	info, err := f.Stat()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fail(err)
	}
	// SQLite takes a file of one byte for an empty one and overwrites it.
	if size := info.Size(); size > 0 && size < headerSize {
		return fail(fmt.Errorf("file is not a database: it has only %d bytes", size))
	}

	dsn := url.URL{Scheme: "file", Path: abs, RawQuery: url.Values{"_pragma": {
		"locking_mode(EXCLUSIVE)", "synchronous(FULL)",
	}}.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return fail(err)
	}
	db.SetMaxOpenConns(1) // the exclusive lock belongs to one connection
	if err := prepare(ctx, db, migrations); err != nil {
		_ = db.Close()
		return fail(err)
	}
	return &Store{db: db}, nil
}

// Close releases the database, leaving a single file.
func (s *Store) Close() error { return s.db.Close() }

// prepare checks the database before writing anything, takes the exclusive
// lock and migrates the schema.
func prepare(ctx context.Context, db *sql.DB, migrations fs.FS) error {
	names, err := fs.Glob(migrations, "*.sql") // sorted
	if err != nil {
		return err
	}
	for i, name := range names {
		if !strings.HasPrefix(name, fmt.Sprintf("%04d_", i+1)) {
			return fmt.Errorf("migration %s: want number %04d", name, i+1)
		}
	}

	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version > len(names) {
		return fmt.Errorf("schema version %d is newer than the supported version %d; update legarr or restore a backup", version, len(names))
	}
	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check(1)").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("damaged: %s", check)
	}
	// Reading only takes a shared lock. An empty exclusive transaction gets
	// the lock that locking_mode=EXCLUSIVE then keeps.
	if _, err := db.ExecContext(ctx, "BEGIN EXCLUSIVE; COMMIT"); err != nil {
		return err
	}

	for i, name := range names[version:] {
		if err := migrate(ctx, db, migrations, name, version+i+1); err != nil {
			return fmt.Errorf("migration %s: %w", name, err)
		}
	}
	return nil
}

// migrate runs one migration and records its version in one transaction.
func migrate(ctx context.Context, db *sql.DB, migrations fs.FS, name string, version int) error {
	script, err := fs.ReadFile(migrations, name)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op after Commit
	if _, err := tx.ExecContext(ctx, string(script)); err != nil {
		return err
	}
	// PRAGMA takes no bound parameters; version is an int.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", version)); err != nil {
		return err
	}
	return tx.Commit()
}
