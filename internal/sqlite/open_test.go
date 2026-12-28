package sqlite

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func openStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// rawExec runs statements on a closed database, bypassing the Store.
func rawExec(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range statements {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func dirNames(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, ",")
}

// CA1: the first start creates the database with mode 0600. Closing it
// leaves a single file, which is what a backup copies.
func TestOpenCreates(t *testing.T) {
	// Characters with a meaning in SQLite URIs must not change the path.
	dir := filepath.Join(t.TempDir(), "a?b#c%20 d")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "legarr.db")
	for range 2 { // creates, then reopens
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("stat = %v, %v; want mode 0600", info, err)
		}
		var version int
		if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 2 {
			t.Errorf("user_version = %d, %v", version, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		if got := dirNames(t, dir); got != "legarr.db" {
			t.Errorf("files after Close = %s", got)
		}
	}
}

func TestOpenSettings(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "legarr.db"))
	for pragma, want := range map[string]string{"locking_mode": "exclusive", "synchronous": "2", "journal_mode": "delete"} {
		var got string
		if err := s.db.QueryRow("PRAGMA " + pragma).Scan(&got); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", pragma, got, err, want)
		}
	}
}

// CA9: a database that cannot be used is an error naming the file, and the
// file keeps its bytes.
func TestOpenRejects(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, path string)
		want  string
	}{
		{"not a database", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(strings.Repeat("not a database ", 500)), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "not a database"},
		{"one byte", func(t *testing.T, path string) { // SQLite takes it for an empty file
			if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, "not a database"},
		{"newer schema", func(t *testing.T, path string) {
			rawExec(t, path, "CREATE TABLE future (x)", "PRAGMA user_version = 99")
		}, "schema version 99"},
		{"damaged page", func(t *testing.T, path string) {
			_ = openStore(t, path).Close()
			f, err := os.OpenFile(path, os.O_RDWR, 0)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteAt(bytes.Repeat([]byte{0xff}, 4096), 4096); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
		}, ""},
		{"already open", func(t *testing.T, path string) { openStore(t, path) }, "locked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "legarr.db")
			tt.setup(t, path)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s, err := Open(context.Background(), path)
			if err == nil {
				_ = s.Close()
				t.Fatal("Open succeeded")
			}
			if !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to name the file and %q", err, tt.want)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
				t.Error("the file changed")
			}
		})
	}
}

func TestOpenWithoutPermission(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	path := filepath.Join(t.TempDir(), "legarr.db")
	if err := os.WriteFile(path, nil, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), path); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("err = %v", err)
	}
}

// CA10: a migration that fails halfway leaves the schema, the data and the
// version of the previous one.
func TestMigrationIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legarr.db")
	good := fstest.MapFS{"0001_a.sql": {Data: []byte("CREATE TABLE a (x INTEGER); INSERT INTO a VALUES (7);")}}
	s, err := open(context.Background(), path, good)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	bad := fstest.MapFS{
		"0001_a.sql": good["0001_a.sql"],
		"0002_b.sql": {Data: []byte("CREATE TABLE b (x INTEGER); UPDATE a SET x = 8; INSERT INTO missing VALUES (1);")},
	}
	if _, err := open(context.Background(), path, bad); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "0002_b.sql") {
		t.Fatalf("err = %v, want it to name the file and the migration", err)
	}

	s, err = open(context.Background(), path, good)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	var got string
	row := s.db.QueryRow("SELECT (SELECT group_concat(name) FROM sqlite_schema) || ' ' || (SELECT x FROM a) || ' ' || (SELECT user_version FROM pragma_user_version)")
	if err := row.Scan(&got); err != nil || got != "a 7 1" {
		t.Errorf("tables, value, version = %q, %v; want %q", got, err, "a 7 1")
	}
}

// Migrations are numbered from 1 without gaps, so the file number is the
// schema version.
func TestMigrationNumbering(t *testing.T) {
	for i, name := range []string{"0002_gap.sql", "x.sql"} {
		path := filepath.Join(t.TempDir(), fmt.Sprintf("%d.db", i))
		if _, err := open(context.Background(), path, fstest.MapFS{name: {Data: []byte("SELECT 1;")}}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
