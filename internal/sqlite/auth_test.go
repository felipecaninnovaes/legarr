package sqlite

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/felipecaninnovaes/legarr/internal/auth"
)

func session(b byte, at time.Time) auth.Session {
	return auth.Session{Token: auth.TokenHash{b}, LastUsed: at}
}

// hasSession reports whether the session with token b is stored.
func hasSession(t *testing.T, s *Store, b byte) bool {
	t.Helper()
	_, found, err := s.Session(ctx, auth.TokenHash{b})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func createAccount(t *testing.T, s *Store) {
	t.Helper()
	if err := s.CreateAccount(ctx, auth.Account{Username: "ana", PasswordHash: "h1"}, session(1, t0), "key1"); err != nil {
		t.Fatal(err)
	}
}

func wantKey(t *testing.T, s *Store, want string) {
	t.Helper()
	if key, err := s.APIKey(ctx); key != want || err != nil {
		t.Errorf("API key = %q, %v; want %q", key, err, want)
	}
}

// CA27: the database of spec 0004 keeps its jobs and gets no account.
func TestMigrateFromJobs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legarr.db")
	script, err := fs.ReadFile(embedded, "migrations/0001_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	old, err := open(ctx, path, fstest.MapFS{"0001_jobs.sql": {Data: script}})
	if err != nil {
		t.Fatal(err)
	}
	insert(t, old, queued("q1"), queued("q2"), done("d1", t0))
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s := openStore(t, path)
	unfinished, err := s.Unfinished(ctx)
	if err != nil || ids(unfinished) != "q1,q2" {
		t.Errorf("queue = %s, %v", ids(unfinished), err)
	}
	finished, _, err := s.Finished(ctx, 10, 0)
	if err != nil || ids(finished) != "d1" {
		t.Errorf("history = %s, %v", ids(finished), err)
	}
	if _, found, err := s.Account(ctx); found || err != nil {
		t.Errorf("account = %v, %v", found, err)
	}
	wantKey(t, s, "")
}

func TestOneAccount(t *testing.T) {
	s := newStore(t)
	createAccount(t, s)
	err := s.CreateAccount(ctx, auth.Account{Username: "bia", PasswordHash: "h2"}, session(2, t0), "key2")
	if !errors.Is(err, auth.ErrAccountExists) {
		t.Errorf("err = %v", err)
	}
	if a, found, err := s.Account(ctx); a.Username != "ana" || a.PasswordHash != "h1" || !found || err != nil {
		t.Errorf("account = %+v, %v, %v", a, found, err)
	}
	if !hasSession(t, s, 1) || hasSession(t, s, 2) {
		t.Error("want only the first session")
	}
	wantKey(t, s, "key1")
}

func TestSessions(t *testing.T) {
	s := newStore(t)
	createAccount(t, s)
	if created, err := s.CreateSession(ctx, session(2, t0.Add(time.Hour)), "h1", t0); !created || err != nil {
		t.Fatalf("create = %v, %v", created, err)
	}
	if err := s.TouchSession(ctx, session(1, t0.Add(2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got, found, err := s.Session(ctx, auth.TokenHash{1}); !found || err != nil || !got.LastUsed.Equal(t0.Add(2*time.Hour)) {
		t.Errorf("session = %+v, %v, %v", got, found, err)
	}
	// Renewing a session that ended meanwhile must not bring it back.
	if err := s.TouchSession(ctx, session(9, t0)); err != nil || hasSession(t, s, 9) {
		t.Errorf("touch: %v, or it created a session", err)
	}
	// A login cleans up expired sessions.
	if _, err := s.CreateSession(ctx, session(3, t0.Add(3*time.Hour)), "h1", t0.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if !hasSession(t, s, 1) || hasSession(t, s, 2) || !hasSession(t, s, 3) {
		t.Error("want sessions 1 and 3")
	}
	if err := s.DeleteSession(ctx, auth.TokenHash{1}); err != nil || hasSession(t, s, 1) || !hasSession(t, s, 3) {
		t.Errorf("delete one: %v", err)
	}
	if err := s.DeleteSessions(ctx); err != nil || hasSession(t, s, 3) {
		t.Errorf("delete all: %v", err)
	}
}

// Whoever checked an old password gets neither a session nor a change.
func TestSessionNeedsCurrentPassword(t *testing.T) {
	s := newStore(t)
	createAccount(t, s)
	if _, err := s.CreateSession(ctx, session(2, t0), "h1", t0); err != nil {
		t.Fatal(err)
	}
	if updated, err := s.UpdateAccount(ctx, auth.Account{Username: "bia", PasswordHash: "h2"}, "h1", auth.TokenHash{2}); !updated || err != nil {
		t.Fatalf("update = %v, %v", updated, err)
	}
	if hasSession(t, s, 1) || !hasSession(t, s, 2) {
		t.Error("want only the session that made the change")
	}
	if created, err := s.CreateSession(ctx, session(3, t0), "h1", t0); created || err != nil || hasSession(t, s, 3) {
		t.Errorf("session with the old password: %v, %v", created, err)
	}
	if updated, err := s.UpdateAccount(ctx, auth.Account{Username: "eva", PasswordHash: "h3"}, "h1", auth.TokenHash{}); updated || err != nil || !hasSession(t, s, 2) {
		t.Errorf("update with the old password: %v, %v", updated, err)
	}
	if a, _, _ := s.Account(ctx); a.Username != "bia" || a.PasswordHash != "h2" {
		t.Errorf("account = %+v", a)
	}
}

func TestResetKeepsKeyAndJobs(t *testing.T) {
	s := newStore(t)
	insert(t, s, queued("q1"))
	createAccount(t, s)
	if err := s.SetAPIKey(ctx, "key2"); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second finds nothing to delete
		if err := s.ResetAuth(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, found, err := s.Account(ctx); found || err != nil || hasSession(t, s, 1) {
		t.Errorf("account = %v, %v", found, err)
	}
	if jobs, err := s.Unfinished(ctx); err != nil || ids(jobs) != "q1" {
		t.Errorf("queue = %s, %v", ids(jobs), err)
	}
	createAccount(t, s)
	wantKey(t, s, "key2")
}
